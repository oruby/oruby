package pure

import (
	"fmt"
	"math"
	"os"
	"reflect"
	"runtime"
	"slices"
	"sync/atomic"
	"time"
)

// The interpreter has one owner at a time. A runnable Ruby thread receives
// the interpreter on its channel and returns it at a Ruby scheduling point.
// A parked goroutine keeps its Go stack while another thread runs Ruby.
type rubyThread struct {
	obj   Value
	fiber *RFiber
	stack fiberStack
	// arena is the thread's GC arena while another thread runs: each thread
	// has its own, as a compiled frame's objects stay alive only through it
	// (its registers are Go locals), and another thread's VM loop trims the
	// arena to its own height (the thread's fibers share it)
	arena []uint32
	// timeouts are its Timeout.timeout deadlines while another thread runs
	timeouts []timeoutEntry
	turn     chan struct{}
	// wake is signalled by Thread#kill and #raise from another thread, for Go
	// code that waits (SignalWake); the main thread's is signalState.wake
	wake   chan struct{}
	wait   *threadWait
	result Value
	// masks are the Hashes of the Thread.handle_interrupt blocks it is in
	masks []Value
	// start holds the block, arguments and keywords the thread runs, as GC
	// roots until its frame holds them (it may wait for its turn across a GC)
	start []Value
	err   error
	dead  bool
	stop  bool
	// woken: Thread#wakeup ended its sleep
	woken bool
	// raised is an exception Thread#raise sent from another thread, raised
	// in this one when it runs next (checkThreadStop)
	raised error
}

func (th *rubyThread) gcMark(mark func(Value)) {
	mark(th.obj)
	mark(th.result)
	for _, v := range th.start {
		mark(v)
	}
	if th.fiber != nil {
		mark(th.fiber.val)
	}
	if re, ok := th.raised.(*RubyError); ok && re.exc != nil {
		mark(re.exc.val)
	}
}

type threadWait struct {
	ready    func() bool
	deadline time.Time
	event    <-chan struct{}
	// forever: a sleep without a limit, which a signal may end; no deadlock
	forever bool
}

type threadScheduler struct {
	handoff   *blockingHandoff // an unused one, for blockingUntil
	main      *rubyThread
	live      []*rubyThread
	closing   bool
	stopClass *RClass
	// noReportExc is Thread.report_on_exception = false
	noReportExc bool
	// abortExc is Thread.abort_on_exception
	abortExc bool
	// tickStop stops the time-slice ticker (startSliceTicker), which runs
	// while there are threads besides the main one; sliceStart is when the
	// running thread got the interpreter (Unix nanoseconds)
	tickStop   chan struct{}
	sliceStart atomic.Int64
	sig        signalState // OS signals (signal.go)
	// nlive is len(live), readable from goroutines that do not own the
	// interpreter (OtherRubyThreads)
	nlive atomic.Int32
}

// Requests in MrbState.intr, served by safepoint.
const (
	intrSlice   = 1 << iota // the running thread's time slice ended
	intrTimeout             // a Timeout.timeout deadline may have passed
	intrSignal              // an OS signal waits for the main thread (signal.go)
	intrGC                  // gcAllocSinceGC reached gcThreshold
)

// threadQuantum is MRI's time slice (TIME_QUANTUM_MSEC, thread.c): a
// thread that runs this long without waiting lets the others run at its
// next safepoint.
const threadQuantum = 100 * time.Millisecond

// startSliceTicker starts the goroutine that ends time slices, as MRI's
// timer thread does: it asks for a switch (intrSlice) once the running
// thread has had the interpreter for threadQuantum.
func (mrb *MrbState) startSliceTicker() {
	s := &mrb.threads
	if s.tickStop != nil {
		return
	}
	stop := make(chan struct{})
	s.tickStop = stop
	s.sliceStart.Store(time.Now().UnixNano())
	go func() {
		tick := time.NewTicker(threadQuantum / 4)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-tick.C:
				if now.UnixNano()-s.sliceStart.Load() >= int64(threadQuantum) {
					mrb.intr.Or(intrSlice)
				}
			}
		}
	}()
}

func (s *threadScheduler) stopSliceTicker() {
	if s.tickStop != nil {
		close(s.tickStop)
		s.tickStop = nil
	}
}

// safepoint serves the requests in mrb.intr. The VM calls it at backward
// jumps and returns, compiled code at loop back edges (AotBackEdge), so
// that a thread that never waits still lets the others run and a Timeout
// deadline interrupts a busy loop, as in MRI.
func (mrb *MrbState) safepoint() error {
	bits := mrb.intr.Swap(0)
	if bits&intrSignal != 0 && mrb.threads.sig.ready() {
		if err := mrb.safepointSignal(); err != nil {
			mrb.intr.Or(bits &^ intrSignal)
			return err
		}
	}
	if bits&intrTimeout != 0 && len(mrb.timeouts) > 0 {
		if err := mrb.CheckSignals(); err != nil {
			return err
		}
	}
	if bits&intrGC != 0 && mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
		mrb.maybeGC()
	}
	if bits&intrSlice != 0 {
		mrb.threads.sliceStart.Store(time.Now().UnixNano())
		return mrb.passThread()
	}
	return nil
}

// safepointSignal runs the pending signals' handlers, or lets the main
// thread run, which does.
func (mrb *MrbState) safepointSignal() error {
	s := &mrb.threads
	current := mrb.c.thread
	if current == s.main {
		return mrb.runSignals(false)
	}
	if current == nil || s.closing || s.main.dead || s.main.wait != nil && s.main.wait.event != nil {
		return nil // it runs them when its wait ends (switchThreadRaw)
	}
	return mrb.switchThread(current, s.main)
}

func (mrb *MrbState) initThreads(threadErr *RClass) *RClass {
	threadCls := mrb.DefineClass("Thread", mrb.objectClass)
	MrbSetInstanceTT(threadCls, MrbTTCData)
	// Thread.handle_interrupt(ExceptionClass => :immediate | :on_blocking |
	// :never) { }: pure's Thread#raise is delivered only where the thread
	// switches (as a sleep or a wait would see it) and Timeout's deadline is
	// the cgo build's, so the masks defer only what a signal raises.
	// Port of: thread.c (rb_thread_s_handle_interrupt) of MRI 4.1.
	mrb.DefineClassMethodV(threadCls, "handle_interrupt", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() != MrbTTProc {
			return mrb.Raisef(mrb.argumentError, "block is needed.")
		}
		h, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTHash, "Hash", "to_hash")
		if err != nil {
			return mrb.RaiseError(err)
		}
		never, onBlocking, immediate := mrb.Intern("never"), mrb.Intern("on_blocking"), mrb.Intern("immediate")
		valid := true
		h.hash().each(func(_, v Value) bool {
			valid = v.IsSym() && (v.Sym() == never || v.Sym() == onBlocking || v.Sym() == immediate)
			return valid
		})
		if !valid {
			return mrb.Raisef(mrb.argumentError, "unknown mask signature")
		}
		t := mrb.c.thread
		mrb.GCProtect(h)
		t.masks = append(t.masks, h)
		mrb.retryDeferred()
		v, err := mrb.Yield(blk, nilValue)
		t.masks = t.masks[:len(t.masks)-1]
		if t == mrb.threads.main && mrb.threads.sig.deferred != 0 {
			mrb.retryDeferred()
			if e := mrb.runSignals(false); e != nil {
				err = e
			}
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))
	noPending := func(mrb *MrbState, self Value) Value { return FalseValue() }
	mrb.DefineClassMethodV(threadCls, "pending_interrupt?", noPending, ArgsOpt(1))
	mrb.DefineMethodV(threadCls, "pending_interrupt?", noPending, ArgsOpt(1))
	main := mrb.allocObject(threadCls)
	t := &rubyThread{obj: main, fiber: mrb.c.fib}
	mrb.DataSetInterface(main, t)
	mrb.c.thread, mrb.c.fib.thread = t, t
	mrb.threads.main = t
	mrb.threads.sig.wake = make(chan struct{}, 1)

	threadCls.DefineClassMethodV("current", func(mrb *MrbState, _ Value) Value {
		return mrb.c.thread.obj
	}, ArgsNone())
	threadCls.DefineClassMethodV("main", func(mrb *MrbState, _ Value) Value {
		return mrb.threads.main.obj
	}, ArgsNone())
	threadCls.DefineClassMethodV("list", func(mrb *MrbState, _ Value) Value {
		if len(mrb.threads.live) == 0 {
			return mrb.AryNewFromValues(mrb.threads.main.obj)
		}
		result := mrb.AryNewCapa(len(mrb.threads.live))
		for _, t := range mrb.threads.live {
			mrb.AryPush(result, t.obj)
		}
		return result
	}, ArgsNone())
	threadCls.DefineClassMethodV("pass", func(mrb *MrbState, _ Value) Value {
		return mrb.RaiseError(mrb.passThread())
	}, ArgsNone())

	mrb.DefineMethodRaw(threadCls, mrb.Intern("initialize"), Method{Func: threadStart, Aspec: ArgsRest() | ArgsKey(0, true) | ArgsBlock(), Vis: VisPrivate})
	start := func(mrb *MrbState, self Value) Value {
		return threadStart(mrb, mrb.allocObject(self.class()))
	}
	threadCls.DefineClassMethodV("start", start, ArgsRest()|ArgsKey(0, true)|ArgsBlock())
	threadCls.DefineClassMethodV("fork", start, ArgsRest()|ArgsKey(0, true)|ArgsBlock())
	ensureLocals := func(mrb *MrbState, self Value, ivar string) Value {
		h := mrb.GetIV(self, ivar)
		if h.Type() != MrbTTHash {
			h = mrb.HashNew()
			_ = mrb.SetIV(self, ivar, h)
		}
		return h
	}
	threadLocals := func(mrb *MrbState, self Value) Value {
		thread := mrb.rubyThread(self)
		if thread == nil {
			return ensureLocals(mrb, self, "@__locals")
		}
		fiber := thread.fiber
		if thread == mrb.c.thread {
			fiber = mrb.c.fib
		} else if thread.stack.context != nil {
			fiber = thread.stack.context.fib
		}
		if fiber == nil {
			return ensureLocals(mrb, self, "@__locals")
		}
		if !fiber.threadLocals.IsHash() {
			fiber.threadLocals = mrb.HashNew()
			mrb.wb(&fiber.RBasic, fiber.threadLocals)
		}
		return fiber.threadLocals
	}

	threadCls.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		return mrb.HashGet(threadLocals(mrb, self), SymbolValue(k))
	}, ArgsReq(1))
	threadCls.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		sym, ok := mrb.nameArg(k)
		if !ok {
			return nilValue
		}
		mrb.HashSet(threadLocals(mrb, self), SymbolValue(sym), v)
		return v
	}, ArgsReq(2))
	threadCls.DefineMethodV("key?", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		_, ok = threadLocals(mrb, self).hash().get(mrb, SymbolValue(k))
		return BoolValue(ok)
	}, ArgsReq(1))
	threadCls.DefineMethodV("keys", func(mrb *MrbState, self Value) Value {
		return mrb.HashKeys(threadLocals(mrb, self))
	}, ArgsNone())

	threadCls.DefineMethodV("thread_variable_get", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		return mrb.HashGet(ensureLocals(mrb, self, "@__tvars"), SymbolValue(k))
	}, ArgsReq(1))
	threadCls.DefineMethodV("thread_variable_set", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		sym, ok := mrb.nameArg(k)
		if !ok {
			return nilValue
		}
		mrb.HashSet(ensureLocals(mrb, self, "@__tvars"), SymbolValue(sym), v)
		return v
	}, ArgsReq(2))
	threadCls.DefineMethodV("thread_variable?", func(mrb *MrbState, self Value) Value {
		k, ok := mrb.nameArg(mrb.GetArgsFirst())
		if !ok {
			return nilValue
		}
		_, ok = ensureLocals(mrb, self, "@__tvars").hash().get(mrb, SymbolValue(k))
		return BoolValue(ok)
	}, ArgsReq(1))
	threadCls.DefineMethodV("thread_variables", func(mrb *MrbState, self Value) Value {
		return mrb.HashKeys(ensureLocals(mrb, self, "@__tvars"))
	}, ArgsNone())

	threadCls.DefineMethodV("alive?", func(mrb *MrbState, self Value) Value {
		t := mrb.rubyThread(self)
		return BoolValue(t != nil && !t.dead)
	}, ArgsNone())
	threadCls.DefineMethodV("backtrace", func(mrb *MrbState, self Value) Value {
		return mrb.threadBacktrace(self, "backtrace", func(f rubySourceFrame) Value { return mrb.StrNew(callerLine(f)) })
	}, ArgsOpt(2))
	threadCls.DefineMethodV("backtrace_locations", func(mrb *MrbState, self Value) Value {
		return mrb.threadBacktrace(self, "backtrace_locations", mrb.newBacktraceLocation)
	}, ArgsOpt(2))
	for _, name := range []string{"backtrace", "backtrace_locations"} {
		sym := mrb.Intern(name)
		m, _ := threadCls.mt.get(sym)
		m.flags |= methodFlagNeedsFrame
		mrb.DefineMethodRaw(threadCls, sym, m)
	}
	// Thread.stop sleeps until Thread#wakeup or #run
	threadCls.DefineClassMethodV("stop", func(mrb *MrbState, _ Value) Value {
		t := mrb.c.thread
		t.woken = false
		if _, err := mrb.waitThread(func() bool { return t.woken }, time.Time{}); err != nil {
			return mrb.RaiseError(err)
		}
		return nilValue
	}, ArgsNone())
	wakeup := func(mrb *MrbState, self Value) Value {
		t := mrb.rubyThread(self)
		if t == nil || t.dead {
			return mrb.Raise(mrb.ClassGet("ThreadError"), "killed thread")
		}
		t.woken = true
		return self
	}
	threadCls.DefineMethodV("wakeup", wakeup, ArgsNone())
	threadCls.DefineMethodV("run", func(mrb *MrbState, self Value) Value {
		v := wakeup(mrb, self)
		if mrb.exc == nil {
			if err := mrb.passThread(); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return v
	}, ArgsNone())
	threadCls.DefineMethodV("status", func(mrb *MrbState, self Value) Value {
		t := mrb.rubyThread(self)
		switch {
		case t == nil || (t.dead && t.err == nil):
			return FalseValue()
		case t.dead:
			return nilValue
		case t.wait != nil:
			return mrb.StrNew("sleep")
		default:
			return mrb.StrNew("run")
		}
	}, ArgsNone())
	threadCls.DefineMethodV("join", threadJoin, ArgsOpt(1))
	threadCls.DefineMethodV("value", func(mrb *MrbState, self Value) Value {
		t, err := mrb.joinThread(self, time.Time{})
		if err != nil {
			return mrb.RaiseError(err)
		}
		return t.result
	}, ArgsNone())
	stop := func(mrb *MrbState, self Value) Value {
		t := mrb.rubyThread(self)
		if t == nil || t.dead {
			return self
		}
		if t == mrb.threads.main {
			return mrb.Raise(threadErr, "cannot terminate the main thread")
		}
		t.stop = true
		if t == mrb.c.thread {
			return mrb.RaiseError(mrb.checkThreadStop())
		}
		mrb.interruptThread(t)
		return self
	}
	threadCls.DefineMethodV("kill", stop, ArgsNone())
	mrb.AliasMethod(threadCls, mrb.Intern("exit"), mrb.Intern("kill"))
	mrb.AliasMethod(threadCls, mrb.Intern("terminate"), mrb.Intern("kill"))
	// Thread.exit is Thread.current.kill, Thread.kill(t) t.kill
	mrb.DefineClassMethodV(threadCls, "exit", func(mrb *MrbState, _ Value) Value {
		if mrb.c.thread == nil || mrb.c.thread == mrb.threads.main {
			return mrb.raiseSystemExit(0, mrb.StrNew("exit"))
		}
		return stop(mrb, mrb.c.thread.obj)
	}, ArgsNone())
	mrb.DefineClassMethodV(threadCls, "kill", func(mrb *MrbState, _ Value) Value {
		t := mrb.GetArgsFirst()
		if mrb.rubyThread(t) == nil {
			return mrb.Raise(mrb.typeError, "wrong argument type "+mrb.ClassName(mrb.ClassOf(t))+" (expected VM/thread)")
		}
		return stop(mrb, t)
	}, ArgsReq(1))
	// Thread#raise(...): the exception Kernel#raise would raise with these
	// arguments, raised in the thread the next time it runs (at once in the
	// current one). Ferrum raises a page's JavaScript errors in Thread.main.
	threadCls.DefineMethodV("raise", func(mrb *MrbState, self Value) Value {
		t := mrb.rubyThread(self)
		_, err := mrb.FuncallArgvKw(nilValue, mrb.Intern("raise"), mrb.positionalArgs(), mrb.KeywordArgsValue(), nil)
		if err == nil || t == nil || t.dead {
			return nilValue
		}
		if t == mrb.c.thread {
			return mrb.RaiseError(err)
		}
		t.raised = err
		mrb.interruptThread(t)
		return nilValue
	}, ArgsAny())
	threadCls.DefineMethodV("name", func(mrb *MrbState, self Value) Value { return mrb.GetIV(self, "@__name") }, ArgsNone())
	threadCls.DefineMethodV("name=", func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		_ = mrb.SetIV(self, "@__name", v)
		return v
	}, ArgsReq(1))
	// as MRI: a thread that dies of an exception reports it on stderr unless
	// its report_on_exception is false; a new thread takes the class value
	threadCls.DefineClassMethodV("report_on_exception", func(mrb *MrbState, _ Value) Value {
		return BoolValue(!mrb.threads.noReportExc)
	}, ArgsNone())
	threadCls.DefineClassMethodV("report_on_exception=", func(mrb *MrbState, _ Value) Value {
		v := mrb.GetArgsFirst()
		mrb.threads.noReportExc = !v.Truthy()
		return v
	}, ArgsReq(1))
	threadCls.DefineMethodV("report_on_exception", func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.GetIV(self, "@__report_exc").Truthy())
	}, ArgsNone())
	threadCls.DefineMethodV("report_on_exception=", func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		_ = mrb.SetIV(self, "@__report_exc", v)
		return v
	}, ArgsReq(1))
	// abort_on_exception, of the class or one thread: its error is raised in
	// the main thread
	threadCls.DefineClassMethodV("abort_on_exception", func(mrb *MrbState, _ Value) Value {
		return BoolValue(mrb.threads.abortExc)
	}, ArgsNone())
	threadCls.DefineClassMethodV("abort_on_exception=", func(mrb *MrbState, _ Value) Value {
		v := mrb.GetArgsFirst()
		mrb.threads.abortExc = v.Truthy()
		return v
	}, ArgsReq(1))
	threadCls.DefineMethodV("abort_on_exception", func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.GetIV(self, "@__abort_exc").Truthy())
	}, ArgsNone())
	threadCls.DefineMethodV("abort_on_exception=", func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		_ = mrb.SetIV(self, "@__abort_exc", v)
		return v
	}, ArgsReq(1))

	mrb.DefineModuleFunctionV(mrb.kernelModule, "sleep", threadSleep, ArgsOpt(1))
	return threadCls
}

func (mrb *MrbState) rubyThread(v Value) *rubyThread {
	if v.Type() != MrbTTCData {
		return nil
	}
	t, _ := mrb.DataGetInterface(v).(*rubyThread)
	return t
}

func threadStart(mrb *MrbState, self Value) Value {
	body := mrb.GetArgsBlock()
	if body.IsNil() {
		return mrb.Raise(mrb.ClassGet("ThreadError"), "must be called with a block")
	}
	if mrb.rubyThread(self) != nil || mrb.threads.closing {
		return mrb.Raise(mrb.ClassGet("ThreadError"), "cannot start thread")
	}
	args, kw := slices.Clone(mrb.positionalArgs()), mrb.KeywordArgsValue()
	storage := mrb.c.fib.storage
	if storage.IsHash() {
		storage = mrb.HashDup(storage)
	}
	c := newContext()
	fiber := mrb.allocObject(mrb.ClassGet("Fiber")).fiber()
	fiber.cxt, fiber.status, fiber.blocking, fiber.storage = c, FiberRunning, true, storage
	t := &rubyThread{obj: self, fiber: fiber, turn: make(chan struct{}), wake: make(chan struct{}, 1), stack: fiberStack{context: c}}
	c.fib, c.thread, fiber.thread = fiber, t, t
	mrb.DataSetInterface(self, t)
	s := &mrb.threads
	if len(s.live) == 0 {
		s.stopClass = mrb.newClass(nil)
		s.main.turn = make(chan struct{})
		s.live = append(s.live, s.main)
	}
	s.live = append(s.live, t)
	s.nlive.Store(int32(len(s.live)))
	mrb.startSliceTicker()
	t.start = append([]Value{body, kw}, args...)
	_ = mrb.SetIV(self, "@__report_exc", BoolValue(!s.noReportExc))
	go mrb.runThread(t, body.proc(), args, kw)
	return self
}

func (mrb *MrbState) runThread(t *rubyThread, body *RProc, args []Value, kw Value) {
	<-t.turn
	mrb.threads.sliceStart.Store(time.Now().UnixNano())
	mrb.setFiberStack(t.stack)
	t.stack = fiberStack{}
	mrb.gcArena = make([]uint32, 0, 256)
	mrb.timeouts = nil
	defer func() {
		if panicked := recover(); panicked != nil {
			t.err = mrb.errorf(mrb.runtimeError, "Go panic: %s", toString(panicked))
		}
		if re, ok := t.err.(*RubyError); ok && re.exc != nil && re.exc.classID == classIDOf(mrb.threads.stopClass) {
			t.err = nil
		}
		_, isSysExit := mrb.systemExitStatus(t.err)
		if t.err != nil && !isSysExit && mrb.GetIV(t.obj, "@__report_exc").Truthy() {
			fmt.Fprintf(os.Stderr, "#<Thread:0x%016x run> terminated with exception (report_on_exception is true):\n%s\n", uint64(t.obj), t.err)
		}
		if t.err != nil && (isSysExit || mrb.threads.abortExc || mrb.GetIV(t.obj, "@__abort_exc").Truthy()) && mrb.threads.main.raised == nil {
			mrb.threads.main.raised = t.err
		}
		next := mrb.threads.finish(t)
		next.turn <- struct{}{}
	}()
	if t.err = mrb.checkThreadStop(); t.err != nil {
		return
	}
	t.result, t.err = mrb.CallProcKw(body, procSelf(body), args, kw, nil)
	t.start = nil
}

func (s *threadScheduler) finish(t *rubyThread) *rubyThread {
	t.dead = true
	t.fiber.status = FiberTerminated
	t.fiber.cxt = nil
	index := slices.Index(s.live, t)
	s.live = slices.Delete(s.live, index, index+1)
	s.nlive.Store(int32(len(s.live)))
	if len(s.live) <= 1 {
		s.stopSliceTicker()
	}
	for {
		next, deadline := s.next(index)
		if next != nil {
			return next
		}
		if !s.await(deadline) {
			// The main thread will report the deadlock from its wait.
			return s.main
		}
	}
}

func (s *threadScheduler) next(start int) (*rubyThread, time.Time) {
	var earliest time.Time
	now := time.Now()
	for i := range s.live {
		t := s.live[(start+i)%len(s.live)]
		w := t.wait
		if w == nil || w.isReady() || (t.stop || t.raised != nil || t == s.main && s.sig.ready()) && (w.event == nil || s.closing) {
			return t, time.Time{}
		}
		if !w.deadline.IsZero() {
			if !now.Before(w.deadline) {
				return t, time.Time{}
			}
			if earliest.IsZero() || w.deadline.Before(earliest) {
				earliest = w.deadline
			}
		}
	}
	return nil, earliest
}

func (w *threadWait) isReady() bool {
	if w.ready != nil && w.ready() {
		return true
	}
	select {
	case <-w.event:
		return true
	default:
		return false
	}
}

func (s *threadScheduler) await(deadline time.Time) bool {
	var cases []reflect.SelectCase
	for _, t := range s.live {
		if t.wait != nil && t.wait.event != nil {
			cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(t.wait.event)})
		}
	}
	if len(cases) == 0 {
		if deadline.IsZero() && !s.sleepsForever() {
			return false
		}
		var timeout <-chan time.Time
		if !deadline.IsZero() {
			timer := time.NewTimer(time.Until(deadline))
			defer timer.Stop()
			timeout = timer.C
		}
		select {
		case <-timeout:
		case <-s.mainWake():
		}
		return true
	}
	if wake := s.mainWake(); wake != nil {
		cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(wake)})
	}
	if !deadline.IsZero() {
		timer := time.NewTimer(time.Until(deadline))
		defer timer.Stop()
		cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(timer.C)})
	}
	reflect.Select(cases)
	return true
}

// mainWake tells of a signal for the main thread while it sleeps or waits
// for another thread; one that waits in Go code selects on it there.
func (s *threadScheduler) mainWake() <-chan struct{} {
	if w := s.main.wait; w != nil && w.event == nil {
		return s.sig.wake
	}
	return nil
}

func (s *threadScheduler) sleepsForever() bool {
	if w := s.main.wait; w != nil && w.forever {
		return true
	}
	for _, t := range s.live {
		if t.wait != nil && t.wait.forever {
			return true
		}
	}
	return false
}

func (mrb *MrbState) switchThread(current, next *rubyThread) error {
	mrb.switchThreadRaw(current, next)
	return mrb.checkThreadStop()
}

// switchThreadRaw is switchThread without serving the Thread#raise or #kill
// that waits for the thread when it gets the interpreter back.
func (mrb *MrbState) switchThreadRaw(current, next *rubyThread) {
	current.stack = mrb.fiberStack()
	current.arena, current.timeouts = mrb.gcArena, mrb.timeouts
	next.turn <- struct{}{}
	<-current.turn
	mrb.threads.sliceStart.Store(time.Now().UnixNano())
	mrb.setFiberStack(current.stack)
	current.stack = fiberStack{}
	mrb.gcArena, current.arena = current.arena, nil
	mrb.timeouts, current.timeouts = current.timeouts, nil
	if len(mrb.timeouts) > 0 {
		// a deadline that passed while another thread ran
		mrb.intr.Or(intrTimeout)
	}
	if current == mrb.threads.main {
		mrb.rearmSignals()
	}
}

// typedSafepoint serves mrb.intr for compiled typed code (AotHasHook,
// AotHookPending), which holds no Ruby values and cannot raise: a time
// slice ends in place; true when an exception is to be raised (a Timeout
// deadline, Thread#raise or #kill), which the generic code serves after the
// typed code leaves for it (mrb.intr stays set).
func (mrb *MrbState) typedSafepoint() bool {
	if mrb.intr.Load()&^(intrSlice|intrGC) != 0 || mrb.threadStopPending() {
		return true
	}
	mrb.intr.And(^uint32(intrSlice))
	mrb.threads.sliceStart.Store(time.Now().UnixNano())
	s := &mrb.threads
	if len(s.live) > 1 {
		current := mrb.c.thread
		if next, _ := s.next(slices.Index(s.live, current) + 1); next != current {
			mrb.switchThreadRaw(current, next)
		}
	}
	if mrb.threadStopPending() {
		mrb.intr.Or(intrSlice)
		return true
	}
	return mrb.intr.Load()&^(intrSlice|intrGC) != 0
}

// threadStopPending: a Thread#raise or #kill waits for the running thread
func (mrb *MrbState) threadStopPending() bool {
	t := mrb.c.thread
	return t != nil && (t.stop || t.raised != nil)
}

// Thread.pass yields a scheduling opportunity to an already runnable thread.
func (mrb *MrbState) passThread() error {
	s := &mrb.threads
	if len(s.live) > 1 {
		current := mrb.c.thread
		if next, _ := s.next(slices.Index(s.live, current) + 1); next != current {
			return mrb.switchThread(current, next)
		}
	}
	return nil
}

func (mrb *MrbState) waitThread(ready func() bool, deadline time.Time) (bool, error) {
	return mrb.waitThreadFor(threadWait{ready: ready, deadline: deadline})
}

func (mrb *MrbState) waitThreadFor(w threadWait) (bool, error) {
	s, current := &mrb.threads, mrb.c.thread
	if w.isReady() {
		return true, nil
	}
	if current == s.main {
		mrb.retryDeferred()
	}
	current.wait = &w
	defer func() { current.wait = nil }()
	for {
		if w.event == nil && current == s.main && s.sig.ready() {
			// as MRI: the handler runs and the wait goes on
			current.wait = nil
			if err := mrb.runSignals(true); err != nil {
				return false, err
			}
			current.wait = &w
		}
		if w.isReady() {
			return true, nil
		}
		if !w.deadline.IsZero() && !time.Now().Before(w.deadline) {
			return false, nil
		}
		next, earliest := s.next(slices.Index(s.live, current) + 1)
		if next != nil && next != current {
			if err := mrb.switchThread(current, next); err != nil {
				return false, err
			}
			continue
		}
		if len(s.live) == 0 {
			earliest = w.deadline
		}
		if !s.await(earliest) {
			return false, mrb.errorf(mrb.ClassGet("ThreadError"), "no runnable threads")
		}
	}
}

func (s *threadScheduler) hasOtherRunnableOrSoon(current *rubyThread, horizon time.Duration) bool {
	for _, t := range s.live {
		if t == nil || t == current {
			continue
		}
		if t.wait == nil {
			return true
		}
		if t.wait.isReady() || t.wait.event != nil {
			return true
		}
		if !t.wait.deadline.IsZero() && time.Until(t.wait.deadline) <= horizon {
			return true
		}
	}
	return false
}

// OtherRubyThreads reports whether Ruby threads besides the main one are
// alive. Safe from any goroutine: a host that runs Ruby from its own
// goroutines (the Rack server's direct dispatch) must then hand the work to
// the main thread, which the scheduler gives the interpreter, instead of
// running it on whichever thread's context is current.
func (mrb *MrbState) OtherRubyThreads() bool { return mrb.threads.nlive.Load() > 1 }

// earliestOtherDeadline is the soonest wake-up of a thread other than
// current that sleeps until a deadline (ok false when none does).
func (s *threadScheduler) earliestOtherDeadline(current *rubyThread) (time.Time, bool) {
	var earliest time.Time
	for _, t := range s.live {
		if t == nil || t == current || t.wait == nil || t.wait.deadline.IsZero() {
			continue
		}
		if earliest.IsZero() || t.wait.deadline.Before(earliest) {
			earliest = t.wait.deadline
		}
	}
	return earliest, !earliest.IsZero()
}

// Blocking runs a Go-only operation while other Ruby threads can run. The
// caller must read or mutate Ruby state outside fn, as with ORuby's GVL.
func (mrb *MrbState) Blocking(fn func()) {
	if rbProfEnabled {
		// charge the wait to the running Go method, not to whatever
		// returns first after it
		rbProfPollCaller(mrb)
		defer rbProfPollCaller(mrb)
	}
	if len(mrb.threads.live) <= 1 || mrb.threads.closing {
		fn()
		return
	}
	// No other thread is runnable soon: keep the interpreter while fn runs
	// (a short read costs no hand-off), but only until the next sleeper's
	// deadline. Past it, hand the interpreter over (blockingUntil), or a thread
	// that sleeps beside a long wait (a server waiting for its next
	// request) would never run again.
	inline := !mrb.threads.hasOtherRunnableOrSoon(mrb.c.thread, 50*time.Millisecond)
	deadline, sleeper := mrb.threads.earliestOtherDeadline(mrb.c.thread)
	if inline && !sleeper {
		fn()
		return
	}
	if inline {
		mrb.blockingUntil(fn, deadline)
		return
	}
	done := make(chan struct{})
	var panicked any
	go func() {
		defer func() {
			panicked = recover()
			close(done)
		}()
		fn()
	}()
	if _, err := mrb.waitThreadFor(threadWait{event: done}); err != nil {
		panic(err)
	}
	if panicked != nil {
		panic(panicked)
	}
}

// blockingHandoff lets the other threads run when a Blocking call that runs
// on its own goroutine outlasts a sleeper's deadline: the timer's goroutine
// then waits as the blocked thread does, giving the interpreter away and
// taking it back, while the thread's goroutine is still in the call.
type blockingHandoff struct {
	timer *time.Timer
	done  chan struct{} // closed when the call has returned
	over  chan struct{} // closed when the thread has the interpreter again
	err   error
	ended bool // the wait returned (it can end in Goexit: the state closes)
}

// blockingUntil runs fn at once, keeping the interpreter until deadline. A
// short call (a database query beside a thread that sleeps for seconds)
// costs a timer set and stopped: no goroutine and no thread wake-up.
func (mrb *MrbState) blockingUntil(fn func(), deadline time.Time) {
	s := &mrb.threads
	h := s.handoff
	s.handoff = nil // taken until this call ends
	if h == nil {
		h = &blockingHandoff{done: make(chan struct{}), over: make(chan struct{})}
		h.timer = time.AfterFunc(time.Until(deadline), func() {
			defer close(h.over)
			_, h.err = mrb.waitThreadFor(threadWait{event: h.done})
			h.ended = true
		})
	} else {
		h.timer.Reset(time.Until(deadline))
	}
	defer func() {
		if h.timer.Stop() {
			s.handoff = h // never fired: the next call's
			return
		}
		close(h.done)
		<-h.over
		if !h.ended {
			runtime.Goexit()
		}
		if h.err != nil {
			panic(h.err)
		}
	}()
	fn()
}

// interruptThread wakes t from a wait in Go code (SignalWake), for it to see
// its stop or raised.
func (mrb *MrbState) interruptThread(t *rubyThread) {
	wake := t.wake
	if t == mrb.threads.main {
		wake = mrb.threads.sig.wake
	}
	select {
	case wake <- struct{}{}:
	default:
	}
}

func (mrb *MrbState) checkThreadStop() error {
	if t := mrb.c.thread; t != nil && t.stop {
		if mrb.threads.closing {
			runtime.Goexit()
		}
		t.stop = false
		return mrb.errorf(mrb.threads.stopClass, "thread terminated")
	}
	if t := mrb.c.thread; t != nil && t.raised != nil {
		err := t.raised
		t.raised = nil
		return err
	}
	return nil
}

func (mrb *MrbState) closeThreads() {
	s := &mrb.threads
	s.closing = true
	for _, t := range s.live {
		if t != s.main {
			t.stop = true
			mrb.interruptThread(t)
		}
	}
	for len(s.live) > 1 {
		_ = mrb.passThread()
	}
	s.stopSliceTicker()
}

func (mrb *MrbState) joinThread(self Value, deadline time.Time) (*rubyThread, error) {
	t := mrb.rubyThread(self)
	switch {
	case t == nil:
		return nil, mrb.errorf(mrb.ClassGet("ThreadError"), "uninitialized thread")
	case t == mrb.c.thread:
		return nil, mrb.errorf(mrb.ClassGet("ThreadError"), "Target thread must not be current thread")
	}
	ok, err := mrb.waitThread(func() bool { return t.dead }, deadline)
	if err != nil || !ok {
		return nil, err
	}
	return t, t.err
}

func threadJoin(mrb *MrbState, self Value) Value {
	deadline, err := mrb.threadDeadline(mrb.GetArgsFirst())
	if err != nil {
		return mrb.RaiseError(err)
	}
	t, err := mrb.joinThread(self, deadline)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if t == nil {
		return nilValue
	}
	return self
}

func (mrb *MrbState) threadDeadline(timeout Value) (time.Time, error) {
	if timeout.IsNil() {
		return time.Time{}, nil
	}
	if !timeout.IsInteger() && !timeout.IsFloat() {
		return time.Time{}, mrb.errorf(mrb.typeError, "timeout must be numeric")
	}
	n := threadSeconds(timeout)
	if math.IsNaN(n) || math.IsInf(n, 0) || n >= float64(math.MaxInt64)/float64(time.Second) {
		return time.Time{}, mrb.errorf(mrb.rangeError, "timeout out of range")
	}
	return time.Now().Add(time.Duration(math.Max(n, 0) * float64(time.Second))), nil
}

func threadSleep(mrb *MrbState, _ Value) Value {
	started := time.Now()
	timeout := mrb.GetArgsFirst()
	if mrb.GetArgsCount() != 0 && timeout.IsNil() {
		return mrb.Raise(mrb.typeError, "can't convert NilClass into time interval")
	}
	if (timeout.IsInteger() || timeout.IsFloat()) && threadSeconds(timeout) < 0 {
		return mrb.Raise(mrb.argumentError, "time interval must not be negative")
	}
	deadline, err := mrb.threadDeadline(timeout)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if err := mrb.passThread(); err != nil {
		return mrb.RaiseError(err)
	}
	// a Timeout.timeout deadline ends the sleep (timeout.go)
	if d, ok := mrb.GoContext().Deadline(); ok && (deadline.IsZero() || d.Before(deadline)) {
		deadline = d
	}
	t := mrb.c.thread
	t.woken = false
	if _, err := mrb.waitThreadFor(threadWait{ready: func() bool { return t.woken }, deadline: deadline, forever: deadline.IsZero()}); err != nil {
		return mrb.RaiseError(err)
	}
	if err := mrb.CheckSignals(); err != nil {
		return mrb.RaiseError(err)
	}
	return IntValue(int64(time.Since(started).Round(time.Second) / time.Second))
}

func threadSeconds(v Value) float64 {
	if v.Type() == MrbTTBigInt {
		n, _ := toBig(v).Float64()
		return n
	}
	return v.Float()
}

// threadBacktrace is Thread#backtrace(start = 0, length = nil), each frame
// made by mk: nil for a dead thread. For a thread that is not running it has
// the VM frames only, as compiled frames are read from the running Go stack.
func (mrb *MrbState) threadBacktrace(self Value, method string, mk func(rubySourceFrame) Value) Value {
	t := mrb.rubyThread(self)
	if t == nil || t.dead {
		return nilValue
	}
	var frames []rubySourceFrame
	if t == mrb.c.thread {
		// the innermost frame is this method's, at its caller's line
		frames = collectAllCallerFrames(mrb)
		if len(frames) > 0 {
			f := frames[0]
			f.label = "Thread#" + method
			frames = append([]rubySourceFrame{f}, frames...)
		}
	} else {
		c := t.stack.context
		if c == nil {
			return mrb.aryValue(nil) // not started
		}
		running := mrb.c
		mrb.c = c
		for i := c.ci; i >= 0; i-- {
			if f, ok := mrb.vmSourceFrame(i); ok {
				frames = append(frames, f)
			}
		}
		mrb.c = running
	}
	frames, err := sliceCallerFrames(mrb, frames, 0)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if frames == nil {
		return nilValue
	}
	out := mrb.aryValue(make([]Value, 0, len(frames)))
	for _, f := range frames {
		mrb.AryPush(out, mk(f))
	}
	return out
}

// callerLine is a frame as caller and backtrace write it.
func callerLine(f rubySourceFrame) string {
	if f.label == "" {
		return fmt.Sprintf("%s:%d", f.file, f.line)
	}
	return fmt.Sprintf("%s:%d:in '%s'", f.file, f.line, f.label)
}

// ThreadsActive reports whether there are Ruby threads besides the main one.
func (mrb *MrbState) ThreadsActive() bool { return len(mrb.threads.live) > 1 }
