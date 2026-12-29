package pure

import (
	"runtime"
	"slices"
)

// RFiber is a Ruby Fiber with its own Ruby and Go stacks.
type RFiber struct {
	RBasic
	cxt          *Context
	status       FiberState
	body         *RProc
	storage      Value
	threadLocals Value
	thread       *rubyThread
	blocking     bool
	in           chan fiberInput
	out          chan fiberResult
	// parked is the fiber's interpreter scratch while it is suspended in
	// Fiber.yield (a Go local of its goroutine): marked with the fiber
	parked *fiberStack
}

// FiberState is enum mrb_fiber_state.
type FiberState uint8

const (
	FiberCreated FiberState = iota
	FiberRunning
	FiberResumed
	FiberSuspended
	FiberTransferred
	FiberTerminated
)

type fiberInput struct {
	args []Value
	kw   Value
	stop bool
}

type fiberResult struct {
	value Value
	err   error
}

// The channels hand over exclusive access to the interpreter. Save scratch
// tied to the current call stack along with its context. Objects, methods,
// constants and lookup caches are shared by the fibers of the same thread.
type fiberStack struct {
	context     *Context
	exc         *RBasic
	frameless   framelessCall
	inspecting  []*RBasic
	kwScratch   []Value
	argScratch  []Value
	aotScope    *AotScope
	aotPrivate  bool
	aotPublic   bool
	aotDepth    int
	aotDisabled int
	aotArgs     []Value
	aotStrict   []aotStrictFrame // its running lambdas: another's return is not to them
	// errinfo is $!, which MRI keeps per thread and fiber (ec->errinfo)
	errinfo Value
	// arena is the GC arena: each fiber has its own, as each thread does
	// (thread.go), since a VM loop trims the arena to the height it had
	// when it started, and a resumed fiber's loop started long before
	arena []uint32
}

func (mrb *MrbState) fiberStack() fiberStack {
	s := fiberStack{
		context: mrb.c, exc: mrb.exc, frameless: mrb.fl,
		inspecting: mrb.inspecting, kwScratch: mrb.kwScratch, argScratch: mrb.argScratch,
		errinfo: mrb.GVGet(mrb.sym.errinfo), arena: mrb.gcArena,
	}
	if aot := mrb.aot; aot != nil {
		s.aotScope, s.aotPrivate, s.aotPublic = aot.scope, aot.scopePrivate, aot.defPublic
		s.aotDepth, s.aotDisabled = aot.depth, aot.intDisabled
		s.aotArgs, s.aotStrict = aot.argBuf, aot.directStrict
	}
	return s
}

// gcMark marks the values a saved fiberStack holds: a switched-out thread's
// or fiber's frames, exception and scratch, compiled calls' arguments
// included (which live nowhere else while another one runs).
func (s *fiberStack) gcMark(markVal func(Value), markBasic func(*RBasic), markVals func([]Value), markContext func(*Context), markID func(uint32)) {
	for _, id := range s.arena {
		markID(id)
	}
	markContext(s.context)
	markBasic(s.exc)
	if s.frameless.active {
		markVals(s.frameless.args)
	}
	for _, b := range s.inspecting {
		markBasic(b)
	}
	markVals(s.kwScratch)
	markVals(s.argScratch)
	markVals(s.aotArgs)
	markVal(s.errinfo)
}

func (mrb *MrbState) setFiberStack(s fiberStack) {
	mrb.c, mrb.exc, mrb.fl = s.context, s.exc, s.frameless
	mrb.inspecting, mrb.kwScratch, mrb.argScratch = s.inspecting, s.kwScratch, s.argScratch
	if s.errinfo == 0 {
		s.errinfo = nilValue // a new thread's or fiber's
	}
	mrb.GVSet(mrb.sym.errinfo, s.errinfo)
	if s.arena == nil {
		s.arena = make([]uint32, 0, 64) // a new fiber's
	}
	mrb.gcArena = s.arena
	if aot := mrb.aot; aot != nil {
		aot.scope, aot.scopePrivate, aot.defPublic = s.aotScope, s.aotPrivate, s.aotPublic
		aot.depth, aot.intDisabled = s.aotDepth, s.aotDisabled
		aot.argBuf, aot.directStrict = s.aotArgs, s.aotStrict
	}
}

func (mrb *MrbState) initFiber() {
	cls := mrb.DefineClass("Fiber", mrb.objectClass)
	MrbSetInstanceTT(cls, MrbTTFiber)
	mrb.fiberError = mrb.DefineClass("FiberError", mrb.standardError)
	root := mrb.allocObject(cls).fiber()
	root.cxt, root.status, root.blocking = mrb.c, FiberRunning, true
	mrb.c.fib = root

	cls.DefineMethodV("initialize", fiberInitialize, ArgsRest()|ArgsKey(0, true)|ArgsBlock())
	cls.DefineMethodV("resume", fiberResume, ArgsRest()|ArgsKey(0, true))
	cls.DefineMethodV("alive?", func(_ *MrbState, self Value) Value {
		f := self.fiber()
		return BoolValue(f.cxt != nil && f.status != FiberTerminated)
	}, ArgsNone())
	cls.DefineMethodV("blocking?", func(_ *MrbState, self Value) Value {
		return BoolValue(self.fiber().blocking)
	}, ArgsNone())
	cls.DefineClassMethodV("current", func(mrb *MrbState, _ Value) Value {
		return objValue(&mrb.c.fib.RBasic)
	}, ArgsNone())
	cls.DefineClassMethodV("yield", fiberYield, ArgsAny())
	cls.DefineClassMethodV("blocking?", func(mrb *MrbState, _ Value) Value {
		if mrb.c.fib.blocking {
			return IntValue(1)
		}
		return FalseValue()
	}, ArgsNone())
	cls.DefineClassMethodV("[]", func(mrb *MrbState, _ Value) Value {
		key, err := mrb.fiberStorageKey(mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if h := mrb.c.fib.storage; h.IsHash() {
			return mrb.HashGet(h, key)
		}
		return nilValue
	}, ArgsReq(1))
	cls.DefineClassMethodV("[]=", func(mrb *MrbState, _ Value) Value {
		arg, v := mrb.GetArgs2()
		key, err := mrb.fiberStorageKey(arg)
		if err != nil {
			return mrb.RaiseError(err)
		}
		f := mrb.c.fib
		if v.IsNil() {
			if f.storage.IsHash() {
				mrb.HashDeleteKey(f.storage, key)
			}
			return v
		}
		if !f.storage.IsHash() {
			f.storage = mrb.HashNew()
			mrb.wb(&f.RBasic, f.storage)
		}
		mrb.HashSet(f.storage, key, v)
		return v
	}, ArgsReq(2))
	cls.DefineMethodV("storage", func(mrb *MrbState, self Value) Value {
		f := self.fiber()
		if f != mrb.c.fib {
			return mrb.Raise(mrb.argumentError, "Fiber storage can only be accessed from the Fiber it belongs to")
		}
		if f.storage.IsHash() {
			return mrb.HashDup(f.storage)
		}
		return nilValue
	}, ArgsNone())
	cls.DefineMethodV("storage=", func(mrb *MrbState, self Value) Value {
		f := self.fiber()
		if f != mrb.c.fib {
			return mrb.Raise(mrb.argumentError, "Fiber storage can only be accessed from the Fiber it belongs to")
		}
		h := mrb.GetArgsFirst()
		if err := mrb.checkFiberStorage(h); err != nil {
			return mrb.RaiseError(err)
		}
		f.storage = nilValue
		if h.IsHash() {
			f.storage = mrb.HashDup(h)
			mrb.wb(&f.RBasic, f.storage)
		}
		return h
	}, ArgsReq(1))
}

func (mrb *MrbState) fiberStorageKey(key Value) (Value, error) {
	if key.IsSym() {
		return key, nil
	}
	s, err := mrb.convertType(key, MrbTTString, "String", "to_str")
	if err != nil {
		return nilValue, err
	}
	return SymbolValue(mrb.InternBytes(s.Bytes())), nil
}

func (mrb *MrbState) checkFiberStorage(h Value) error {
	if h.IsNil() {
		return nil
	}
	if !h.IsHash() {
		return mrb.errorf(mrb.typeError, "storage must be a hash or nil")
	}
	if err := mrb.CheckFrozen(h); err != nil {
		return err
	}
	for _, key := range mrb.HashKeys(h).ary().slice() {
		if !key.IsSym() {
			return mrb.errorf(mrb.typeError, "fiber storage key must be a Symbol")
		}
	}
	return nil
}

func fiberInitialize(mrb *MrbState, self Value) Value {
	f := self.fiber()
	body := mrb.GetArgsBlock()
	if body.IsNil() {
		return mrb.Raise(mrb.argumentError, "tried to create Proc object without a block")
	}
	if f.cxt != nil || f.status != FiberCreated {
		return mrb.Raise(mrb.fiberError, "cannot initialize an initialized fiber")
	}
	if n := len(mrb.positionalArgs()); n != 0 {
		return mrb.RaiseError(mrb.argnumErrorRange(n, 0, 0))
	}
	storage := TrueValue()
	if kw := mrb.KeywordArgsValue(); kw.IsHash() {
		for _, k := range mrb.HashKeys(kw).ary().slice() {
			switch mrb.Name(k.Sym()) {
			case "storage":
				storage = mrb.HashGet(kw, k)
			case "blocking":
				f.blocking = mrb.HashGet(kw, k).Truthy()
			default:
				return mrb.Raisef(mrb.argumentError, "unknown keyword: %s", mrb.inspectString(k))
			}
		}
	}
	if storage.IsTrue() {
		storage = mrb.c.fib.storage
	} else if err := mrb.checkFiberStorage(storage); err != nil {
		return mrb.RaiseError(err)
	}
	if storage.IsHash() {
		storage = mrb.HashDup(storage)
	}
	f.storage, f.body = storage, body.proc()
	mrb.wb(&f.RBasic, f.storage)
	mrb.wbBasic(&f.RBasic, &f.body.RBasic)
	f.cxt = newContext()
	f.cxt.fib, f.cxt.thread = f, mrb.c.thread
	f.thread = mrb.c.thread
	return self
}

func fiberResume(mrb *MrbState, self Value) Value {
	f, caller := self.fiber(), mrb.c.fib
	switch {
	case f.cxt != nil && f.cxt.thread != mrb.c.thread:
		return mrb.Raise(mrb.fiberError, "fiber called across threads")
	case f == caller:
		return mrb.Raise(mrb.fiberError, "attempt to resume the current fiber")
	case f.status == FiberResumed && f == mrb.c.thread.fiber:
		return mrb.Raise(mrb.fiberError, "attempt to resume a resuming fiber")
	case f.status == FiberRunning || f.status == FiberResumed:
		return mrb.Raise(mrb.fiberError, "attempt to resume a resumed fiber (double resume)")
	case f.cxt == nil || f.status == FiberTerminated:
		return mrb.Raise(mrb.fiberError, "attempt to resume a terminated fiber")
	}
	input := fiberInput{args: slices.Clone(mrb.positionalArgs()), kw: mrb.KeywordArgsValue()}
	saved := mrb.fiberStack()
	// the caller's scratch is a GC root while the fiber runs
	if mrb.parkedStacks == nil {
		mrb.parkedStacks = make(map[*fiberStack]struct{})
	}
	mrb.parkedStacks[&saved] = struct{}{}
	caller.status = FiberResumed
	if f.status == FiberCreated {
		f.in, f.out = make(chan fiberInput), make(chan fiberResult)
		if mrb.fibers == nil {
			mrb.fibers = make(map[*RFiber]struct{})
		}
		mrb.fibers[f] = struct{}{}
		go mrb.runFiber(f, input)
	} else {
		f.in <- input
	}
	result := <-f.out
	delete(mrb.parkedStacks, &saved)
	mrb.setFiberStack(saved)
	caller.status = FiberRunning
	if f.status == FiberTerminated {
		delete(mrb.fibers, f)
	}
	if err := mrb.checkThreadStop(); err != nil {
		return mrb.RaiseError(err)
	}
	if result.err != nil {
		return mrb.RaiseError(result.err)
	}
	return result.value
}

func fiberYield(mrb *MrbState, _ Value) Value {
	f := mrb.c.fib
	if f.in == nil {
		return mrb.Raise(mrb.fiberError, "attempt to yield on a not resumed fiber")
	}
	value := mrb.fiberValues(mrb.GetArgs())
	saved := mrb.fiberStack()
	f.status = FiberSuspended
	f.parked = &saved
	f.out <- fiberResult{value: value}
	input := <-f.in
	f.parked = nil
	mrb.setFiberStack(saved)
	f.status = FiberRunning
	if input.stop {
		// Close discards the Ruby stack. Let Go callbacks release their
		// resources before acknowledging that the parked goroutine is gone.
		runtime.Goexit()
	}
	if input.kw.IsHash() && input.kw.hash().size() != 0 {
		input.args = append(input.args, input.kw)
	}
	return mrb.fiberValues(input.args)
}

func (mrb *MrbState) fiberValues(args []Value) Value {
	switch len(args) {
	case 0:
		return nilValue
	case 1:
		return args[0]
	default:
		return mrb.AryNewFromValues(args...)
	}
}

func (mrb *MrbState) runFiber(f *RFiber, input fiberInput) {
	var result fiberResult
	defer func() {
		if recovered := recover(); recovered != nil {
			panicStack(recovered)
			result.err = mrb.errorf(mrb.runtimeError, "Go panic: %s", toString(recovered))
		}
		f.status = FiberTerminated
		f.body = nil
		f.cxt = nil
		f.out <- result
	}()
	mrb.setFiberStack(fiberStack{context: f.cxt})
	f.status = FiberRunning
	result.value, result.err = mrb.CallProcKw(f.body, procSelf(f.body), input.args, input.kw, nil)
}

func (mrb *MrbState) closeFibers() {
	if len(mrb.fibers) == 0 {
		return
	}
	saved := mrb.fiberStack()
	for f := range mrb.fibers {
		f.in <- fiberInput{stop: true}
		<-f.out
		delete(mrb.fibers, f)
	}
	mrb.setFiberStack(saved)
}

// stopDeadFibers ends the goroutines of suspended fibers the GC freed (no
// ensure clause runs, as when MRI frees a suspended fiber). The interpreter
// state (its GC arena included) is the running code's again afterwards.
func (mrb *MrbState) stopDeadFibers(dead []*RFiber) {
	saved := mrb.fiberStack()
	for _, f := range dead {
		f.in <- fiberInput{stop: true}
		<-f.out
	}
	mrb.setFiberStack(saved)
}

func (mrb *MrbState) fiberTerminate(v Value) (int, Value) {
	// The worker sends the result after its VM invocation has unwound.
	return stDone, v
}
