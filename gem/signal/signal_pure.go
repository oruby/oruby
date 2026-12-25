//go:build oruby_pure

package signal

import (
	"fmt"
	"sort"
	"strings"
	"syscall"

	"github.com/oruby/oruby/pure"
)

// On pure, Signal records trap handlers and returns the previous one, as
// MRI does, but the runtime does not deliver signals to Ruby yet (pure has
// no asynchronous interrupt of the VM): a trapped signal keeps Go's
// default action.
func init() {
	pure.Gem("signal", func(mrb *pure.MrbState) any {
		sig := mrb.DefineModule("Signal")
		sig.DefineModuleFunction("list", sigListPure, mrb.ArgsNone())
		sig.DefineModuleFunction("signame", sigNamePure, mrb.ArgsReq(1))
		sig.DefineModuleFunction("trap", sigTrapPure, mrb.ArgsArg(1, 1))
		mrb.KernelModule().DefineModuleFunction("trap", sigTrapPure, mrb.ArgsArg(1, 1))
		return nil
	})
}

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

// handlers are each state's trap handlers by signal number.
var handlers = map[*pure.MrbState]map[int]pure.Value{}

func sigTrapPure(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	args := mrb.GetArgs()
	if len(args) == 0 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given 0, expected 1..2)")
	}
	signo, name, err := sigNumber(args[0], mrb)
	if err != "" {
		return mrb.Raisef(mrb.EArgumentError(), "%s", err)
	}
	if signo == int(syscall.SIGKILL) || signo == int(syscall.SIGSTOP) {
		einval, _ := mrb.ConstGet(mrb.ModuleGet("Errno"), mrb.Intern("EINVAL"))
		return mrb.Raisef(einval.Class(), "Invalid argument - SIG%s", name)
	}
	cmd := mrb.GetArgsBlock()
	if len(args) > 1 {
		cmd = args[1]
	}
	if cmd.IsString() || cmd.IsSym() {
		switch s := mrb.String(cmd); s {
		case "SIG_IGN", "IGNORE", "":
			cmd = mrb.StrNew("IGNORE")
		case "SIG_DFL", "DEFAULT":
			cmd = mrb.StrNew("DEFAULT")
		}
	}
	hs := handlers[mrb]
	if hs == nil {
		hs = map[int]pure.Value{}
		handlers[mrb] = hs
	}
	prev, ok := hs[signo]
	if !ok {
		prev = mrb.StrNew("DEFAULT")
		if signo == 0 {
			prev = pure.NilValue()
		}
	}
	// only this map holds the handler: it is a root while it is in it
	mrb.GCRegister(cmd)
	hs[signo] = cmd
	if ok {
		mrb.GCProtect(prev)
		mrb.GCUnregister(prev)
	}
	return prev
}

// sigNumber resolves "INT", "SIGINT", :INT or 2; err is ArgumentError's
// message for an unknown one.
func sigNumber(v pure.Value, mrb *pure.MrbState) (int, string, string) {
	if v.IsInt() {
		n := int(v.Int())
		if name, ok := signame(n); ok {
			return n, name, ""
		}
		return 0, "", fmt.Sprintf("invalid signal number (%d)", n)
	}
	s := strings.TrimPrefix(mrb.String(v), "SIG")
	if n, ok := signals[s]; ok {
		return n, s, ""
	}
	return 0, "", "unsupported signal 'SIG" + s + "'"
}
