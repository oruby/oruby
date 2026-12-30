//go:build oruby_pure

package signal

import (
	"fmt"
	ossignal "os/signal"
	"strings"
	"syscall"

	"github.com/oruby/oruby/pure"
)

// Signal.trap, SignalException and Interrupt as MRI's signal.c and signal.rb
// (the cgo build's) have them; pure/signal.go brings the signals to the
// running VM.
func init() {
	pure.Gem("signal", func(mrb *pure.MrbState) any {
		sig := mrb.DefineModule("Signal")
		sig.DefineModuleFunction("list", sigListPure, mrb.ArgsNone())
		sig.DefineModuleFunction("signame", sigNamePure, mrb.ArgsReq(1))
		t := &traps{cmd: map[int]pure.Value{}, how: map[int]trapHow{}}
		sig.DefineModuleFunction("trap", t.trap, mrb.ArgsAny())
		mrb.KernelModule().DefineModuleFunction("trap", t.trap, mrb.ArgsAny())
		mrb.SignalTraps(func(signo int) (bool, error) { return t.run(mrb, signo) })

		exc := mrb.ClassGet("SignalException")
		exc.DefineMethod("initialize", sigExcInit, mrb.ArgsAny())
		exc.DefineMethod("signo", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@signo")
		}, mrb.ArgsNone())
		exc.DefineMethod("signm", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.Call(self, "message")
		}, mrb.ArgsNone())
		mrb.ClassGet("Interrupt").DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			if len(args) > 1 {
				return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 0..1)", len(args))
			}
			msg := mrb.StrNew("Interrupt")
			if len(args) == 1 {
				msg = args[0]
			}
			return setSigExc(mrb, self, int(syscall.SIGINT), msg)
		}, mrb.ArgsOpt(1))
		return nil
	})
}

func setSigExc(mrb *pure.MrbState, self pure.Value, signo int, msg pure.Value) pure.MrbValue {
	mrb.SetExcMessage(self, msg)
	_ = mrb.SetIV(self, "@signo", pure.IntValue(int64(signo)))
	return self
}

func sigExcInit(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
	args := mrb.GetArgs()
	if len(args) == 0 || len(args) > 2 {
		want := "1..2"
		if len(args) == 0 {
			want = "1"
		}
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected %s)", len(args), want)
	}
	if n, ok, err := toInt(mrb, args[0]); err != nil {
		return mrb.RaiseError(err)
	} else if ok {
		if n < 0 || n > platformNSIG {
			return mrb.Raisef(mrb.EArgumentError(), "invalid signal number (%d)", n)
		}
		msg := mrb.StrNew(fmt.Sprintf("SIG%d", n))
		if len(args) > 1 {
			msg = args[1]
		} else if name, ok := signame(int(n)); ok {
			msg = mrb.StrNew("SIG" + name)
		}
		return setSigExc(mrb, self, int(n), msg)
	}
	if len(args) > 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given 2, expected 1)")
	}
	n, err := Number(mrb, args[0], false, false)
	if err != nil {
		return mrb.RaiseError(err)
	}
	name, _ := signame(n)
	return setSigExc(mrb, self, n, mrb.StrNew("SIG"+name))
}

// toInt is v as an Integer, through #to_int for what is not a name; false
// for a name or what has none.
func toInt(mrb *pure.MrbState, v pure.Value) (int64, bool, error) {
	if v.IsNil() || isName(v) || !v.IsInt() && !mrb.RespondTo(v, mrb.Intern("to_int")) {
		return 0, false, nil
	}
	n, err := mrb.ImplicitInt(v)
	return n, err == nil, err
}

func isName(v pure.Value) bool { return v.IsString() || v.IsSym() }

// sigListPure gives a copy of one Hash: the names are the same objects each
// time, as MRI's.
func sigListPure(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
	h := mrb.GetIV(self, "__list")
	if h.IsNil() {
		h = mrb.HashNew()
		eachSignal(func(name string, signo int) {
			mrb.HashSet(h, mrb.StrNew(name).Freeze(), pure.IntValue(int64(signo)))
		})
		_ = mrb.SetIV(self, "__list", h)
	}
	return mrb.Call(h, "dup")
}

// signame is the name of signal number n.
func signame(n int) (string, bool) {
	for _, name := range order {
		if signo, ok := signals[name]; ok && signo == n {
			return name, true
		}
	}
	return "", false
}

func sigNamePure(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	n, err := mrb.ImplicitInt(mrb.GetArgsFirst())
	if err != nil {
		return mrb.RaiseError(err)
	}
	if name, ok := signame(int(n)); ok {
		return mrb.StrNew(name)
	}
	return pure.NilValue()
}

// trapHow is what handles a signal (MRI's trap_handler func).
type trapHow int

const (
	howInitial trapHow = iota // no trap yet
	howRuby                   // the trap's command, or without one Ruby's default: raise
	howIgnore
	howSystem // the OS default action
	howChild  // MRI's SIGCHLD handler: nothing visible
	howOther  // MRI's own that shows as nil: SIGPIPE's, where a write raises EPIPE, and SIGSYS's
)

// traps are a state's handlers: a callable, a String to evaluate, nil
// (ignored, and reported so).
type traps struct {
	cmd     map[int]pure.Value
	how     map[int]trapHow
	exitCmd pure.Value // trap("EXIT")'s, held as the others
	hasExit bool
}

func defaultHow(signo int) trapHow {
	switch name, _ := signame(signo); {
	case pure.RubySignal(syscall.Signal(signo)):
		return howRuby
	case name == "CHLD":
		return howChild
	case name == "PIPE" || name == "SYS":
		return howOther
	}
	return howSystem
}

// report is what trap returns for the handler it replaces.
func (t *traps) report(mrb *pure.MrbState, signo int) pure.Value {
	if cmd, ok := t.cmd[signo]; ok {
		return cmd
	}
	how := t.how[signo]
	if how == howInitial {
		how = howSystem
		if mrb.SignalDefaultsOn() {
			how = defaultHow(signo)
			if ossignal.Ignored(syscall.Signal(signo)) && how == howRuby {
				how = howIgnore // by the parent process (nohup)
			}
			if signo == int(syscall.SIGABRT) {
				how = howOther // the crash report's
			}
		}
	}
	switch how {
	case howIgnore:
		return mrb.StrNew("IGNORE")
	case howSystem:
		return mrb.StrNew("SYSTEM_DEFAULT")
	case howRuby, howChild:
		return mrb.StrNew("DEFAULT")
	}
	return pure.NilValue()
}

func (t *traps) trap(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	args := mrb.GetArgs()
	if len(args) == 0 || len(args) > 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1..2)", len(args))
	}
	signo, err := trapNumber(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	cmd := mrb.GetArgsBlock()
	if len(args) > 1 {
		cmd = args[1]
	} else if cmd.IsNil() {
		return mrb.Raisef(mrb.EArgumentError(), "tried to create Proc object without a block")
	}
	switch name, _ := signame(signo); name {
	case "SEGV", "BUS", "ILL", "FPE", "VTALRM":
		return mrb.Raisef(mrb.EArgumentError(), "can't trap reserved signal: SIG%s", name)
	case "KILL", "STOP":
		einval, _ := mrb.ConstGet(mrb.ModuleGet("Errno"), mrb.Intern("EINVAL"))
		return mrb.Raisef(einval.Class(), "Invalid argument - SIG%s", name)
	}

	// what the command means (MRI's trap_handler)
	how, keep := howRuby, true // keep: cmd is the command itself
	name := cmd
	if !isName(cmd) {
		if name, err = mrb.CheckString(cmd); err != nil {
			return mrb.RaiseError(err)
		}
	}
	if cmd.IsNil() {
		how = howIgnore
	} else if isName(name) {
		if cmd = name; name.IsSym() {
			cmd = mrb.StrNew(mrb.String(name))
		}
		switch mrb.String(cmd) {
		case "", "SIG_IGN", "IGNORE":
			how, keep = howIgnore, false
		case "SYSTEM_DEFAULT":
			how, keep = howSystem, false
		case "SIG_DFL", "DEFAULT":
			how, keep = defaultHow(signo), false
		}
	}
	if signo == 0 {
		return t.trapExit(mrb, cmd, keep && how == howRuby)
	}
	prev := t.report(mrb, signo)
	if old, ok := t.cmd[signo]; ok {
		mrb.GCProtect(old)
		mrb.GCUnregister(old)
		delete(t.cmd, signo)
	}
	if keep {
		// only this map holds the handler: it is a root while it is in it
		mrb.GCRegister(cmd)
		t.cmd[signo] = cmd
	}
	t.how[signo] = how
	switch how {
	case howRuby:
		mrb.SignalCatch(syscall.Signal(signo), !keep)
	case howIgnore, howOther:
		if signals["PIPE"] == signo {
			// programs started have its default action even so (MRI)
			mrb.SignalNothing(syscall.Signal(signo))
			break
		}
		mrb.SignalIgnore(syscall.Signal(signo))
	default:
		mrb.SignalSystemDefault(syscall.Signal(signo))
	}
	return prev
}

// trapExit is trap("EXIT"): the handler runs at exit, before the at_exit ones.
func (t *traps) trapExit(mrb *pure.MrbState, cmd pure.Value, set bool) pure.MrbValue {
	prev := pure.NilValue()
	if t.hasExit {
		prev = t.exitCmd
		mrb.GCProtect(prev)
		mrb.GCUnregister(prev)
	}
	t.hasExit = set
	if !set {
		mrb.SetExitTrap(nil)
		return prev
	}
	mrb.GCRegister(cmd)
	t.exitCmd = cmd
	if cmd.IsString() && mrb.String(cmd) == "EXIT" {
		mrb.SetExitTrap(nil)
		return prev
	}
	mrb.SetExitTrap(func() error { return call(mrb, cmd, 0) })
	return prev
}

// run runs signo's handler; false when it has none.
func (t *traps) run(mrb *pure.MrbState, signo int) (bool, error) {
	cmd, ok := t.cmd[signo]
	if !ok {
		return false, nil
	}
	if cmd.IsNil() || cmd.IsInt() || cmd.IsFloat() || cmd.IsTrue() || cmd.IsFalse() {
		return true, nil // MRI runs no immediate
	}
	mrb.GCProtect(cmd) // the handler may set another one
	return true, call(mrb, cmd, signo)
}

func call(mrb *pure.MrbState, cmd pure.Value, signo int) error {
	if !cmd.IsString() {
		_, err := mrb.Funcall(cmd, "call", pure.IntValue(int64(signo)))
		return err
	}
	if mrb.String(cmd) == "EXIT" {
		_, err := mrb.Funcall(mrb.TopSelf(), "exit")
		return err
	}
	_, err := mrb.EvalString(mrb.String(cmd), "(eval)", 1, mrb.TopSelf(), mrb.ObjectClass())
	return err
}

// trapNumber is the signal trap is given: a number, or a name.
func trapNumber(mrb *pure.MrbState, v pure.Value) (int, error) {
	if !v.IsInt() {
		return Number(mrb, v, false, true)
	}
	if n := v.Int(); n >= 0 && n < platformNSIG {
		return int(n), nil
	}
	return 0, mrb.Errorf(mrb.EArgumentError(), "invalid signal number (%s)", mrb.String(v))
}

// Number resolves a signal's name, "INT", "SIGINT", :INT or a #to_str
// (MRI's signm2signo). negative: "-INT", for Process.kill, gives -2;
// exitOK: "EXIT" is one, 0. The error is a Ruby one.
func Number(mrb *pure.MrbState, v pure.Value, negative, exitOK bool) (int, error) {
	if !isName(v) {
		s, err := mrb.CheckString(v)
		if err != nil {
			return 0, err
		}
		if s.IsNil() {
			return 0, mrb.Errorf(mrb.EArgumentError(), "bad signal type %s", mrb.ClassName(mrb.ObjClass(v)))
		}
		v = s
	}
	name := mrb.String(v)
	if strings.Contains(name, "\x00") {
		return 0, mrb.Errorf(mrb.EArgumentError(), "signal name with null byte")
	}
	base, group := strings.CutPrefix(name, "-")
	if group && !negative {
		return 0, mrb.Errorf(mrb.EArgumentError(), "negative signal name: %s", name)
	}
	base = strings.TrimPrefix(base, "SIG")
	n, ok := signals[base]
	if !ok || n == 0 && !exitOK {
		return 0, mrb.Errorf(mrb.EArgumentError(), "unsupported signal 'SIG%s'", base)
	}
	if group {
		n = -n
	}
	return n, nil
}
