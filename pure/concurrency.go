package pure

import (
	"math"
	"runtime"
	"sync"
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
		}
	})
}

type pureMutex struct {
	locked bool
}

type pureQueue struct {
	items  []Value
	max    int // > 0 for SizedQueue
	closed bool
}

type pureMonitor struct {
	depth int
}

type pureRWLock struct {
	readers int
	writers int
}

func (mrb *MrbState) initConcurrency() {
	registerConcurrencyGems()
	initMonitorGem(mrb)

	threadErr := mrb.DefineClass("ThreadError", mrb.standardError)

	// Thread (single-worker, lock-free; Thread.new returns an inert handle)
	threadCls := mrb.DefineClass("Thread", mrb.objectClass)
	curThread := mrb.allocObject(threadCls)
	_ = mrb.SetIV(curThread, "@__locals", mrb.HashNew())
	_ = mrb.SetIV(curThread, "@__tvars", mrb.HashNew())
	_ = mrb.SetIV(curThread, "@__alive", TrueValue())

	threadCls.DefineClassMethodV("current", func(mrb *MrbState, _ Value) Value { return curThread }, ArgsNone())
	threadCls.DefineClassMethodV("main", func(mrb *MrbState, _ Value) Value { return curThread }, ArgsNone())
	threadCls.DefineClassMethodV("list", func(mrb *MrbState, _ Value) Value { return mrb.AryNewFromValues(curThread) }, ArgsNone())
	threadCls.DefineClassMethodV("pass", func(mrb *MrbState, _ Value) Value { return nilValue }, ArgsNone())

	newInertThread := func(mrb *MrbState, _ Value) Value {
		t := mrb.allocObject(threadCls)
		_ = mrb.SetIV(t, "@__locals", mrb.HashNew())
		_ = mrb.SetIV(t, "@__tvars", mrb.HashNew())
		_ = mrb.SetIV(t, "@__alive", FalseValue())
		return t
	}
	threadCls.DefineClassMethodV("new", newInertThread, ArgsAny())
	threadCls.DefineClassMethodV("start", newInertThread, ArgsAny())
	threadCls.DefineClassMethodV("fork", newInertThread, ArgsAny())

	ensureLocals := func(mrb *MrbState, self Value, ivar string) Value {
		h := mrb.GetIV(self, ivar)
		if h.Type() != MrbTTHash {
			h = mrb.HashNew()
			_ = mrb.SetIV(self, ivar, h)
		}
		return h
	}

	threadCls.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
		k := mrb.symArg(mrb.GetArgsFirst())
		return mrb.HashGet(ensureLocals(mrb, self, "@__locals"), SymbolValue(k))
	}, ArgsReq(1))
	threadCls.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		sym := mrb.symArg(k)
		mrb.HashSet(ensureLocals(mrb, self, "@__locals"), SymbolValue(sym), v)
		return v
	}, ArgsReq(2))
	threadCls.DefineMethodV("key?", func(mrb *MrbState, self Value) Value {
		k := mrb.symArg(mrb.GetArgsFirst())
		_, ok := ensureLocals(mrb, self, "@__locals").hash().get(mrb, SymbolValue(k))
		return BoolValue(ok)
	}, ArgsReq(1))
	threadCls.DefineMethodV("keys", func(mrb *MrbState, self Value) Value {
		return mrb.HashKeys(ensureLocals(mrb, self, "@__locals"))
	}, ArgsNone())

	threadCls.DefineMethodV("thread_variable_get", func(mrb *MrbState, self Value) Value {
		k := mrb.symArg(mrb.GetArgsFirst())
		return mrb.HashGet(ensureLocals(mrb, self, "@__tvars"), SymbolValue(k))
	}, ArgsReq(1))
	threadCls.DefineMethodV("thread_variable_set", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		sym := mrb.symArg(k)
		mrb.HashSet(ensureLocals(mrb, self, "@__tvars"), SymbolValue(sym), v)
		return v
	}, ArgsReq(2))
	threadCls.DefineMethodV("thread_variable?", func(mrb *MrbState, self Value) Value {
		k := mrb.symArg(mrb.GetArgsFirst())
		_, ok := ensureLocals(mrb, self, "@__tvars").hash().get(mrb, SymbolValue(k))
		return BoolValue(ok)
	}, ArgsReq(1))
	threadCls.DefineMethodV("thread_variables", func(mrb *MrbState, self Value) Value {
		return mrb.HashKeys(ensureLocals(mrb, self, "@__tvars"))
	}, ArgsNone())

	threadCls.DefineMethodV("alive?", func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.GetIV(self, "@__alive").Truthy())
	}, ArgsNone())
	threadCls.DefineMethodV("status", func(mrb *MrbState, self Value) Value {
		if mrb.GetIV(self, "@__alive").Truthy() {
			return mrb.StringValue("run")
		}
		return FalseValue()
	}, ArgsNone())
	threadCls.DefineMethodV("join", func(mrb *MrbState, self Value) Value { return self }, ArgsOpt(1))
	threadCls.DefineMethodV("kill", func(mrb *MrbState, self Value) Value {
		_ = mrb.SetIV(self, "@__alive", FalseValue())
		return self
	}, ArgsNone())
	mrb.AliasMethod(threadCls, mrb.Intern("exit"), mrb.Intern("kill"))
	mrb.AliasMethod(threadCls, mrb.Intern("terminate"), mrb.Intern("kill"))
	threadCls.DefineMethodV("value", func(mrb *MrbState, self Value) Value { return nilValue }, ArgsNone())
	threadCls.DefineMethodV("name", func(mrb *MrbState, self Value) Value { return mrb.GetIV(self, "@__name") }, ArgsNone())
	threadCls.DefineMethodV("name=", func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		_ = mrb.SetIV(self, "@__name", v)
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
	threadCls.DefineMethodV("abort_on_exception", func(mrb *MrbState, self Value) Value {
		return BoolValue(mrb.GetIV(self, "@__abort_exc").Truthy())
	}, ArgsNone())
	threadCls.DefineMethodV("abort_on_exception=", func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		_ = mrb.SetIV(self, "@__abort_exc", v)
		return v
	}, ArgsReq(1))

	// Fiber (single-worker fiber-local storage shim for ActiveSupport/I18n)
	fiberCls := mrb.DefineClass("Fiber", mrb.objectClass)
	curFiber := mrb.allocObject(fiberCls)
	_ = mrb.SetIV(curFiber, "@__storage", mrb.HashNew())
	fiberCls.DefineClassMethodV("current", func(mrb *MrbState, _ Value) Value { return curFiber }, ArgsNone())
	fiberCls.DefineClassMethodV("[]", func(mrb *MrbState, _ Value) Value {
		k := mrb.symArg(mrb.GetArgsFirst())
		return mrb.HashGet(ensureLocals(mrb, curFiber, "@__storage"), SymbolValue(k))
	}, ArgsReq(1))
	fiberCls.DefineClassMethodV("[]=", func(mrb *MrbState, _ Value) Value {
		k, v := mrb.GetArgs2()
		sym := mrb.symArg(k)
		mrb.HashSet(ensureLocals(mrb, curFiber, "@__storage"), SymbolValue(sym), v)
		return v
	}, ArgsReq(2))
	fiberCls.DefineMethodV("storage", func(mrb *MrbState, self Value) Value {
		return ensureLocals(mrb, self, "@__storage")
	}, ArgsNone())
	fiberCls.DefineMethodV("storage=", func(mrb *MrbState, self Value) Value {
		v := mrb.GetArgsFirst()
		if v.IsNil() {
			v = mrb.HashNew()
		}
		_ = mrb.SetIV(self, "@__storage", v)
		return v
	}, ArgsReq(1))
	fiberCls.DefineMethodV("alive?", func(mrb *MrbState, self Value) Value { return TrueValue() }, ArgsNone())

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
	mutexCls.DefineMethodV("lock", func(mrb *MrbState, self Value) Value {
		mx := getMutex(mrb, self)
		if mx.locked {
			return mrb.Raise(threadErr, "deadlock; recursive locking")
		}
		mx.locked = true
		return self
	}, ArgsNone())
	mutexCls.DefineMethodV("try_lock", func(mrb *MrbState, self Value) Value {
		mx := getMutex(mrb, self)
		if mx.locked {
			return FalseValue()
		}
		mx.locked = true
		return TrueValue()
	}, ArgsNone())
	mutexCls.DefineMethodV("unlock", func(mrb *MrbState, self Value) Value {
		mx := getMutex(mrb, self)
		if !mx.locked {
			return mrb.Raise(threadErr, "Attempt to unlock a mutex which is not locked")
		}
		mx.locked = false
		return self
	}, ArgsNone())
	mutexCls.DefineMethodV("locked?", func(mrb *MrbState, self Value) Value {
		return BoolValue(getMutex(mrb, self).locked)
	}, ArgsNone())
	mutexCls.DefineMethodV("owned?", func(mrb *MrbState, self Value) Value {
		return BoolValue(getMutex(mrb, self).locked)
	}, ArgsNone())
	mutexCls.DefineMethodV("synchronize", func(mrb *MrbState, self Value) Value {
		mx := getMutex(mrb, self)
		if mx.locked {
			return mrb.Raise(threadErr, "deadlock; recursive locking")
		}
		mx.locked = true
		defer func() { mx.locked = false }()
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

	qPush := func(mrb *MrbState, self Value) Value {
		q := getQueue(mrb, self)
		if q.closed {
			return mrb.Raise(mrb.runtimeError, "closed queue")
		}
		if q.max > 0 && len(q.items) >= q.max {
			return mrb.Raise(threadErr, "queue full")
		}
		q.items = append(q.items, mrb.GetArgsFirst())
		return self
	}
	queueCls.DefineMethodV("push", qPush, ArgsArg(1, 1))
	mrb.AliasMethod(queueCls, mrb.Intern("<<"), mrb.Intern("push"))
	mrb.AliasMethod(queueCls, mrb.Intern("enq"), mrb.Intern("push"))

	qPop := func(mrb *MrbState, self Value) Value {
		q := getQueue(mrb, self)
		if len(q.items) == 0 {
			if q.closed {
				return nilValue
			}
			a := mrb.GetArgs()
			if len(a) > 0 && a[0].Truthy() {
				return mrb.Raise(threadErr, "queue empty")
			}
			return nilValue
		}
		v := q.items[0]
		q.items = q.items[1:]
		return v
	}
	queueCls.DefineMethodV("pop", qPop, ArgsOpt(1))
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

	// ConditionVariable stub
	cvCls := mrb.DefineClassUnder(threadCls, "ConditionVariable", mrb.objectClass)
	mrb.ConstSet(mrb.objectClass, mrb.Intern("ConditionVariable"), cvCls.Value())
	cvCls.DefineMethodV("wait", func(mrb *MrbState, self Value) Value { return self }, ArgsArg(1, 1))
	cvCls.DefineMethodV("signal", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	cvCls.DefineMethodV("broadcast", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
}

func initMonitorGem(mrb *MrbState) any {
	mixin := mrb.DefineModule("MonitorMixin")
	monCls := mrb.DefineClass("Monitor", mrb.objectClass)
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

	monEnter := func(mrb *MrbState, self Value) Value {
		getMon(mrb, self).depth++
		return nilValue
	}
	monTryEnter := func(mrb *MrbState, self Value) Value {
		getMon(mrb, self).depth++
		return TrueValue()
	}
	monExit := func(mrb *MrbState, self Value) Value {
		pm := getMon(mrb, self)
		if pm.depth <= 0 {
			return mrb.Raise(mrb.constGetOpt(mrb.objectClass, mrb.Intern("ThreadError")).Class(), "current thread not owner")
		}
		pm.depth--
		return nilValue
	}
	monSync := func(mrb *MrbState, self Value) Value {
		pm := getMon(mrb, self)
		pm.depth++
		defer func() { pm.depth-- }()
		res, err := mrb.Yield(mrb.iterBlock())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return res
	}
	monOwned := func(mrb *MrbState, self Value) Value {
		return BoolValue(getMon(mrb, self).depth > 0)
	}
	newCond := func(mrb *MrbState, self Value) Value {
		cvCls := mrb.ClassGet("ConditionVariable")
		return mrb.allocObject(cvCls)
	}

	mixin.DefineMethodV("mon_enter", monEnter, ArgsNone())
	mixin.DefineMethodV("mon_try_enter", monTryEnter, ArgsNone())
	mixin.DefineMethodV("mon_exit", monExit, ArgsNone())
	mixin.DefineMethodV("mon_synchronize", monSync, ArgsNone())
	mrb.AliasMethod(mixin, mrb.Intern("synchronize"), mrb.Intern("mon_synchronize"))
	mixin.DefineMethodV("mon_owned?", monOwned, ArgsNone())
	mixin.DefineMethodV("new_cond", newCond, ArgsNone())
	mixin.DefineMethodV("mon_locked?", monOwned, ArgsNone())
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
		if getMon(mrb, self).depth <= 0 {
			return mrb.Raise(mrb.constGetOpt(mrb.objectClass, mrb.Intern("ThreadError")).Class(), "current thread not owner")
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
		return v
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
		getMapHash(mrb, self).hash().clear()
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
		return old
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
