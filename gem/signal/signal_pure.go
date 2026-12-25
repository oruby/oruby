//go:build oruby_pure

package signal

import (
	"fmt"
	"sort"
	"strings"
	"syscall"

	"github.com/oruby/oruby/gem/rb"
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
		sig.DefineModuleFunction("trap", t.trap, mrb.ArgsArg(1, 1))
		mrb.KernelModule().DefineModuleFunction("trap", t.trap, mrb.ArgsArg(1, 1))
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
	if !isName(args[0]) {
		if n, err := rb.Int(mrb, args[0]); err == nil {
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
	}
	if len(args) > 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given 2, expected 1)")
	}
	n, name, err := sigNumber(args[0], mrb)
	if err == "" && n == 0 {
		err = "unsupported signal 'SIG" + name + "'"
	}
	if err != "" {
		return mrb.Raisef(mrb.EArgumentError(), "%s", err)
	}
	name, _ = signame(n)
	return setSigExc(mrb, self, n, mrb.StrNew("SIG"+name))
}

func isName(v pure.Value) bool { return v.IsString() || v.IsSym() }

func sigListPure(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	names := make([]string, 0, len(signals))
	for k := range signals {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		a, b := names[i], names[j]
		if signals[a] != signals[b] {
			return signals[a] < signals[b]
		}
		if aliases[a] != aliases[b] {
			return !aliases[a]
		}
		return a < b
	})
	h := mrb.HashNew()
	for _, k := range names {
		mrb.HashSet(h, mrb.StrNew(k), pure.IntValue(int64(signals[k])))
	}
	return h
}

// signame is the canonical name of signal number n.
func signame(n int) (string, bool) {
	best, found := "", false
	for k, v := range signals {
		if v != n {
			continue
		}
		if !found || aliases[best] && !aliases[k] || aliases[best] == aliases[k] && k < best {
			best, found = k, true
		}
	}
	return best, found
}

func sigNamePure(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	n := mrb.GetArgsFirst()
	if !n.IsInt() {
		return mrb.Raisef(mrb.ETypeError(), "no implicit conversion into Integer")
	}
	if name, ok := signame(int(n.Int())); ok {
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
	howOther  // MRI's SIGPIPE one: ignored, a write raises EPIPE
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
	case name == "PIPE":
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
	signo, name, msg := sigNumber(args[0], mrb)
	if msg != "" {
		return mrb.Raisef(mrb.EArgumentError(), "%s", msg)
	}
	cmd := mrb.GetArgsBlock()
	if len(args) > 1 {
		cmd = args[1]
	} else if cmd.IsNil() {
		return mrb.Raisef(mrb.EArgumentError(), "tried to create Proc object without a block")
	}
	switch name, _ = signame(signo); name {
	case "SEGV", "BUS", "ILL", "FPE", "VTALRM":
		return mrb.Raisef(mrb.EArgumentError(), "can't trap reserved signal: SIG%s", name)
	case "KILL", "STOP":
		einval, _ := mrb.ConstGet(mrb.ModuleGet("Errno"), mrb.Intern("EINVAL"))
		return mrb.Raisef(einval.Class(), "Invalid argument - SIG%s", name)
	}

	// what the command means (MRI's trap_handler)
	how, keep := howRuby, true // keep: cmd is the command itself
	if cmd.IsNil() {
		how = howIgnore
	} else if isName(cmd) {
		switch s := mrb.String(cmd); s {
		case "", "SIG_IGN", "IGNORE":
			how, keep = howIgnore, false
		case "SYSTEM_DEFAULT":
			how, keep = howSystem, false
		case "SIG_DFL", "DEFAULT":
			how, keep = defaultHow(signo), false
		default:
			cmd = mrb.StrNew(s).Freeze()
		}
	}
	if signo == 0 {
		return t.trapExit(mrb, cmd, keep && how == howRuby && !(isName(cmd) && mrb.String(cmd) == "EXIT"))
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
	mrb.SetExitTrap(func() error { return call(mrb, cmd, 0) })
	return prev
}

// run runs signo's handler; false when it has none.
func (t *traps) run(mrb *pure.MrbState, signo int) (bool, error) {
	cmd, ok := t.cmd[signo]
	if !ok {
		return false, nil
	}
	if cmd.IsNil() {
		return true, nil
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

// sigNumber resolves "INT", "SIGINT", :INT or 2; err is ArgumentError's
// message for an unknown one.
func sigNumber(v pure.Value, mrb *pure.MrbState) (int, string, string) {
	if v.IsInt() {
		n := int(v.Int())
		if n < 0 || n >= platformNSIG {
			return 0, "", fmt.Sprintf("invalid signal number (%d)", n)
		}
		name, _ := signame(n)
		return n, name, ""
	}
	if !isName(v) {
		str, err := rb.Str(mrb, v)
		if err != nil {
			return 0, "", "bad signal type " + mrb.ClassName(mrb.ClassOf(v))
		}
		v = mrb.StrNew(str)
	}
	s := strings.TrimPrefix(mrb.String(v), "SIG")
	if n, ok := signals[s]; ok {
		return n, s, ""
	}
	return 0, "", "unsupported signal 'SIG" + s + "'"
}
