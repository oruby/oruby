//go:build unix

package stdlib

import (
	"os"
	"os/exec"
	"syscall"

	rt "github.com/oruby/oruby/rt"
)

// open3ShellArgv: a command string runs with /bin/sh -c
func open3ShellArgv(line string) []string { return []string{"/bin/sh", "-c", line} }

func open3Prepare(*exec.Cmd) {}

// waitStatusInt is the wait(2) status of a finished child
func waitStatusInt(ps *os.ProcessState) int { return int(ps.Sys().(syscall.WaitStatus)) }

func open3Spawn(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	rt.FlushStdIO(mrb) // $stdout/$stderr first, as MRI's prefork
	args := mrb.GetArgs().Slice()
	cmd, err := open3Command(mrb, args[0], args[1], args[2])
	if err != nil {
		return raiseOpen3Error(mrb, err)
	}

	// The parent ends go to Ruby's IO.for_fd after the child starts.
	type pipe struct{ read, write int }
	var pipes []pipe
	newPipe := func() (pipe, error) {
		syscall.ForkLock.RLock()
		defer syscall.ForkLock.RUnlock()
		var fds [2]int
		if err := syscall.Pipe(fds[:]); err != nil {
			return pipe{}, err
		}
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
		p := pipe{read: fds[0], write: fds[1]}
		pipes = append(pipes, p)
		return p, nil
	}
	success := false
	defer func() {
		for i, p := range pipes {
			if !success || i == 0 {
				_ = syscall.Close(p.read)
			}
			if !success || i != 0 {
				_ = syscall.Close(p.write)
			}
		}
	}()
	in, err := newPipe()
	if err != nil {
		return mrb.RaiseError(err)
	}
	out, err := newPipe()
	if err != nil {
		return mrb.RaiseError(err)
	}
	stderrWrite := out.write
	stderrRead := mrb.NilValue()
	if !args[3].Bool() {
		stderr, err := newPipe()
		if err != nil {
			return mrb.RaiseError(err)
		}
		stderrWrite, stderrRead = stderr.write, rt.Int(stderr.read)
	}

	pid, err := syscall.ForkExec(cmd.Path, cmd.Args, &syscall.ProcAttr{
		Dir: cmd.Dir, Env: cmd.Environ(),
		Files: []uintptr{uintptr(in.read), uintptr(out.write), uintptr(stderrWrite)},
	})
	if err != nil {
		return mrb.RaiseError(err)
	}
	success = true
	return mrb.AryNewFromValues(rt.Int(pid), rt.Int(in.write), rt.Int(out.read), stderrRead)
}
