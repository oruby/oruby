package pure

import (
	"math"
	"runtime"
	"slices"
	"sync"
	"time"
)

var concurrencyGemsOnce sync.Once

func registerConcurrencyGems() {
	concurrencyGemsOnce.Do(func() {
		LazyGem("thread", func(mrb *MrbState) any {
			// Core Thread, Mutex, Queue, SizedQueue are initialized in Open().
			return nil
		})
		LazyGem("monitor", func(mrb *MrbState) any {
			// Monitor and MonitorMixin are initialized in Open() like MRI 4.0.
			return nil
		})
		LazyGem("concurrent-ruby", initConcurrentRubyGem)
		MarkFallbackGem("concurrent-ruby")
		for _, alias := range []string{
			"concurrent",
			"concurrent/map",
			"concurrent/hash",
			"concurrent/array",
			"concurrent/atomic/atomic_boolean",
			"concurrent/atomic/atomic_fixnum",
			"concurrent/atomic/atomic_reference",
			"concurrent/atomic/thread_local_var",
			"concurrent/atomic/reentrant_read_write_lock",
			"concurrent/atomic/read_write_lock",
			"concurrent/utility/processor_counter",
		} {
			GemAlias(alias, "concurrent-ruby")
			MarkFallbackGem(alias)
		}
	})
}

type pureMutex struct {
	owner *RFiber
}

// gcMark marks the owning fiber (the GC scans the fiber itself), not
// what reflection would walk through it.
func (m *pureMutex) gcMark(mark func(Value)) {
	if m.owner != nil {
		mark(m.owner.val)
	}
}

func (m *pureMonitor) gcMark(mark func(Value)) {
	if m.owner != nil {
		mark(m.owner.val)
	}
}

func (cv *rubyCondition) gcMark(mark func(Value)) {
	if cv.monitor != nil {
		cv.monitor.gcMark(mark)
	}
}

func (m *pureMutex) locked() bool {
	return m.owner != nil && m.owner.status != FiberTerminated
}

type pureQueue struct {
	items   []Value
	max     int // > 0 for SizedQueue
	closed  bool
	waiting int
}

func (q *pureQueue) gcMark(mark func(Value)) {
	for _, v := range q.items {
		mark(v)
	}
}

type pureMonitor struct {
	owner *RFiber
	depth int
}

func (m *pureMonitor) locked() bool {
	return m.owner != nil && m.owner.status != FiberTerminated
}

func (m *pureMonitor) enter(f *RFiber) bool {
	if !m.locked() {
		m.owner, m.depth = f, 1
		return true
	}
	if m.owner != f {
		return false
	}
	m.depth++
	return true
}

func (m *pureMonitor) exit() {
	m.depth--
	if m.depth == 0 {
		m.owner = nil
	}
}

type conditionWait struct{ signaled bool }

type rubyCondition struct {
	waits   []*conditionWait
	monitor *pureMonitor
}

func (cv *rubyCondition) wait(mrb *MrbState, deadline time.Time) error {
	w := &conditionWait{}
	cv.waits = append(cv.waits, w)
	defer func() {
		i := slices.Index(cv.waits, w)
		cv.waits = slices.Delete(cv.waits, i, i+1)
	}()
	_, err := mrb.waitThread(func() bool { return w.signaled }, deadline)
	return err
}

func (cv *rubyCondition) signal(all bool) {
	for _, w := range cv.waits {
		if !w.signaled {
			w.signaled = true
			if !all {
				return
			}
		}
	}
}

type pureRWLock struct {
	readers int
	writers int
}

func (mrb *MrbState) initConcurrency() {
	registerConcurrencyGems()
	initMonitorGem(mrb)

	threadErr := mrb.DefineClass("ThreadError", mrb.standardError)

	mrb.initFiber()
	threadCls := mrb.initThreads(threadErr)
	mrb.initRactor()

	// Mutex / Thread::Mutex (lock-free single-worker state machine)
	mutexCls := mrb.DefineClass("Mutex", mrb.objectClass)
	MrbSetInstanceTT(mutexCls, MrbTTCData)
	mrb.ConstSet(threadCls, mrb.Intern("Mutex"), mutexCls.Value())
	mutexCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		mrb.DataSetInterface(self, &pureMutex{})
		return self
	}, ArgsNone())
	getMutex := func(mrb *MrbState, self Value) *pureMutex {
		mx, _ := mrb.DataGetInterface(self).(*pureMutex)
		if mx == nil {
			mx = &pureMutex{}
			mrb.DataSetInterface(self, mx)
		}
		return mx
	}
	lockMutex := func(mrb *MrbState, mx *pureMutex) error {
		if err := mrb.checkTrap(); err != nil {
			return err
		}
		if mx.locked() && mx.owner.thread == mrb.c.thread {
			return mrb.errorf(threadErr, "deadlock; recursive locking")
		}
		if !mx.locked() {
			mx.owner = mrb.c.fib
			return nil
		}
		_, err := mrb.waitThread(func() bool { return !mx.locked() }, time.Time{})
		if err == nil {
			mx.owner = mrb.c.fib
		}
		return err
	}
	mutexCls.DefineMethodV("lock", func(mrb *MrbState, self Value) Value {
		if err := lockMutex(mrb, getMutex(mrb, self)); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())
	mutexCls.DefineMethodV("try_lock", func(mrb *MrbState, self Value) Value {
		mx := getMutex(mrb, self)
		if mx.locked() {
			return FalseValue()
		}
		mx.owner = mrb.c.fib
		return TrueValue()
	}, ArgsNone())
	mutexCls.DefineMethodV("unlock", func(mrb *MrbState, self Value) Value {
		mx := getMutex(mrb, self)
		if !mx.locked() {
			return mrb.Raise(threadErr, "Attempt to unlock a mutex which is not locked")
		}
		if mx.owner != mrb.c.fib {
			return mrb.Raise(threadErr, "Attempt to unlock a mutex which is locked by another thread/fiber")
		}
		mx.owner = nil
		return self
	}, ArgsNone())
	mutexCls.DefineMethodV("locked?", func(mrb *MrbState, self Value) Value {
		return BoolValue(getMutex(mrb, self).locked())
	}, ArgsNone())
	mutexCls.DefineMethodV("owned?", func(mrb *MrbState, self Value) Value {
		return BoolValue(getMutex(mrb, self).owner == mrb.c.fib)
	}, ArgsNone())
	mutexCls.DefineMethodV("synchronize", func(mrb *MrbState, self Value) Value {
		mx := getMutex(mrb, self)
		if err := lockMutex(mrb, mx); err != nil {
			return mrb.RaiseError(err)
		}
		defer func() { mx.owner = nil }()
		blk := mrb.iterBlock()
		res, err := mrb.Yield(blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, ArgsNone())

	// Queue / SizedQueue
	queueCls := mrb.DefineClass("Queue", mrb.objectClass)
	MrbSetInstanceTT(queueCls, MrbTTCData)
	mrb.ConstSet(threadCls, mrb.Intern("Queue"), queueCls.Value())
	sizedCls := mrb.DefineClass("SizedQueue", queueCls)
	MrbSetInstanceTT(sizedCls, MrbTTCData)
	mrb.ConstSet(threadCls, mrb.Intern("SizedQueue"), sizedCls.Value())

	getQueue := func(mrb *MrbState, self Value) *pureQueue {
		q, _ := mrb.DataGetInterface(self).(*pureQueue)
		if q == nil {
			q = &pureQueue{}
			mrb.DataSetInterface(self, q)
		}
		return q
	}
	queueCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		q := &pureQueue{}
		if a := mrb.GetArgs(); len(a) > 0 && a[0].Type() == MrbTTArray {
			q.items = append(q.items, RArraySlice(a[0])...)
		}
		mrb.DataSetInterface(self, q)
		return self
	}, ArgsOpt(1))
	sizedCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		maxV := mrb.GetArgsFirst()
		maxN := int(maxV.Int())
		if maxN <= 0 {
			return mrb.Raise(mrb.argumentError, "queue size must be positive")
		}
		mrb.DataSetInterface(self, &pureQueue{max: maxN})
		return self
	}, ArgsReq(1))
	sizedCls.DefineMethodV("max", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(getQueue(mrb, self).max))
	}, ArgsNone())
	sizedCls.DefineMethodV("max=", func(mrb *MrbState, self Value) Value {
		maxN := int(mrb.GetArgsFirst().Int())
		if maxN <= 0 {
			return mrb.Raise(mrb.argumentError, "queue size must be positive")
		}
		getQueue(mrb, self).max = maxN
		return IntValue(int64(maxN))
	}, ArgsReq(1))

	closedQueueErr := mrb.DefineClass("ClosedQueueError", mrb.stopIteration)
	queueTimeout := func(mrb *MrbState) (time.Time, error) {
		if kw := mrb.KeywordArgsValue(); kw.IsHash() {
			return mrb.threadDeadline(mrb.HashGet(kw, SymbolValue(mrb.Intern("timeout"))))
		}
		return time.Time{}, nil
	}
	qPush := func(mrb *MrbState, self Value) Value {
		q := getQueue(mrb, self)
		args := mrb.positionalArgs()
		deadline, err := queueTimeout(mrb)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !q.closed && q.max > 0 && len(q.items) >= q.max {
			if args.Item(1).Truthy() {
				return mrb.Raise(threadErr, "queue full")
			}
			q.waiting++
			defer func() { q.waiting-- }()
			ready, err := mrb.waitThread(func() bool {
				return q.closed || len(q.items) < q.max
			}, deadline)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !ready {
				return nilValue
			}
		}
		if q.closed {
			return mrb.Raise(closedQueueErr, "queue closed")
		}
		q.items = append(q.items, args[0])
		return self
	}
	queueCls.DefineMethodV("push", qPush, ArgsArg(1, 1)|ArgsKey(0, true))
	mrb.AliasMethod(queueCls, mrb.Intern("<<"), mrb.Intern("push"))
	mrb.AliasMethod(queueCls, mrb.Intern("enq"), mrb.Intern("push"))

	qPop := func(mrb *MrbState, self Value) Value {
		q := getQueue(mrb, self)
		deadline, err := queueTimeout(mrb)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if len(q.items) == 0 && !q.closed {
			if mrb.positionalArgs().Item(0).Truthy() {
				return mrb.Raise(threadErr, "queue empty")
			}
			q.waiting++
			defer func() { q.waiting-- }()
			if _, err := mrb.waitThread(func() bool {
				return len(q.items) > 0 || q.closed
			}, deadline); err != nil {
				return mrb.RaiseError(err)
			}
		}
		if len(q.items) == 0 {
			return nilValue
		}
		v := q.items[0]
		q.items[0] = nilValue
		q.items = q.items[1:]
		return mrb.takenOut(v)
	}
	queueCls.DefineMethodV("pop", qPop, ArgsOpt(1)|ArgsKey(0, true))
	queueCls.DefineMethodV("num_waiting", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(getQueue(mrb, self).waiting))
	}, ArgsNone())
	mrb.AliasMethod(queueCls, mrb.Intern("shift"), mrb.Intern("pop"))
	mrb.AliasMethod(queueCls, mrb.Intern("deq"), mrb.Intern("pop"))
	queueCls.DefineMethodV("empty?", func(mrb *MrbState, self Value) Value {
		return BoolValue(len(getQueue(mrb, self).items) == 0)
	}, ArgsNone())
	queueCls.DefineMethodV("size", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(len(getQueue(mrb, self).items)))
	}, ArgsNone())
	mrb.AliasMethod(queueCls, mrb.Intern("length"), mrb.Intern("size"))
	queueCls.DefineMethodV("clear", func(mrb *MrbState, self Value) Value {
		getQueue(mrb, self).items = nil
		return self
	}, ArgsNone())
	queueCls.DefineMethodV("close", func(mrb *MrbState, self Value) Value {
		getQueue(mrb, self).closed = true
		return self
	}, ArgsNone())
	queueCls.DefineMethodV("closed?", func(mrb *MrbState, self Value) Value {
		return BoolValue(getQueue(mrb, self).closed)
	}, ArgsNone())

	cvCls := mrb.DefineClassUnder(threadCls, "ConditionVariable", mrb.objectClass)
	MrbSetInstanceTT(cvCls, MrbTTCData)
	mrb.ConstSet(mrb.objectClass, mrb.Intern("ConditionVariable"), cvCls.Value())
	getCond := func(mrb *MrbState, self Value) *rubyCondition {
		if cv, ok := mrb.DataGetInterface(self).(*rubyCondition); ok {
			return cv
		}
		cv := &rubyCondition{}
		mrb.DataSetInterface(self, cv)
		return cv
	}
	cvCls.DefineMethodV("wait", func(mrb *MrbState, self Value) Value {
		mutex, timeout := mrb.GetArgs2()
		mx, _ := mrb.DataGetInterface(mutex).(*pureMutex)
		if mx == nil {
			return mrb.Raise(mrb.typeError, "expected Mutex")
		}
		if mx.owner != mrb.c.fib {
			return mrb.Raise(threadErr, "current fiber not owner")
		}
		deadline, err := mrb.threadDeadline(timeout)
		if err != nil {
			return mrb.RaiseError(err)
		}
		mx.owner = nil
		err = getCond(mrb, self).wait(mrb, deadline)
		if lockErr := lockMutex(mrb, mx); lockErr != nil {
			return mrb.RaiseError(lockErr)
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsArg(1, 1))
	cvCls.DefineMethodV("signal", func(mrb *MrbState, self Value) Value {
		getCond(mrb, self).signal(false)
		return self
	}, ArgsNone())
	cvCls.DefineMethodV("broadcast", func(mrb *MrbState, self Value) Value {
		getCond(mrb, self).signal(true)
		return self
	}, ArgsNone())
}

func initMonitorGem(mrb *MrbState) any {
	mixin := mrb.DefineModule("MonitorMixin")
	monCls := mrb.DefineClassUnder(mrb.DefineClass("Thread", mrb.objectClass), "Monitor", mrb.objectClass)
	mrb.ConstSet(mrb.objectClass, mrb.Intern("Monitor"), monCls.Value())
	MrbSetInstanceTT(monCls, MrbTTCData)
	mrb.IncludeModule(monCls, mixin)

	getMon := func(mrb *MrbState, self Value) *pureMonitor {
		if self.Type() == MrbTTCData {
			if pm, ok := mrb.DataGetInterface(self).(*pureMonitor); ok && pm != nil {
				return pm
			}
			pm := &pureMonitor{}
			mrb.DataSetInterface(self, pm)
			return pm
		}
		iv := mrb.GetIV(self, "@__mon_data")
		if iv.Type() == MrbTTCData {
			if pm, ok := mrb.DataGetInterface(iv).(*pureMonitor); ok && pm != nil {
				return pm
			}
		}
		pm := &pureMonitor{}
		_ = mrb.SetIV(self, "@__mon_data", mrb.DataWrapInterface(monCls, pm).Value())
		return pm
	}

	enterMonitor := func(mrb *MrbState, pm *pureMonitor) error {
		if err := mrb.checkTrap(); err != nil {
			return err
		}
		if pm.enter(mrb.c.fib) {
			return nil
		}
		if pm.owner.thread == mrb.c.thread {
			return mrb.errorf(mrb.ClassGet("ThreadError"), "deadlock; monitor held by another fiber")
		}
		_, err := mrb.waitThread(func() bool { return !pm.locked() }, time.Time{})
		if err == nil {
			pm.enter(mrb.c.fib)
		}
		return err
	}
	monEnter := func(mrb *MrbState, self Value) Value {
		return mrb.RaiseError(enterMonitor(mrb, getMon(mrb, self)))
	}
	monTryEnter := func(mrb *MrbState, self Value) Value {
		return BoolValue(getMon(mrb, self).enter(mrb.c.fib))
	}
	monExit := func(mrb *MrbState, self Value) Value {
		pm := getMon(mrb, self)
		if pm.owner != mrb.c.fib {
			return mrb.Raise(mrb.ClassGet("ThreadError"), "current fiber not owner")
		}
		pm.exit()
		return nilValue
	}
	monSync := func(mrb *MrbState, self Value) Value {
		pm := getMon(mrb, self)
		if err := enterMonitor(mrb, pm); err != nil {
			return mrb.RaiseError(err)
		}
		defer pm.exit()
		res, err := mrb.Yield(mrb.iterBlock())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}
	monOwned := func(mrb *MrbState, self Value) Value {
		return BoolValue(getMon(mrb, self).owner == mrb.c.fib)
	}
	cvCls := mrb.DefineClassUnder(monCls, "ConditionVariable", mrb.objectClass)
	mrb.ConstSet(mixin, mrb.Intern("ConditionVariable"), cvCls.Value())
	MrbSetInstanceTT(cvCls, MrbTTCData)
	cvCls.DefineMethodV("wait", func(mrb *MrbState, self Value) Value {
		cv, _ := mrb.DataGetInterface(self).(*rubyCondition)
		if cv == nil || cv.monitor.owner != mrb.c.fib {
			return mrb.Raise(mrb.ClassGet("ThreadError"), "current fiber not owner")
		}
		deadline, err := mrb.threadDeadline(mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		pm := cv.monitor
		depth := pm.depth
		pm.owner, pm.depth = nil, 0
		err = cv.wait(mrb, deadline)
		if lockErr := enterMonitor(mrb, pm); lockErr != nil {
			return mrb.RaiseError(lockErr)
		}
		pm.depth = depth
		if err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsOpt(1))
	// Active Record's load interlock uses wait_while even when uncontended.
	waitWhile := func(truthy bool) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			block := mrb.iterBlock()
			for {
				predicate, err := mrb.Yield(block)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if predicate.Bool() != truthy {
					return nilValue
				}
				if _, err := mrb.Funcall(self, "wait"); err != nil {
					return mrb.RaiseError(err)
				}
			}
		}
	}
	cvCls.DefineMethodV("wait_while", waitWhile(true), ArgsNone())
	cvCls.DefineMethodV("wait_until", waitWhile(false), ArgsNone())
	signal := func(all bool) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			cv, _ := mrb.DataGetInterface(self).(*rubyCondition)
			if cv == nil || cv.monitor.owner != mrb.c.fib {
				return mrb.Raise(mrb.ClassGet("ThreadError"), "current fiber not owner")
			}
			cv.signal(all)
			return self
		}
	}
	cvCls.DefineMethodV("signal", signal(false), ArgsNone())
	cvCls.DefineMethodV("broadcast", signal(true), ArgsNone())
	newCond := func(mrb *MrbState, self Value) Value {
		return mrb.DataWrapInterface(cvCls, &rubyCondition{monitor: getMon(mrb, self)}).Value()
	}

	mixin.DefineMethodV("mon_enter", monEnter, ArgsNone())
	mixin.DefineMethodV("mon_try_enter", monTryEnter, ArgsNone())
	mixin.DefineMethodV("mon_exit", monExit, ArgsNone())
	mixin.DefineMethodV("mon_synchronize", monSync, ArgsNone())
	mrb.AliasMethod(mixin, mrb.Intern("synchronize"), mrb.Intern("mon_synchronize"))
	mixin.DefineMethodV("mon_owned?", monOwned, ArgsNone())
	mixin.DefineMethodV("new_cond", newCond, ArgsNone())
	mixin.DefineMethodV("mon_locked?", func(mrb *MrbState, self Value) Value {
		return BoolValue(getMon(mrb, self).locked())
	}, ArgsNone())
	mrb.AliasMethod(mixin, mrb.Intern("try_mon_enter"), mrb.Intern("mon_try_enter"))
	// private, as MRI's: mon_initialize sets the monitor up (here it starts a
	// fresh one; it is also made on first use), mon_check_owner raises
	// ThreadError unless the current thread holds it
	mrb.DefineMethodRaw(mixin, mrb.Intern("mon_initialize"), Method{Func: func(mrb *MrbState, self Value) Value {
		if self.Type() == MrbTTCData {
			mrb.DataSetInterface(self, &pureMonitor{})
		} else {
			_ = mrb.SetIV(self, "@__mon_data", mrb.DataWrapInterface(monCls, &pureMonitor{}).Value())
		}
		return nilValue
	}, Aspec: ArgsNone(), Vis: VisPrivate})
	mrb.DefineMethodRaw(mixin, mrb.Intern("mon_check_owner"), Method{Func: func(mrb *MrbState, self Value) Value {
		if getMon(mrb, self).owner != mrb.c.fib {
			return mrb.Raise(mrb.ClassGet("ThreadError"), "current fiber not owner")
		}
		return nilValue
	}, Aspec: ArgsNone(), Vis: VisPrivate})

	monCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		mrb.DataSetInterface(self, &pureMonitor{})
		return self
	}, ArgsNone())
	monCls.DefineMethodV("enter", monEnter, ArgsNone())
	monCls.DefineMethodV("try_enter", monTryEnter, ArgsNone())
	monCls.DefineMethodV("exit", monExit, ArgsNone())
	return nil
}

func initConcurrentRubyGem(mrb *MrbState) any {
	mod := mrb.DefineModule("Concurrent")

	// ProcessorCounter
	nCPU := int64(runtime.NumCPU())
	mod.DefineClassMethodV("processor_count", func(mrb *MrbState, _ Value) Value { return IntValue(nCPU) }, ArgsNone())
	mod.DefineClassMethodV("physical_processor_count", func(mrb *MrbState, _ Value) Value { return IntValue(nCPU) }, ArgsNone())

	// Concurrent::Hash < Hash, Concurrent::Array < Array
	ch := mrb.DefineClassUnder(mod, "Hash", mrb.hashClass)
	_ = ch
	ca := mrb.DefineClassUnder(mod, "Array", mrb.arrayClass)
	_ = ca

	// Concurrent::Map (single-worker lock-free wrapper around RHash)
	mapCls := mrb.DefineClassUnder(mod, "Map", mrb.objectClass)
	getMapHash := func(mrb *MrbState, self Value) Value {
		h := mrb.GetIV(self, "@__h")
		if h.Type() != MrbTTHash {
			h = mrb.HashNew()
			_ = mrb.SetIV(self, "@__h", h)
		}
		return h
	}
	mapCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		_ = mrb.SetIV(self, "@__h", mrb.HashNew())
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			_ = mrb.SetIV(self, "@__def", blk)
		}
		return self
	}, ArgsOpt(1))
	mapCls.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
		k := mrb.GetArgsFirst()
		h := getMapHash(mrb, self)
		if v, ok := h.hash().get(mrb, k); ok {
			return v
		}
		if def := mrb.GetIV(self, "@__def"); !def.IsNil() {
			v, err := mrb.Yield(def, self, k)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		return nilValue
	}, ArgsReq(1))
	mrb.AliasMethod(mapCls, mrb.Intern("get"), mrb.Intern("[]"))
	mapCls.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		mrb.HashSet(getMapHash(mrb, self), k, v)
		return v
	}, ArgsReq(2))
	mrb.AliasMethod(mapCls, mrb.Intern("put"), mrb.Intern("[]="))
	mapCls.DefineMethodV("fetch", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		k := a.Item(0)
		h := getMapHash(mrb, self)
		if v, ok := h.hash().get(mrb, k); ok {
			return v
		}
		if blk := mrb.iterBlock(); !blk.IsNil() {
			v, err := mrb.Yield(blk, k)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		if len(a) >= 2 {
			return a[1]
		}
		return mrb.Raisef(mrb.keyError, "key not found: %s", mrb.inspectString(k))
	}, ArgsArg(1, 1))
	mapCls.DefineMethodV("fetch_or_store", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		k := a.Item(0)
		h := getMapHash(mrb, self)
		if v, ok := h.hash().get(mrb, k); ok {
			return v
		}
		var val Value
		if blk := mrb.iterBlock(); !blk.IsNil() {
			var err error
			val, err = mrb.Yield(blk, k)
			if err != nil {
				return mrb.RaiseError(err)
			}
		} else if len(a) >= 2 {
			val = a[1]
		}
		mrb.HashSet(h, k, val)
		return val
	}, ArgsArg(1, 1))
	mapCls.DefineMethodV("put_if_absent", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		h := getMapHash(mrb, self)
		if cur, ok := h.hash().get(mrb, k); ok {
			return cur
		}
		mrb.HashSet(h, k, v)
		return nilValue
	}, ArgsReq(2))
	mapCls.DefineMethodV("compute_if_absent", func(mrb *MrbState, self Value) Value {
		k := mrb.GetArgsFirst()
		h := getMapHash(mrb, self)
		if cur, ok := h.hash().get(mrb, k); ok {
			return cur
		}
		val, err := mrb.Yield(mrb.iterBlock())
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.HashSet(h, k, val)
		return val
	}, ArgsReq(1))
	mapCls.DefineMethodV("compute", func(mrb *MrbState, self Value) Value {
		k := mrb.GetArgsFirst()
		h := getMapHash(mrb, self)
		cur, _ := h.hash().get(mrb, k)
		val, err := mrb.Yield(mrb.iterBlock(), cur)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if val.IsNil() {
			h.hash().delete(mrb, k)
		} else {
			mrb.HashSet(h, k, val)
		}
		return val
	}, ArgsReq(1))
	mapCls.DefineMethodV("each", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		h := getMapHash(mrb, self)
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		if _, err := mrb.FuncallArgv(h, mrb.Intern("each"), nil, blk.proc()); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, ArgsNone())
	mrb.AliasMethod(mapCls, mrb.Intern("each_pair"), mrb.Intern("each"))
	mapCls.DefineMethodV("delete", func(mrb *MrbState, self Value) Value {
		v, _ := getMapHash(mrb, self).hash().delete(mrb, mrb.GetArgsFirst())
		return mrb.takenOut(v)
	}, ArgsReq(1))
	mapCls.DefineMethodV("delete_pair", func(mrb *MrbState, self Value) Value {
		k, expected := mrb.GetArgs2()
		h := getMapHash(mrb, self)
		cur, ok := h.hash().get(mrb, k)
		if !ok {
			return FalseValue()
		}
		eq, err := mrb.Funcall(cur, "==", expected)
		if err != nil || !eq.Truthy() {
			return FalseValue()
		}
		h.hash().delete(mrb, k)
		return TrueValue()
	}, ArgsReq(2))
	mapCls.DefineMethodV("key?", func(mrb *MrbState, self Value) Value {
		_, ok := getMapHash(mrb, self).hash().get(mrb, mrb.GetArgsFirst())
		return BoolValue(ok)
	}, ArgsReq(1))
	mapCls.DefineMethodV("keys", func(mrb *MrbState, self Value) Value {
		return mrb.HashKeys(getMapHash(mrb, self))
	}, ArgsNone())
	mapCls.DefineMethodV("values", func(mrb *MrbState, self Value) Value {
		var out []Value
		getMapHash(mrb, self).hash().each(func(_, v Value) bool { out = append(out, v); return true })
		return mrb.aryValue(out)
	}, ArgsNone())
	mapCls.DefineMethodV("each_pair", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		for _, kv := range RHashEntries(getMapHash(mrb, self)) {
			if _, err := mrb.Yield(blk, kv[0], kv[1]); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone())
	mapCls.DefineMethodV("each_key", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		for _, kv := range RHashEntries(getMapHash(mrb, self)) {
			if _, err := mrb.Yield(blk, kv[0]); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone())
	mapCls.DefineMethodV("each_value", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		for _, kv := range RHashEntries(getMapHash(mrb, self)) {
			if _, err := mrb.Yield(blk, kv[1]); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone())
	mapCls.DefineMethodV("empty?", func(mrb *MrbState, self Value) Value {
		return BoolValue(getMapHash(mrb, self).hash().nlive == 0)
	}, ArgsNone())
	mapCls.DefineMethodV("size", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(getMapHash(mrb, self).hash().nlive))
	}, ArgsNone())
	mapCls.DefineMethodV("clear", func(mrb *MrbState, self Value) Value {
		getMapHash(mrb, self).hash().clear(mrb)
		return self
	}, ArgsNone())

	// AtomicBoolean
	abCls := mrb.DefineClassUnder(mod, "AtomicBoolean", mrb.objectClass)
	abCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		v := false
		if a := mrb.GetArgs(); len(a) > 0 {
			v = a[0].Truthy()
		}
		_ = mrb.SetIV(self, "@__val", BoolValue(v))
		return self
	}, ArgsOpt(1))
	abCls.DefineMethodV("value", func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.GetIV(self, "@__val").Truthy())
	}, ArgsNone())
	abCls.DefineMethodV("value=", func(mrb *MrbState, self Value) Value {
		b := BoolValue(mrb.GetArgsFirst().Truthy())
		_ = mrb.SetIV(self, "@__val", b)
		return b
	}, ArgsReq(1))
	abCls.DefineMethodV("true?", func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.GetIV(self, "@__val").Truthy())
	}, ArgsNone())
	abCls.DefineMethodV("false?", func(mrb *MrbState, self Value) Value {
		return BoolValue(!mrb.GetIV(self, "@__val").Truthy())
	}, ArgsNone())
	abCls.DefineMethodV("make_true", func(mrb *MrbState, self Value) Value {
		if mrb.GetIV(self, "@__val").Truthy() {
			return FalseValue()
		}
		_ = mrb.SetIV(self, "@__val", TrueValue())
		return TrueValue()
	}, ArgsNone())
	abCls.DefineMethodV("make_false", func(mrb *MrbState, self Value) Value {
		if !mrb.GetIV(self, "@__val").Truthy() {
			return FalseValue()
		}
		_ = mrb.SetIV(self, "@__val", FalseValue())
		return TrueValue()
	}, ArgsNone())

	// AtomicFixnum
	afCls := mrb.DefineClassUnder(mod, "AtomicFixnum", mrb.objectClass)
	afCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		var n int64
		if a := mrb.GetArgs(); len(a) > 0 {
			n = a[0].Int()
		}
		_ = mrb.SetIV(self, "@__val", IntValue(n))
		return self
	}, ArgsOpt(1))
	afCls.DefineMethodV("value", func(mrb *MrbState, self Value) Value {
		return IntValue(mrb.GetIV(self, "@__val").Int())
	}, ArgsNone())
	afCls.DefineMethodV("value=", func(mrb *MrbState, self Value) Value {
		v := IntValue(mrb.GetArgsFirst().Int())
		_ = mrb.SetIV(self, "@__val", v)
		return v
	}, ArgsReq(1))
	afCls.DefineMethodV("increment", func(mrb *MrbState, self Value) Value {
		delta := int64(1)
		if a := mrb.GetArgs(); len(a) > 0 {
			delta = a[0].Int()
		}
		nv := IntValue(mrb.GetIV(self, "@__val").Int() + delta)
		_ = mrb.SetIV(self, "@__val", nv)
		return nv
	}, ArgsOpt(1))
	afCls.DefineMethodV("decrement", func(mrb *MrbState, self Value) Value {
		delta := int64(1)
		if a := mrb.GetArgs(); len(a) > 0 {
			delta = a[0].Int()
		}
		nv := IntValue(mrb.GetIV(self, "@__val").Int() - delta)
		_ = mrb.SetIV(self, "@__val", nv)
		return nv
	}, ArgsOpt(1))
	afCls.DefineMethodV("compare_and_set", func(mrb *MrbState, self Value) Value {
		exp, upd := mrb.GetArgs2()
		if mrb.GetIV(self, "@__val").Int() != exp.Int() {
			return FalseValue()
		}
		_ = mrb.SetIV(self, "@__val", IntValue(upd.Int()))
		return TrueValue()
	}, ArgsReq(2))
	afCls.DefineMethodV("update", func(mrb *MrbState, self Value) Value {
		cur := mrb.GetIV(self, "@__val")
		res, err := mrb.Yield(mrb.iterBlock(), cur)
		if err != nil {
			return mrb.RaiseError(err)
		}
		nv := IntValue(res.Int())
		_ = mrb.SetIV(self, "@__val", nv)
		return nv
	}, ArgsNone())

	// AtomicReference
	arCls := mrb.DefineClassUnder(mod, "AtomicReference", mrb.objectClass)
	arCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		v := nilValue
		if a := mrb.GetArgs(); len(a) > 0 {
			v = a[0]
		}
		_ = mrb.SetIV(self, "@__val", v)
		return self
	}, ArgsOpt(1))
	arCls.DefineMethodV("get", func(mrb *MrbState, self Value) Value { return mrb.GetIV(self, "@__val") }, ArgsNone())
	mrb.AliasMethod(arCls, mrb.Intern("value"), mrb.Intern("get"))
	arCls.DefineMethodV("set", func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		_ = mrb.SetIV(self, "@__val", v)
		return v
	}, ArgsReq(1))
	mrb.AliasMethod(arCls, mrb.Intern("value="), mrb.Intern("set"))
	arCls.DefineMethodV("get_and_set", func(mrb *MrbState, self Value) Value {
		old := mrb.GetIV(self, "@__val")
		_ = mrb.SetIV(self, "@__val", mrb.GetArgsFirst())
		return mrb.takenOut(old)
	}, ArgsReq(1))
	mrb.AliasMethod(arCls, mrb.Intern("swap"), mrb.Intern("get_and_set"))
	arCls.DefineMethodV("compare_and_set", func(mrb *MrbState, self Value) Value {
		exp, upd := mrb.GetArgs2()
		cur := mrb.GetIV(self, "@__val")
		var same bool
		if cur.Type() == MrbTTFloat && exp.Type() == MrbTTFloat && math.IsNaN(cur.Float()) && math.IsNaN(exp.Float()) {
			same = true
		} else if cur.Type() == MrbTTInteger || cur.Type() == MrbTTFloat {
			eq, err := mrb.Funcall(cur, "==", exp)
			same = err == nil && eq.Truthy()
		} else {
			same = cur.Identical(exp)
		}
		if !same {
			return FalseValue()
		}
		_ = mrb.SetIV(self, "@__val", upd)
		return TrueValue()
	}, ArgsReq(2))
	arCls.DefineMethodV("update", func(mrb *MrbState, self Value) Value {
		cur := mrb.GetIV(self, "@__val")
		res, err := mrb.Yield(mrb.iterBlock(), cur)
		if err != nil {
			return mrb.RaiseError(err)
		}
		_ = mrb.SetIV(self, "@__val", res)
		return res
	}, ArgsNone())

	// ThreadLocalVar (single-worker; isolated per MrbState)
	tlvCls := mrb.DefineClassUnder(mod, "ThreadLocalVar", mrb.objectClass)
	tlvCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		v := nilValue
		if a := mrb.GetArgs(); len(a) > 0 {
			v = a[0]
		}
		_ = mrb.SetIV(self, "@__val", v)
		return self
	}, ArgsOpt(1))
	tlvCls.DefineMethodV("value", func(mrb *MrbState, self Value) Value {
		return mrb.GetIV(self, "@__val")
	}, ArgsNone())
	tlvCls.DefineMethodV("value=", func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		_ = mrb.SetIV(self, "@__val", v)
		return v
	}, ArgsReq(1))
	tlvCls.DefineMethodV("bind", func(mrb *MrbState, self Value) Value {
		prev := mrb.GetIV(self, "@__val")
		_ = mrb.SetIV(self, "@__val", mrb.GetArgsFirst())
		defer func() { _ = mrb.SetIV(self, "@__val", prev) }()
		res, err := mrb.Yield(mrb.iterBlock())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, ArgsReq(1))

	// ReentrantReadWriteLock
	rwCls := mrb.DefineClassUnder(mod, "ReentrantReadWriteLock", mrb.objectClass)
	mod.Const("ReadWriteLock", rwCls.Value())
	MrbSetInstanceTT(rwCls, MrbTTCData)
	getRW := func(mrb *MrbState, self Value) *pureRWLock {
		rw, _ := mrb.DataGetInterface(self).(*pureRWLock)
		if rw == nil {
			rw = &pureRWLock{}
			mrb.DataSetInterface(self, rw)
		}
		return rw
	}
	rwCls.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		mrb.DataSetInterface(self, &pureRWLock{})
		return self
	}, ArgsNone())
	rwCls.DefineMethodV("acquire_read_lock", func(mrb *MrbState, self Value) Value {
		getRW(mrb, self).readers++
		return TrueValue()
	}, ArgsNone())
	rwCls.DefineMethodV("release_read_lock", func(mrb *MrbState, self Value) Value {
		rw := getRW(mrb, self)
		if rw.readers > 0 {
			rw.readers--
		}
		return TrueValue()
	}, ArgsNone())
	rwCls.DefineMethodV("acquire_write_lock", func(mrb *MrbState, self Value) Value {
		getRW(mrb, self).writers++
		return TrueValue()
	}, ArgsNone())
	rwCls.DefineMethodV("release_write_lock", func(mrb *MrbState, self Value) Value {
		rw := getRW(mrb, self)
		if rw.writers > 0 {
			rw.writers--
		}
		return TrueValue()
	}, ArgsNone())
	rwCls.DefineMethodV("with_read_lock", func(mrb *MrbState, self Value) Value {
		rw := getRW(mrb, self)
		rw.readers++
		defer func() { rw.readers-- }()
		res, err := mrb.Yield(mrb.iterBlock())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, ArgsNone())
	rwCls.DefineMethodV("with_write_lock", func(mrb *MrbState, self Value) Value {
		rw := getRW(mrb, self)
		rw.writers++
		defer func() { rw.writers-- }()
		res, err := mrb.Yield(mrb.iterBlock())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}, ArgsNone())

	return nil
}
