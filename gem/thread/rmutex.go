//go:build !oruby_pure

package thread

import (
	"math"
	"time"

	"github.com/oruby/oruby"
)

// rmutex is Thread::Mutex as MRI 4.1 has it: the lock belongs to the Fiber
// that took it. A thread locking a mutex another thread holds waits (without
// the GVL) until it is unlocked; one held by another fiber of the same
// thread, or by itself, is MRI's ThreadError. Its state changes only under
// the GVL, so it needs no lock of its own.
//
// Who holds it is in hidden instance variables of the Mutex, shared with
// the C front ends of go-mutex.c, which take and give back a free Mutex
// nobody waits for without coming here: rmutex keeps the waiters, and their
// count for the C side (__oruby_mx_wait).
type rmutex struct {
	waiters []*waiter
}

// releaseHeld unlocks what the finishing thread t, the current one, holds
func releaseHeld(mrb *oruby.MrbState, t *oruby.Thread) {
	tok := mrb.ThreadToken()
	for _, m := range mrb.MutexesHeld() {
		if thr := mrb.IVGet(m, oruby.Sym___oruby_mx_thr); !thr.IsNil() && thr.Int64() == tok {
			mutexData(mrb, m).release(mrb, m)
		}
	}
}

func newMutex() *rmutex { return &rmutex{} }

func currentFiber(mrb *oruby.MrbState) oruby.Value {
	if !mrb.ClassDefined("Fiber") {
		return mrb.NilValue()
	}
	f, err := mrb.Funcall(mrb.ClassGetID(oruby.Sym_Fiber).Value(), oruby.Sym_current)
	if err != nil {
		mrb.ExcClear()
		return mrb.NilValue()
	}
	return f
}

func mutexData(mrb *oruby.MrbState, self oruby.Value) *rmutex {
	rm, _ := mrb.Data(self).(*rmutex)
	if rm == nil {
		rm = newMutex()
		mrb.DataSetInterface(self, rm)
	}
	return rm
}

// owner is the Fiber holding self, nil while it is free
func owner(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	return mrb.IVGet(self, oruby.Sym___oruby_mx_owner)
}

// heldHere: self is held by a fiber of the current thread
func heldHere(mrb *oruby.MrbState, self oruby.Value) bool {
	thr := mrb.IVGet(self, oruby.Sym___oruby_mx_thr)
	return !thr.IsNil() && thr.Int64() == mrb.ThreadToken()
}

// syncWait tells the C side whether anyone waits
func (rm *rmutex) syncWait(mrb *oruby.MrbState, self oruby.Value) {
	var n oruby.Value = oruby.Nil
	if len(rm.waiters) > 0 {
		n = mrb.FixnumValue(len(rm.waiters))
	}
	mrb.IVSet(self, oruby.Sym___oruby_mx_wait, n)
}

// tryLock takes the lock when it is free; err for MRI's deadlocks. sched:
// the current fiber waits through its scheduler, which a fiber of the
// thread holding it can then unblock (no deadlock)
func (rm *rmutex) tryLock(mrb *oruby.MrbState, self, cur, sched oruby.Value) (bool, error) {
	o := owner(mrb, self)
	if o.IsNil() {
		mrb.MutexTake(self, cur)
		return true, nil
	}
	if o.Pointer() == cur.Pointer() {
		return false, oruby.EThreadError("deadlock; recursive locking")
	}
	if sched.IsNil() && heldHere(mrb, self) {
		return false, oruby.EThreadError("deadlock; lock already owned by another fiber belonging to the same thread")
	}
	return false, nil
}

// lockWait waits until the lock is free and takes it. uninterruptible: an
// interrupt (kill, raise) that comes meanwhile is returned once the lock is
// taken, so ensure clauses see it held (Mutex#sleep's relock)
func (rm *rmutex) lockWait(mrb *oruby.MrbState, self, cur oruby.Value, uninterruptible bool) error {
	var pending error
	var pendingExc *oruby.RException
	dropFiber(&rm.waiters, cur) // its waiter from the last attempt
	rm.syncWait(mrb, self)
	for {
		sched := mrb.FiberScheduler()
		ok, err := rm.tryLock(mrb, self, cur, sched)
		if ok || err != nil {
			if err != nil {
				return err
			}
			if pendingExc != nil {
				mrb.RaiseObj(pendingExc.Value())
			}
			return pending
		}
		e := newWaiter(mrb, sched)
		rm.waiters = append(rm.waiters, e)
		rm.syncWait(mrb, self)
		keepFibers(mrb, self, rm.waiters)
		if e.w == nil {
			return errBlock // waits in the scheduler; registered until it asks again
		}
		err = e.wait(mrb, self, oruby.Nil, -1, true)
		dropWaiter(&rm.waiters, e)
		rm.syncWait(mrb, self)
		keepFibers(mrb, self, rm.waiters)
		if err != nil {
			if !uninterruptible {
				return err
			}
			if pending == nil {
				pending = err
				pendingExc = mrb.Exc()
			}
			mrb.ExcClear()
		}
	}
}

func (rm *rmutex) lock(mrb *oruby.MrbState, self oruby.Value) error {
	return rm.lockWait(mrb, self, currentFiber(mrb), false)
}

// release frees the lock and wakes the first waiter
func (rm *rmutex) release(mrb *oruby.MrbState, self oruby.Value) {
	mrb.MutexRelease(self)
	wakeFirstOf(mrb, &rm.waiters, self)
	rm.syncWait(mrb, self)
}

// relock reacquires the mutex at the end of Mutex#sleep before any pending
// interrupt (kill/raise) unwinds the thread, so ensure clauses see the
// mutex locked by cur, as in MRI
func (rm *rmutex) relock(mrb *oruby.MrbState, self, cur oruby.Value) error {
	return rm.lockWait(mrb, self, cur, true)
}

func (rm *rmutex) unlock(mrb *oruby.MrbState, self oruby.Value) error {
	return rm.unlockBy(mrb, self, currentFiber(mrb))
}

func (rm *rmutex) unlockBy(mrb *oruby.MrbState, self, cur oruby.Value) error {
	o := owner(mrb, self)
	if o.IsNil() {
		return oruby.EThreadError("Attempt to unlock a mutex which is not locked")
	}
	if o.Pointer() != cur.Pointer() {
		return oruby.EThreadError("Attempt to unlock a mutex which is locked by another thread/fiber")
	}
	rm.release(mrb, self)
	return nil
}

// Mutex#lock -> self
func mutexLock(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if err := mutexData(mrb, self).lock(mrb, self); err != nil {
		if err == errBlock {
			return mrb.Intern("__oruby_block").Value()
		}
		return mrb.RaiseError(err)
	}
	return self
}

// Thread.__oruby_release_held: the Mutexes the current thread holds are
// released as it ends (from its Ruby side, so their unblocks run there)
func threadReleaseHeld(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if t := mrb.CurrentThread(); t != nil {
		releaseHeld(mrb, t)
	}
	return oruby.Nil
}

// Thread.__oruby_unblocks: the scheduler unblocks queued meanwhile
func threadUnblocks(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	return mrb.TakeUnblocks()
}

// Mutex#unlock -> self
func mutexUnlock(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	if err := mutexData(mrb, self).unlock(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	return self
}

// Mutex#try_lock -> true or false
func mutexTryLock(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	rm := mutexData(mrb, self)
	ok, _ := rm.tryLock(mrb, self, currentFiber(mrb), oruby.Nil)
	return oruby.Bool(ok)
}

// Mutex#synchronize { } -> the block's value; the lock is released however
// the block ends, and a failing unlock (the block unlocked it) raises, as
// MRI's ensure does
func mutexSynchronize(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	rm := mutexData(mrb, self)
	proc := mrb.GetArgsBlock()
	if proc.IsNil() {
		return mrb.Raise(mrb.ClassGet("ThreadError"), "must be called with a block")
	}
	cur := currentFiber(mrb)
	if err := rm.lockWait(mrb, self, cur, false); err != nil {
		return mrb.RaiseError(err)
	}
	ret, blockErr := mrb.YieldArgvE(proc)
	if err := rm.unlockBy(mrb, self, cur); err != nil {
		if blockErr == nil {
			return mrb.RaiseError(err)
		}
	}
	if blockErr != nil {
		return mrb.RaiseError(blockErr)
	}
	return ret
}

// Mutex#sleep(timeout = nil) -> Integer or nil: releases the lock, sleeps
// until woken (Thread#wakeup, ConditionVariable#signal) or the timeout, and
// takes the lock back. Returns the seconds slept, rounded, when woken, nil
// when the timeout ran out.
func mutexSleep(mrb *oruby.MrbState, self oruby.Value) oruby.Value {
	rm := mutexData(mrb, self)
	d := time.Duration(-1)
	if t := mrb.GetArgsFirst(); !t.IsNil() {
		var err error
		if d, err = seconds(mrb, t); err != nil {
			return mrb.RaiseError(err)
		}
	}
	cur := currentFiber(mrb)
	if err := rm.unlock(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	start := time.Now()
	r, werr := mrb.ThreadWait(nil, d, d < 0)
	var savedExc *oruby.RException
	if werr != nil {
		savedExc = mrb.Exc()
		mrb.ExcClear()
	} else if r == oruby.WaitWoken {
		mrb.TakeWakeup()
	}
	// take the lock back however the sleep ended
	if err := rm.relock(mrb, self, cur); err != nil && werr == nil {
		werr = err
	}
	if werr != nil {
		if savedExc != nil {
			mrb.RaiseObj(savedExc.Value())
		}
		return mrb.RaiseError(werr)
	}
	if r == oruby.WaitTimeout {
		return mrb.NilValue()
	}
	return mrb.FixnumValue(int(math.Round(time.Since(start).Seconds())))
}
