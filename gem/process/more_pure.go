//go:build oruby_pure

package process

import (
	"errors"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"

	"github.com/oruby/oruby/pure"
)

// initMore defines exec, Process.waitall, .exit, .getpgrp, .setsid, ... Port
// of: process.c of MRI 4.1. fork and daemon are missing: a Go program cannot
// go on in a forked child.
func initMore(mrb *pure.MrbState, proc, statusCls *pure.RClass) {
	// exec replaces this process; it returns only by an error
	execFn := func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		spec, err := parseExec(mrb, mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		defer spec.close()
		if spec.cmd.Err != nil {
			return raiseExecError(mrb, spec.name, spec.cmd.Err)
		}
		mrb.FlushOutput()
		return raiseExecError(mrb, spec.name, replaceProcess(spec.cmd))
	}
	mrb.DefineModuleFunction(mrb.KernelModule(), "exec", execFn, mrb.ArgsAny())
	proc.DefineModuleFunction("exec", execFn, mrb.ArgsAny())
	for _, name := range []string{"exit", "exit!", "abort"} {
		proc.DefineModuleFunction(name, func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			v, err := mrb.FuncallArgv(mrb.KernelModule().Value(), mrb.Intern(name), mrb.GetArgs(), nil)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}, mrb.ArgsOpt(1))
	}
	proc.DefineModuleFunction("waitall", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		// only the children Ruby code started: this process has others (the
		// eval compiler)
		out := mrb.AryNew()
		for _, kid := range takeChildren() {
			pid, raw, err, interrupted := waitChild(mrb, kid, 0)
			switch {
			case interrupted != nil:
				return mrb.RaiseError(interrupted)
			case errors.Is(err, syscall.ECHILD): // waited for before
				continue
			case err != nil:
				return mrb.SysFail(err)
			}
			mrb.AryPush(out, mrb.AryNewFromValues(pure.IntValue(int64(pid)), processStatus(mrb, statusCls, int64(pid), raw)))
		}
		return out
	}, mrb.ArgsNone())
	proc.DefineModuleFunction("groups", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		ids, err := os.Getgroups()
		if err != nil {
			return mrb.SysFail(err)
		}
		out := mrb.AryNew()
		for _, id := range ids {
			mrb.AryPush(out, pure.IntValue(int64(id)))
		}
		return out
	}, mrb.ArgsNone())
	// the title is not changed: ps shows the program's own
	proc.DefineModuleFunction("setproctitle", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		v := mrb.GetArgsFirst()
		if !v.IsString() {
			return mrb.Raise(mrb.ETypeError(), "no implicit conversion of "+mrb.ClassOf(v).Name()+" into String")
		}
		return v
	}, mrb.ArgsReq(1))
	proc.DefineModuleFunction("warmup", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		if _, err := mrb.Funcall(mrb.ModuleGet("GC").Value(), "start"); err != nil {
			return mrb.RaiseError(err)
		}
		return pure.TrueValue()
	}, mrb.ArgsNone())
	initSession(mrb, proc)
}

// environ is cmd's environment, this process's when it names none.
func environ(cmd *exec.Cmd) []string {
	if cmd.Env == nil {
		return os.Environ()
	}
	return cmd.Env
}

// rubyKids are the processes spawn and popen left for Process.wait.
var rubyKids struct {
	sync.Mutex
	pids []int
}

func noteChild(pid int) {
	rubyKids.Lock()
	defer rubyKids.Unlock()
	rubyKids.pids = append(rubyKids.pids, pid)
}

func forgetChild(pid int) {
	rubyKids.Lock()
	defer rubyKids.Unlock()
	if i := slices.Index(rubyKids.pids, pid); i >= 0 {
		rubyKids.pids = slices.Delete(rubyKids.pids, i, i+1)
	}
}

func takeChildren() []int {
	rubyKids.Lock()
	defer rubyKids.Unlock()
	return slices.Clone(rubyKids.pids)
}
