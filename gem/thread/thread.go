//go:build !oruby_pure

package thread

import (
	"time"

	"github.com/oruby/oruby"
)

// Ruby threads over the state's scheduler (oruby's thread.go): the Go side
// of Thread, Mutex, ConditionVariable, Queue and SizedQueue, and Kernel#sleep.
// The Ruby side (core_ext 03_thread.rb, 24_queue.rb) keeps what is Ruby:
// argument checks, thread-local storage, exception reporting, the
// interrupt queue.
func init() {
	oruby.Gem("thread", func(mrb *oruby.MrbState) interface{} {
		threadClass := mrb.DefineClass("Thread", mrb.ObjectClass())
		// the Ruby side of Thread is core_ext's (03_thread.rb), which
		// replaces these
		for _, m := range []string{"new", "start", "fork"} {
			threadClass.DefineClassMethod(m, func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
				return mrb.Raise(mrb.ENotImplementedError(), "Thread needs the core_ext gem")
			}, mrb.ArgsAny()|mrb.ArgsBlock())
		}
		threadClass.DefineClassMethodV("main", threadMain, mrb.ArgsNone())
		threadClass.DefineClassMethod("list", threadList, mrb.ArgsNone())
		threadClass.DefineClassMethodV("pass", threadPass, mrb.ArgsNone())
		threadClass.DefineClassMethodV("__oruby_started", threadStarted, mrb.ArgsNone())
		threadClass.DefineClassMethodV("__oruby_stop", threadStop, mrb.ArgsNone())
		threadClass.DefineClassMethodV("__oruby_interrupt_taken", threadInterruptTaken, mrb.ArgsReq(1))
		threadClass.DefineClassMethodV("__oruby_ignore_deadlock", threadIgnoreDeadlock, mrb.ArgsReq(1))
		threadClass.DefineClassMethodV("__oruby_release_held", threadReleaseHeld, mrb.ArgsNone())
		threadClass.DefineClassMethodV("__oruby_unblocks", threadUnblocks, mrb.ArgsNone())
		threadClass.DefineMethodV("__oruby_unjoin", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
			if t := mrb.ThreadOf(self); t != nil {
				mrb.ThreadUnjoinFiber(t, mrb.CurrentFiber())
			}
			return oruby.Nil
		}, mrb.ArgsNone())
		threadClass.DefineClassMethod("__oruby_scheduler_flag", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			mrb.SetFiberScheduler(mrb.GetArgsFirst().Bool())
			return oruby.Nil
		}, mrb.ArgsReq(1))
		threadClass.DefineClassMethod("__oruby_deadlock_error", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			v, err := mrb.ObjNew(fatalClass(mrb), mrb.StrNew("No live threads left. Deadlock?"))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}, mrb.ArgsNone())
		threadClass.DefineClassMethod("__oruby_deadlock", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
			return mrb.Raise(fatalClass(mrb), "No live threads left. Deadlock?")
		}, mrb.ArgsNone())
		threadClass.DefineMethodV("__oruby_start", threadStart, mrb.ArgsReq(1))
		threadClass.DefineMethodV("__oruby_state", threadState, mrb.ArgsNone())
		threadClass.DefineMethodV("__oruby_notify", threadNotify, mrb.ArgsNone())
		threadClass.DefineMethodV("__oruby_wakeup", threadWakeup, mrb.ArgsNone())
		threadClass.DefineMethodV("__oruby_join", threadJoin, mrb.ArgsReq(1))
		threadClass.DefineMethodV("__oruby_fiber", threadFiber, mrb.ArgsNone())
		threadClass.DefineMethodV("__oruby_root_fiber", threadRootFiber, mrb.ArgsNone())
		threadClass.DefineMethodV("native_thread_id", threadNativeID, mrb.ArgsNone())
		threadClass.DefineMethodV("__oruby_priority_set", func(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
			p := mrb.GetArgsFirst().Int()
			if t := mrb.ThreadOf(self); t != nil {
				mrb.SetThreadPriority(t, p)
			} else if mrb.CurrentThread() == nil {
				mrb.SetThreadPriority(nil, p) // the main thread, before the first Thread.new
			}
			return oruby.Nil
		}, mrb.ArgsReq(1))

		mutexClass := mrb.DefineGoClass("Mutex", newMutex)
		mrb.ConstSet(threadClass, oruby.Sym_Mutex, mutexClass.Value())
		// go-mutex.c's C methods answer for a free Mutex (lock, unlock,
		// try_lock, locked?, owned?, synchronize) and Thread.current; the
		// Go ones below go on from them
		mutexClass.DefineMethodV("__oruby_mx_slow_lock", mutexLock, mrb.ArgsNone())
		mutexClass.DefineMethodV("__oruby_mx_slow_unlock", mutexUnlock, mrb.ArgsNone())
		mutexClass.DefineMethodV("__oruby_mx_slow_try_lock", mutexTryLock, mrb.ArgsNone())
		mutexClass.DefineMethodV("__oruby_mx_slow_synchronize", mutexSynchronize, mrb.ArgsNone()|mrb.ArgsBlock())
		mutexClass.DefineMethodV("sleep", mutexSleep, mrb.ArgsOpt(1))
		threadClass.DefineClassMethodV("__oruby_slow_current", threadCurrent, mrb.ArgsNone())
		mrb.InstallMutexFast(mutexClass, threadClass)

		initQueues(mrb, threadClass)
		// a thread that finishes releases the Mutexes it holds, as in MRI
		mrb.OnThreadFinish(func(t *oruby.Thread) { releaseHeld(mrb, t) })

		mrb.DefineClass("ThreadError", mrb.EStandardErrorClass())
		mrb.DefineClass("ClosedQueueError", mrb.ClassGet("StopIteration"))

		mrb.DefineGlobalFunction("sleep", oruby.KernelSleep, mrb.ArgsAny())
		mrb.DefineModuleFunction(mrb.KernelModule(), "sleep", oruby.KernelSleep, mrb.ArgsAny())

		return nil
	})
}

// mainObject is Thread.main's object, made at the first ask
func mainObject(mrb *oruby.MrbState) oruby.Value {
	if t := mrb.MainThread(); t != nil {
		return t.Object()
	}
	klass := mrb.ClassGet("Thread")
	key := oruby.IvSym___main_thread
	current := mrb.IVGet(klass, key)
	if current.IsNil() {
		current = mrb.ObjAlloc(oruby.MrbTTObject, klass).Value()
		mrb.IVSet(klass, key, current)
	}
	return current
}

func threadMain(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	return mainObject(mrb)
}

func threadCurrent(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if t := mrb.CurrentThread(); t != nil {
		return t.Object()
	}
	m := mainObject(mrb)
	mrb.SetCurrentThreadObject(m) // the C Thread.current answers it from now on
	return m
}

func threadList(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	ts := mrb.Threads()
	if ts == nil {
		return mrb.AryNewFromValues(mainObject(mrb))
	}
	ary := mrb.AryNew()
	for _, t := range ts {
		mrb.AryPush(ary, t.Object())
	}
	return ary
}

func threadPass(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	mrb.ThreadPass()
	return oruby.Nil
}

// Thread#__oruby_start(body): run body (the wrapper Thread#initialize made)
func threadStart(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	body := mrb.GetArgsFirst()
	mrb.ThreadStart(mainObject(mrb), self, body)
	return self
}

// Thread.__oruby_started: the body runs; interrupts may be delivered
func threadStarted(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if t := mrb.CurrentThread(); t != nil {
		t.Started()
	}
	return oruby.Nil
}

// Thread#__oruby_state: 0 running, 1 sleeping, 2 dead, nil not started
func threadState(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if t := mrb.ThreadOf(self); t != nil {
		return mrb.FixnumValue(t.Status())
	}
	if self.Pointer() == mainObject(mrb).Pointer() {
		return mrb.FixnumValue(oruby.ThreadRun)
	}
	if mrb.IVGet(self, mrb.Intern("__oruby_dead")).Bool() {
		return mrb.FixnumValue(oruby.ThreadDead)
	}
	return oruby.Nil
}

// Thread#__oruby_notify: an interrupt was queued for self
func threadNotify(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if t := mrb.ThreadOf(self); t != nil {
		mrb.ThreadInterrupt(t)
	}
	return oruby.Nil
}

// Thread.__oruby_interrupt_taken(more)
func threadInterruptTaken(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if t := mrb.CurrentThread(); t != nil {
		t.InterruptTaken(mrb.GetArgsFirst().Bool())
	}
	return oruby.Nil
}

func threadIgnoreDeadlock(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	v := mrb.GetArgsFirst()
	mrb.ThreadIgnoreDeadlock(v.Bool())
	return v
}

func threadWakeup(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if t := mrb.ThreadOf(self); t != nil {
		mrb.ThreadWakeup(t)
	}
	return self
}

// Thread.__oruby_stop: Thread.stop, until Thread#wakeup or #run
func threadStop(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	for {
		r, err := mrb.ThreadWait(nil, -1, true)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if mrb.TakeWakeup() || r != oruby.WaitWoken {
			return oruby.Nil
		}
	}
}

// Thread#__oruby_join(limit): true once self finished, false when limit
// (seconds, nil for none) ran out
func threadJoin(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	t := mrb.ThreadOf(self)
	if t == nil {
		return oruby.True
	}
	// a non-blocking fiber joins through its scheduler: block(thread,
	// limit), unblock(thread, fiber) when the thread ends
	// (the Ruby side calls block(thread, limit) on :__oruby_block)
	if sched := mrb.FiberScheduler(); !sched.IsNil() && t.Status() != oruby.ThreadDead {
		mrb.ThreadUnjoinFiber(t, mrb.CurrentFiber())
		mrb.ThreadJoinFiber(t, sched)
		return mrb.Intern("__oruby_block").Value()
	}
	d := time.Duration(-1)
	if lim := mrb.GetArgsFirst(); !lim.IsNil() {
		secs := lim.Float64()
		if lim.IsInteger() {
			secs = float64(lim.Int())
		}
		if secs <= 0 {
			if t.Status() == oruby.ThreadDead {
				return oruby.True
			}
			return oruby.False
		}
		d = time.Duration(secs * float64(time.Second))
	}
	deadline := time.Now().Add(d)
	for t.Status() != oruby.ThreadDead {
		left := time.Duration(-1)
		if d >= 0 {
			left = time.Until(deadline)
			if left <= 0 {
				return oruby.False
			}
		}
		r, err := mrb.ThreadWait(t.Done(), left, d < 0)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if r == oruby.WaitTimeout && d >= 0 {
			return oruby.Bool(t.Status() == oruby.ThreadDead)
		}
	}
	return oruby.True
}

// Thread#__oruby_fiber: the Fiber self runs now (nil: the current thread),
// its root Fiber once it finished
func threadFiber(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if t := mrb.ThreadOf(self); t != nil {
		return t.Fiber()
	}
	return mrb.ThreadRootFiber(self)
}

// Thread#__oruby_root_fiber
func threadRootFiber(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	return mrb.ThreadRootFiber(self)
}

// Thread#native_thread_id: an id while the thread lives
func threadNativeID(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if self.Pointer() == mainObject(mrb).Pointer() {
		return mrb.FixnumValue(1)
	}
	if t := mrb.ThreadOf(self); t != nil {
		return mrb.FixnumValue(int(self.Pointer() >> 3 & 0x7fffffff))
	}
	return oruby.Nil
}

// seconds converts a time interval argument as MRI does
func seconds(mrb *oruby.MrbState, t oruby.Value) (time.Duration, error) {
	return mrb.SleepDuration(t)
}

// fatalClass is MRI's fatal: an Exception subclass with no constant, which
// a deadlock raises
func fatalClass(mrb *oruby.MrbState) oruby.RClass {
	key := mrb.Intern("__oruby_fatal__")
	if v := mrb.IVGet(mrb.KernelModule(), key); v.Type() == oruby.MrbTTClass {
		return mrb.ClassPtr(v)
	}
	c, err := mrb.ClassNew(mrb.EExceptionClass())
	if err != nil {
		return mrb.EExceptionClass()
	}
	name := func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue { return mrb.StrNew("fatal") }
	for _, m := range []string{"name", "to_s", "inspect"} {
		c.DefineClassMethod(m, name, mrb.ArgsNone())
	}
	mrb.IVSet(mrb.KernelModule(), key, c.Value())
	return c
}
