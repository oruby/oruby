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
	// system are the signals left to the OS default action (SYSTEM_DEFAULT)
	// that Go's runtime would drop or answer with a goroutine dump: received
	// here, they end the process
	system map[syscall.Signal]bool
	// ignored are those ignored at some time: signal.Reset takes SIG_IGN for
	// the handler to put back (SIGHUP, SIGINT)
	ignored map[syscall.Signal]bool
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
	// deferred are those Thread.handle_interrupt holds back
	deferred uint64
	// held > 0: a handler runs, or HoldSignals; signals stay pending
	held int
	// trapping: the main thread runs a trap handler
	trapping bool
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
	for _, sig := range systemSignals {
		mrb.SignalSystemDefault(sig)
	}
	for _, sig := range ignoredSignals {
		mrb.SignalIgnore(sig)
	}
}

// inTrap: the running thread runs a trap handler, where taking a Mutex or a
// Monitor raises (MRI: the code it interrupted may hold it).
func (mrb *MrbState) inTrap() bool {
	return mrb.threads.sig.trapping && mrb.c.thread == mrb.threads.main
}

func (mrb *MrbState) checkTrap() error {
	if mrb.inTrap() {
		return mrb.errorf(mrb.ClassGet("ThreadError"), "can't be called from trap context")
	}
	return nil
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
	delete(p.system, sig)
	signalNotify(p.ch, sig)
}

// SignalIgnore makes the process ignore sig, unless another state catches it.
func (mrb *MrbState) SignalIgnore(sig syscall.Signal) {
	signalProc.Lock()
	defer signalProc.Unlock()
	if mrb.signalDrop(sig) {
		signalStart()
		delete(signalProc.system, sig)
		signalProc.ignored[sig] = true
		signal.Ignore(sig)
	}
}

// SignalNothing receives sig and does nothing: programs the process starts
// have its default action, while one it ignores they ignore too.
func (mrb *MrbState) SignalNothing(sig syscall.Signal) {
	signalProc.Lock()
	defer signalProc.Unlock()
	if mrb.signalDrop(sig) {
		signalStart()
		delete(signalProc.system, sig)
		signalNotify(signalProc.ch, sig)
	}
}

// signalNotify is signal.Notify, for a signal ignored before as well.
func signalNotify(ch chan<- os.Signal, sig syscall.Signal) {
	if signal.Ignored(sig) {
		signalUnignore(sig)
	}
	signal.Notify(ch, sig)
}

// SignalSystemDefault gives sig back the OS default action.
func (mrb *MrbState) SignalSystemDefault(sig syscall.Signal) {
	signalProc.Lock()
	defer signalProc.Unlock()
	if mrb.signalDrop(sig) {
		signalStart()
		signalSystem(sig)
	}
}

// signalSystem gives sig the OS default action; signalProc is locked.
func signalSystem(sig syscall.Signal) {
	// Reset alone leaves an ignored signal ignored
	signalNotify(signalProc.ch, sig)
	if goDefault(sig) && !(signalProc.ignored[sig] && endsProcess(sig)) {
		signal.Reset(sig)
	} else {
		signalProc.system[sig] = true
	}
}

// SignalAtSystemDefault reports whether sig was given to the OS default
// action (trap's SYSTEM_DEFAULT) and that is to end the process.
func SignalAtSystemDefault(sig syscall.Signal) bool {
	signalProc.Lock()
	defer signalProc.Unlock()
	return signalProc.system[sig]
}

// signalDrop stops passing sig to mrb; true when no state catches it then.
func (mrb *MrbState) signalDrop(sig syscall.Signal) bool {
	delete(signalProc.states[sig], mrb)
	mrb.threads.sig.pending.And(^(uint64(1) << sig))
	mrb.threads.sig.deferred &^= uint64(1) << sig
	return len(signalProc.states[sig]) == 0
}

// signalRelease drops all of a closing state's signals.
func (mrb *MrbState) signalRelease() {
	signalProc.Lock()
	defer signalProc.Unlock()
	for sig, states := range signalProc.states {
		if _, ok := states[mrb]; ok && mrb.signalDrop(sig) {
			if signalProc.ignored[sig] {
				signalSystem(sig)
			} else {
				signal.Reset(sig)
			}
		}
	}
}

// signalStart starts receiving signals; signalProc is locked.
func signalStart() {
	if signalProc.ch == nil {
		signalProc.ch = make(chan os.Signal, 16)
		signalProc.states = map[syscall.Signal]map[*MrbState]bool{}
		signalProc.system = map[syscall.Signal]bool{}
		signalProc.ignored = map[syscall.Signal]bool{}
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

// SignalDirect is for a signal the process sends itself that Go's runtime
// does not pass on (signalLost): it arrives here. False for another one.
func (mrb *MrbState) SignalDirect(sig syscall.Signal) bool {
	if !signalLost(sig) {
		return false
	}
	signalArrived(sig)
	return true
}

// signalArrived marks sig pending in the states that catch it.
func signalArrived(sig syscall.Signal) {
	signalProc.Lock()
	stuck := signalProc.system[sig] && len(signalProc.states[sig]) == 0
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
// blocking: at a wait, where handle_interrupt's :on_blocking ones are taken.
func (mrb *MrbState) runSignals(blocking bool) error {
	s := &mrb.threads.sig
	var deferred uint64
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
	defer func() { s.deferred |= deferred }()
	for s.pending.Load() != 0 {
		signo := bits.TrailingZeros64(s.pending.Load())
		s.pending.And(^(uint64(1) << signo))
		if mrb.signalMasked(signo, blocking) {
			deferred |= uint64(1) << signo
			continue
		}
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

// signalMasked: Thread.handle_interrupt holds back the exception signo's
// default handler raises. A trap handler runs all the same, as in MRI.
func (mrb *MrbState) signalMasked(signo int, blocking bool) bool {
	masks := mrb.threads.main.masks
	if len(masks) == 0 {
		return false
	}
	signalProc.Lock()
	raising := signalProc.states[syscall.Signal(signo)][mrb]
	signalProc.Unlock()
	if !raising {
		return false
	}
	name := "SignalException"
	if syscall.Signal(signo) == syscall.SIGINT {
		name = "Interrupt"
	}
	cls := mrb.ClassGet(name)
	for i := len(masks) - 1; i >= 0; i-- {
		timing := ""
		masks[i].hash().each(func(k, v Value) bool {
			if le, err := mrb.Funcall(cls.Value(), "<=", k); err == nil && le.Truthy() {
				timing = mrb.Name(v.Sym())
			}
			return timing == ""
		})
		if timing != "" {
			return timing == "never" || timing == "on_blocking" && !blocking
		}
	}
	return false
}

// retryDeferred makes what handle_interrupt held back pending again: its
// masks changed, or a wait begins.
func (mrb *MrbState) retryDeferred() {
	s := &mrb.threads.sig
	if s.deferred != 0 {
		s.pending.Or(s.deferred)
		s.deferred = 0
		mrb.rearmSignals()
	}
}

func (mrb *MrbState) runSignal(signo int) error {
	s := &mrb.threads.sig
	s.held++
	defer func() { s.held-- }()
	if s.trap != nil {
		was := s.trapping
		s.trapping = true
		done, err := s.trap(signo)
		s.trapping = was
		if done || err != nil {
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
	if !v.IsInt() || v.Int() < 0 || v.Int() >= 64 {
		return 0, false
	}
	if v.Int() == 0 {
		return 1, true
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

// SignalKillSelf ends the process with sig, so that its parent sees which.
func SignalKillSelf(sig syscall.Signal) {
	signalProc.Lock()
	reset := goDefault(sig) && !signalProc.ignored[sig]
	signalProc.Unlock()
	if reset {
		signal.Reset(sig)
		if p, err := os.FindProcess(os.Getpid()); err == nil && p.Signal(sig) == nil {
			time.Sleep(200 * time.Millisecond)
		}
	} else {
		signalExec(sig)
	}
	os.Exit(128 + int(sig))
}
