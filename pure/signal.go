// OS signals: how one that arrives reaches the running Ruby code. A
// goroutine receives them (signal.Notify) and marks them pending in every
// state that catches them; the main Ruby thread runs the handler at its next
// safepoint (intrSignal, thread.go), when it wakes from a sleep or another
// wait of the scheduler, or when Go code that waits on SignalWake calls
// CheckSignals. The handlers themselves (Signal.trap) are gem/signal's; the
// default one here raises SignalException.

package pure

import (
	"math/bits"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// signalProc is the process's side: signals are process-wide, so with
// several states (ORUBY_WORKERS) each that catches one gets it, as each
// process of a group does.
var signalProc struct {
	sync.Mutex
	ch chan os.Signal
	// states are those that catch a signal; true when the handler is the
	// default one, which raises
	states map[syscall.Signal]map[*MrbState]bool
	// exit is the signal whose uncaught SignalException ended a program
	exit syscall.Signal
}

// signalState is a state's side.
type signalState struct {
	// pending has a bit for each signal waiting for the main thread; set by
	// the receiving goroutine
	pending atomic.Uint64
	// wake is signalled with it, for a main thread that waits
	wake chan struct{}
	// held > 0: a handler runs, or HoldSignals; signals stay pending
	held int
	// trap runs signo's Signal.trap handler; false when it has none
	trap func(signo int) (bool, error)
	// exitTrap is trap("EXIT")'s handler
	exitTrap func() error
	// defaults: SignalDefaults was called
	defaults bool
}

// ready: a signal waits and the main thread may take it
func (s *signalState) ready() bool { return s.pending.Load() != 0 && s.held == 0 }

// SignalDefaults gives the process MRI's default handlers: SIGINT raises
// Interrupt; SIGHUP, SIGTERM, SIGQUIT, SIGALRM, SIGUSR1 and SIGUSR2 raise
// SignalException. A compiled program calls it; a Go host that embeds a state
// and handles signals itself does not. A signal the parent process had
// ignored (nohup) stays so.
func (mrb *MrbState) SignalDefaults() {
	mrb.threads.sig.defaults = true
	for _, sig := range rubySignals {
		if !signal.Ignored(sig) {
			mrb.SignalCatch(sig, true)
		}
	}
}

// SignalDefaultsOn reports whether SignalDefaults was called.
func (mrb *MrbState) SignalDefaultsOn() bool { return mrb.threads.sig.defaults }

// RubySignal reports whether sig's default handler raises SignalException.
func RubySignal(sig syscall.Signal) bool {
	for _, s := range rubySignals {
		if s == sig {
			return true
		}
	}
	return false
}

// SignalTraps sets what runs a signal's trap handler: false when it has none
// and the default one is to raise.
func (mrb *MrbState) SignalTraps(run func(signo int) (bool, error)) { mrb.threads.sig.trap = run }

// SetExitTrap sets trap("EXIT")'s handler, run before the at_exit ones.
func (mrb *MrbState) SetExitTrap(run func() error) { mrb.threads.sig.exitTrap = run }

// SignalCatch passes sig to this state. raising tells that its handler is
// the default one: a second such signal before Ruby took the first (it is
// stuck in a call that does not return) ends the process as the OS would.
func (mrb *MrbState) SignalCatch(sig syscall.Signal, raising bool) {
	p := &signalProc
	p.Lock()
	defer p.Unlock()
	signalStart()
	if p.states[sig] == nil {
		p.states[sig] = map[*MrbState]bool{}
	}
	p.states[sig][mrb] = raising
	signal.Notify(p.ch, sig)
}

// SignalIgnore makes the process ignore sig, unless another state catches it.
func (mrb *MrbState) SignalIgnore(sig syscall.Signal) {
	signalProc.Lock()
	defer signalProc.Unlock()
	if mrb.signalDrop(sig) {
		signal.Ignore(sig)
	}
}

// SignalSystemDefault gives sig back its default action, Go's.
func (mrb *MrbState) SignalSystemDefault(sig syscall.Signal) {
	signalProc.Lock()
	defer signalProc.Unlock()
	if mrb.signalDrop(sig) {
		signalStart()
		// Reset alone leaves an ignored signal ignored
		signal.Notify(signalProc.ch, sig)
		signal.Reset(sig)
	}
}

// signalDrop stops passing sig to mrb; true when no state catches it then.
func (mrb *MrbState) signalDrop(sig syscall.Signal) bool {
	delete(signalProc.states[sig], mrb)
	mrb.threads.sig.pending.And(^(uint64(1) << sig))
	return len(signalProc.states[sig]) == 0
}

// signalRelease drops all of a closing state's signals.
func (mrb *MrbState) signalRelease() {
	signalProc.Lock()
	defer signalProc.Unlock()
	for sig, states := range signalProc.states {
		if _, ok := states[mrb]; ok && mrb.signalDrop(sig) {
			signal.Reset(sig)
		}
	}
}

// signalStart starts receiving signals; signalProc is locked.
func signalStart() {
	if signalProc.ch == nil {
		signalProc.ch = make(chan os.Signal, 16)
		signalProc.states = map[syscall.Signal]map[*MrbState]bool{}
		go signalLoop(signalProc.ch)
	}
}

func signalLoop(ch chan os.Signal) {
	for s := range ch {
		sig, ok := s.(syscall.Signal)
		if !ok || sig <= 0 || sig >= 64 {
			continue
		}
		signalArrived(sig)
	}
}

// SignalSelf is a signal the process sends itself where the OS has none to
// send (Process.kill on Windows). One no state catches ends the process.
func (mrb *MrbState) SignalSelf(sig syscall.Signal) {
	signalProc.Lock()
	caught := len(signalProc.states[sig]) > 0
	signalProc.Unlock()
	if !caught && !signal.Ignored(sig) {
		SignalKillSelf(sig)
	}
	signalArrived(sig)
}

// signalArrived marks sig pending in the states that catch it.
func signalArrived(sig syscall.Signal) {
	stuck := false
	signalProc.Lock()
	for mrb, raising := range signalProc.states[sig] {
		st := &mrb.threads.sig
		if st.pending.Or(1<<sig)&(1<<sig) != 0 && raising {
			stuck = true
		}
		mrb.intr.Or(intrSignal)
		select {
		case st.wake <- struct{}{}:
		default:
		}
	}
	signalProc.Unlock()
	if stuck {
		SignalKillSelf(sig)
	}
}

// SignalWait waits until sig, which this process sent itself, has arrived:
// Process.kill delivers it before it returns, as in MRI.
func (mrb *MrbState) SignalWait(sig syscall.Signal) {
	signalProc.Lock()
	_, caught := signalProc.states[sig][mrb]
	signalProc.Unlock()
	if !caught {
		return
	}
	for deadline := time.Now().Add(time.Second); mrb.threads.sig.pending.Load()&(1<<sig) == 0 && time.Now().Before(deadline); {
		time.Sleep(20 * time.Microsecond)
	}
}

// SignalWake is signalled when a signal arrives for the running thread, if it
// is the main one, and when another thread kills it or raises in it: Go code
// that waits in Blocking selects on it, then calls CheckSignals and waits on
// (Blocking itself raises for Thread#kill and #raise). It may be signalled
// for one that is served already. nil, which never is, in the main thread
// while signals are held.
func (mrb *MrbState) SignalWake() <-chan struct{} {
	if t := mrb.c.thread; t != nil && t != mrb.threads.main {
		return t.wake
	}
	if mrb.threads.sig.held > 0 {
		return nil
	}
	return mrb.threads.sig.wake
}

// HoldSignals leaves signals pending until ReleaseSignals: a server's loop
// takes them between requests (it has SignalWake's channel from before), not
// in one, whose error handling would answer 500 and go on.
func (mrb *MrbState) HoldSignals() { mrb.threads.sig.held++ }

// ReleaseSignals ends HoldSignals; what arrived runs at the next safepoint.
func (mrb *MrbState) ReleaseSignals() {
	mrb.threads.sig.held--
	mrb.rearmSignals()
}

func (mrb *MrbState) rearmSignals() {
	if mrb.threads.sig.ready() {
		mrb.intr.Or(intrSignal)
	}
}

// runSignals runs the handlers of the pending signals, in the main thread;
// what one raises is returned, to raise where the thread was.
func (mrb *MrbState) runSignals() error {
	s := &mrb.threads.sig
	if !s.ready() || mrb.c.thread != mrb.threads.main {
		return nil
	}
	select {
	case <-s.wake:
	default:
	}
	exc, ai := mrb.exc, mrb.GCArenaSave()
	mrb.exc = nil
	if exc != nil {
		mrb.GCProtect(objValue(exc))
	}
	defer mrb.rearmSignals()
	for s.pending.Load() != 0 {
		signo := bits.TrailingZeros64(s.pending.Load())
		s.pending.And(^(uint64(1) << signo))
		if err := mrb.runSignal(signo); err != nil {
			mrb.exc = nil
			raised := mrb.errExc(err)
			mrb.GCArenaRestore(ai)
			mrb.GCProtect(objValue(raised))
			return mrb.rubyError(raised)
		}
	}
	mrb.exc = exc
	mrb.GCArenaRestore(ai)
	return nil
}

func (mrb *MrbState) runSignal(signo int) error {
	s := &mrb.threads.sig
	s.held++
	defer func() { s.held-- }()
	if s.trap != nil {
		if done, err := s.trap(signo); done || err != nil {
			return err
		}
	}
	signalProc.Lock()
	raising := signalProc.states[syscall.Signal(signo)][mrb]
	signalProc.Unlock()
	if !raising {
		return nil
	}
	cls, msg := "SignalException", "SIG"+rubySignalNames[syscall.Signal(signo)]
	if syscall.Signal(signo) == syscall.SIGINT {
		cls, msg = "Interrupt", ""
	}
	exc := mrb.newExc(mrb.ClassGet(cls), msg)
	_ = mrb.SetIV(exc, "@signo", IntValue(int64(signo)))
	return mrb.rubyError(exc.basic())
}

// signalExit notes that an uncaught SignalException ends the program, and
// returns the exit status a shell gives it.
func (mrb *MrbState) signalExit(exc Value) (int, bool) {
	if !mrb.IsKindOf(exc, mrb.ClassGet("SignalException")) {
		return 0, false
	}
	v := mrb.GetIV(exc, "@signo")
	if !v.IsInt() || v.Int() <= 0 || v.Int() >= 64 {
		return 0, false
	}
	if !endsProcess(syscall.Signal(v.Int())) {
		return 1, true
	}
	signalProc.Lock()
	signalProc.exit = syscall.Signal(v.Int())
	signalProc.Unlock()
	return 128 + int(v.Int()), true
}

// ExitProcess ends a compiled program with status code, or by the signal
// whose SignalException it did not rescue, as MRI does: the parent process
// sees which.
func ExitProcess(code int) {
	signalProc.Lock()
	sig := signalProc.exit
	signalProc.Unlock()
	if sig != 0 {
		SignalKillSelf(sig)
	}
	os.Exit(code)
}

// SignalKillSelf ends the process with sig. Go passes only some signals on to
// the OS default action; for the others the status is the one a shell reports.
func SignalKillSelf(sig syscall.Signal) {
	if sig == syscall.SIGINT || sig == syscall.SIGTERM || sig == syscall.SIGHUP {
		signal.Reset(sig)
		if p, err := os.FindProcess(os.Getpid()); err == nil && p.Signal(sig) == nil {
			time.Sleep(200 * time.Millisecond)
		}
	}
	os.Exit(128 + int(sig))
}
