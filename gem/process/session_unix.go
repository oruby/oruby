//go:build oruby_pure && unix

package process

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/oruby/oruby/pure"
)

// replaceProcess runs cmd in this process's place.
func replaceProcess(cmd *exec.Cmd) error {
	if cmd.Dir != "" {
		if err := os.Chdir(cmd.Dir); err != nil {
			return err
		}
	}
	// the redirected standard streams
	for fd, s := range []any{cmd.Stdin, cmd.Stdout, cmd.Stderr} {
		if f, ok := s.(*os.File); ok && f != nil && int(f.Fd()) != fd {
			if err := dup2(int(f.Fd()), fd); err != nil {
				return err
			}
		}
	}
	return syscall.Exec(cmd.Path, cmd.Args, environ(cmd))
}

func initSession(mrb *pure.MrbState, proc *pure.RClass) {
	proc.DefineModuleFunction("getpgrp", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		return pure.IntValue(int64(syscall.Getpgrp()))
	}, mrb.ArgsNone())
	proc.DefineModuleFunction("setsid", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		sid, err := syscall.Setsid()
		if err != nil {
			return mrb.SysFail(err)
		}
		return pure.IntValue(int64(sid))
	}, mrb.ArgsNone())
}
