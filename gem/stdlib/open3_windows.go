package stdlib

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/oruby/oruby/gem/process"
	rt "github.com/oruby/oruby/rt"
)

// open3ShellArgv: a command string runs with the command interpreter
// (COMSPEC), as MRI's
func open3ShellArgv(line string) []string {
	shell := os.Getenv("COMSPEC")
	if shell == "" {
		shell = os.Getenv("SystemRoot") + `\System32\cmd.exe`
	}
	return []string{shell, "/c", line}
}

// open3Prepare gives cmd.exe the command string unquoted, as MRI does
func open3Prepare(cmd *exec.Cmd) {
	if len(cmd.Args) == 3 && cmd.Args[1] == "/c" && cmd.Args[0] == cmd.Path {
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + cmd.Path + `" /c ` + cmd.Args[2]}
	}
}

// waitStatusInt: the exit code shifted left 8, as MRI's $?.to_i on Windows
func waitStatusInt(ps *os.ProcessState) int { return ps.ExitCode() << 8 }

// open3Spawn starts the command with pipes for its standard streams; the
// parent ends (handles) go to Ruby's IO.for_fd
func open3Spawn(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	rt.FlushStdIO(mrb) // $stdout/$stderr first, as MRI's prefork
	args := mrb.GetArgs().Slice()
	cmd, err := open3Command(mrb, args[0], args[1], args[2])
	if err != nil {
		return raiseOpen3Error(mrb, err)
	}
	var opened []*os.File
	closeAll := func() {
		for _, f := range opened {
			_ = f.Close()
		}
	}
	newPipe := func() (*os.File, *os.File, error) {
		r, w, err := os.Pipe()
		if err == nil {
			opened = append(opened, r, w)
		}
		return r, w, err
	}
	inR, inW, err := newPipe()
	if err != nil {
		return mrb.RaiseError(err)
	}
	outR, outW, err := newPipe()
	if err != nil {
		closeAll()
		return mrb.RaiseError(err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, outW
	stderrRead := mrb.NilValue()
	var errR *os.File
	if !args[3].Bool() {
		var errW *os.File
		errR, errW, err = newPipe()
		if err != nil {
			closeAll()
			return mrb.RaiseError(err)
		}
		cmd.Stderr = errW
	}
	if err := cmd.Start(); err != nil {
		closeAll()
		return mrb.RaiseError(err)
	}
	// the child's ends close here; the parent's go to Ruby as duplicated
	// handles (an *os.File would close its own when collected)
	_ = inR.Close()
	_ = outW.Close()
	if s, ok := cmd.Stderr.(*os.File); ok && s != outW {
		_ = s.Close()
	}
	keep := func(f *os.File) rt.Value {
		var h syscall.Handle
		p, _ := syscall.GetCurrentProcess()
		if err := syscall.DuplicateHandle(p, syscall.Handle(f.Fd()), p, &h, 0, false, syscall.DUPLICATE_SAME_ACCESS); err != nil {
			return mrb.NilValue()
		}
		_ = f.Close()
		return rt.Int(int(h))
	}
	if errR != nil {
		stderrRead = keep(errR)
	}
	// Process.detach (open3.rb) waits for it by pid
	process.TrackChild(cmd.Process.Pid)
	return mrb.AryNewFromValues(rt.Int(cmd.Process.Pid), keep(inW), keep(outR), stderrRead)
}
