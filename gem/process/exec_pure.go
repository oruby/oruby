//go:build oruby_pure

// Kernel#system and Kernel#` for the pure runtime, on os/exec: an optional
// env Hash, then a command string (run by /bin/sh when it needs a shell, as
// MRI decides) or a program and its arguments, then options (exception:,
// chdir:, unsetenv_others:, pgroup: and redirections of the three standard
// streams). $? is the child's Process::Status. IO.popen is in popen_pure.go. The cgo build has the full spawn options (process.go).
// Port of: process.c (rb_f_system, rb_exec_fillarg) and io.c (rb_f_backquote)
// of MRI 4.1, for these options.

package process

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"

	"github.com/oruby/oruby/pure"
)

type execSpec struct {
	cmd       *exec.Cmd
	name      string // the program, for error messages
	exception bool
	closers   []io.Closer
	// closeOthers is close_others: true
	closeOthers bool
}

// start starts the command.
func (s *execSpec) start() error {
	if s.closeOthers {
		defer closeOthers(nil)()
	}
	return s.cmd.Start()
}

func (s *execSpec) close() {
	for _, c := range s.closers {
		_ = c.Close()
	}
}

// execBase is what a caller of parseExecWith gives its command to start with.
type execBase struct {
	stdin, stdout *os.File // nil: the program's own
	argv          bool     // one word is a program too, never a shell line
}

// execWord is a word of a command.
func execWord(mrb *pure.MrbState, v pure.Value) (string, error) {
	if v.Type() == pure.MrbTTString && strings.IndexByte(v.String(), 0) >= 0 {
		return "", pure.EArgumentError("string contains null byte")
	}
	return mrb.FSPath(v)
}

// parseExec reads [env,] command... [, options] into a Cmd.
func parseExec(mrb *pure.MrbState, args []pure.Value) (*execSpec, error) {
	return parseExecWith(mrb, args, execBase{})
}

func parseExecWith(mrb *pure.MrbState, args []pure.Value, base execBase) (*execSpec, error) {
	var env, opts pure.Value = pure.NilValue(), pure.NilValue()
	if len(args) > 0 && args[0].IsHash() {
		env, args = args[0], args[1:]
	}
	if len(args) > 0 && args[len(args)-1].IsHash() {
		opts, args = args[len(args)-1], args[:len(args)-1]
	}
	if len(args) == 0 {
		return nil, pure.EArgumentError("wrong number of arguments (given 0, expected 1+)")
	}
	words := make([]string, len(args))
	argv0 := ""
	for i, a := range args {
		if i == 0 && a.Type() == pure.MrbTTArray {
			// [program, argv0]
			pair := arySlice(mrb, a)
			if len(pair) != 2 {
				return nil, pure.EArgumentError("wrong first argument")
			}
			s, err := execWord(mrb, pair[0])
			if err != nil {
				return nil, err
			}
			words[0] = s
			argv0 = pair[1].String()
			continue
		}
		s, err := execWord(mrb, a)
		if err != nil {
			return nil, err
		}
		words[i] = s
	}
	spec := &execSpec{}
	if len(words) == 1 && argv0 == "" && !base.argv {
		var err error
		if spec.cmd, spec.name, err = lineCommand(words[0]); err != nil {
			return nil, err
		}
	} else {
		spec.cmd = wordsCommand(words)
		spec.name = words[0]
		if argv0 != "" {
			spec.cmd.Args[0] = argv0
		}
	}
	cmd := spec.cmd
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if base.stdin != nil {
		cmd.Stdin = base.stdin
	}
	if base.stdout != nil {
		cmd.Stdout = base.stdout
	}
	cmd.Env = os.Environ()
	unsetOthers := false
	var fromChild [3]int // 1 + the child's stream this one is a copy of
	if !opts.IsNil() {
		for _, k := range arySlice(mrb, mrb.HashKeys(opts)) {
			v := mrb.HashGet(opts, k)
			key := ""
			if k.IsSym() {
				key = mrb.Name(k.Sym())
			}
			targets, isStream, err := redirectTargets(mrb, k)
			if err != nil {
				spec.close()
				return nil, err
			}
			if isStream {
				f, child, err := redirectSource(mrb, v, targets[0] == 0)
				if err != nil {
					spec.close()
					return nil, err
				}
				if f != nil {
					spec.closers = append(spec.closers, f)
				}
				for _, fd := range targets {
					if fd > 2 && child != 0 {
						spec.close()
						return nil, pure.EArgumentError("wrong exec redirect action")
					} else if fd > 2 {
						setStream(cmd, fd, f)
					} else if fromChild[fd] = child; child == 0 {
						setStream(cmd, fd, f)
					}
				}
				continue
			}
			switch key {
			case "exception":
				spec.exception = v.Truthy()
			case "chdir":
				if cmd.Dir, err = mrb.FSPath(v); err != nil {
					spec.close()
					return nil, err
				}
			case "unsetenv_others":
				unsetOthers = v.Truthy()
			case "pgroup", "new_pgroup":
				if (key == "new_pgroup") != (runtime.GOOS == "windows") {
					spec.close()
					return nil, pure.EArgumentError("wrong exec option symbol: %s", key)
				}
				// true or 0: a new group; an Integer: join it; nil/false: none
				switch {
				case v.IsInt():
					setPgroup(cmd, int(v.Int()))
				case v.Truthy():
					setPgroup(cmd, 0)
				}
			case "close_others":
				// ours are close-on-exec: this is for one that a program
				// inherited or opened to its children (close_on_exec = false)
				spec.closeOthers = v.Truthy()
			default:
				spec.close()
				return nil, pure.EArgumentError("wrong exec option symbol: %s", key)
			}
		}
	}
	for fd, from := range fromChild {
		switch from {
		case 1:
			f, _ := cmd.Stdin.(*os.File)
			setStream(cmd, fd, f)
		case 2:
			f, _ := cmd.Stdout.(*os.File)
			setStream(cmd, fd, f)
		case 3:
			f, _ := cmd.Stderr.(*os.File)
			setStream(cmd, fd, f)
		}
	}
	if unsetOthers {
		cmd.Env = []string{} // nil is os/exec's word for this process's
	}
	if !env.IsNil() {
		for _, k := range arySlice(mrb, mrb.HashKeys(env)) {
			name := k.String()
			v := mrb.HashGet(env, k)
			cmd.Env = removeEnv(cmd.Env, name)
			if !v.IsNil() {
				cmd.Env = append(cmd.Env, name+"="+v.String())
			}
		}
	}
	return spec, nil
}

// setStream gives the child f as its descriptor fd; a nil f leaves a
// standard stream unset (a nil interface, not a nil *os.File), so that the
// child gets /dev/null, and another one closed.
func setStream(cmd *exec.Cmd, fd int, f *os.File) {
	switch {
	case fd > 2:
		for len(cmd.ExtraFiles) <= fd-3 {
			cmd.ExtraFiles = append(cmd.ExtraFiles, nil)
		}
		cmd.ExtraFiles[fd-3] = f
	case fd == 0 && f == nil:
		cmd.Stdin = nil
	case fd == 0:
		cmd.Stdin = f
	case fd == 1 && f == nil:
		cmd.Stdout = nil
	case fd == 1:
		cmd.Stdout = f
	case f == nil:
		cmd.Stderr = nil
	default:
		cmd.Stderr = f
	}
}

func isIO(mrb *pure.MrbState, v pure.Value) bool {
	return mrb.ObjIsKindOf(v, mrb.ClassGet("IO"))
}

// streamFd is the descriptor :in, :out, :err, an Integer or an IO names.
func streamFd(mrb *pure.MrbState, v pure.Value) (fd int, ok bool, err error) {
	switch {
	case v.IsSym():
		switch mrb.Name(v.Sym()) {
		case "in":
			return 0, true, nil
		case "out":
			return 1, true, nil
		case "err":
			return 2, true, nil
		}
	case v.IsInt():
		if v.Int() < 0 {
			return 0, false, pure.EArgumentError("negative file descriptor")
		}
		return int(v.Int()), true, nil
	case !v.Immediate() && isIO(mrb, v):
		n, err := mrb.Funcall(v, "fileno")
		return int(n.Int()), err == nil, err
	}
	return 0, false, nil
}

// redirectTargets are the child's streams an option's key names (:out, 2,
// STDERR, [:out, :err]); isStream is false for an option of another kind.
func redirectTargets(mrb *pure.MrbState, k pure.Value) (fds []int, isStream bool, err error) {
	keys := []pure.Value{k}
	if k.Type() == pure.MrbTTArray {
		keys = arySlice(mrb, k)
	}
	for _, k := range keys {
		fd, ok, err := streamFd(mrb, k)
		if err != nil {
			return nil, false, err
		}
		if !ok {
			if len(keys) == 1 && k.IsSym() {
				return nil, false, nil
			}
			return nil, false, pure.EArgumentError("wrong exec redirect action")
		}
		if fd > 2 && runtime.GOOS == "windows" { // no ExtraFiles there
			return nil, false, pure.EArgumentError("redirecting file descriptor %d is not supported", fd)
		}
		fds = append(fds, fd)
	}
	if len(fds) == 0 {
		return nil, false, pure.EArgumentError("wrong exec redirect action")
	}
	return fds, true, nil
}

// redirectSource opens what a redirection's value names: a path (File::NULL
// included), [path, mode, perm], :close (nothing), or a descriptor of this
// process (:out, 1, an IO), shared. [:child, :out] is the child's own: child
// is then 1 + its number.
func redirectSource(mrb *pure.MrbState, v pure.Value, read bool) (f *os.File, child int, err error) {
	path, flags, perm := v, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, os.FileMode(0o644)
	if read {
		flags = os.O_RDONLY
	}
	if v.IsSym() && mrb.Name(v.Sym()) == "close" {
		return nil, 0, nil
	}
	if v.Type() == pure.MrbTTArray {
		a := arySlice(mrb, v)
		if len(a) == 2 && a[0].IsSym() && mrb.Name(a[0].Sym()) == "child" {
			fd, ok, err := streamFd(mrb, a[1])
			if err == nil && (!ok || fd > 2) {
				err = pure.EArgumentError("wrong exec redirect action")
			}
			return nil, fd + 1, err
		}
		if len(a) == 0 || len(a) > 3 {
			return nil, 0, pure.EArgumentError("wrong exec redirect action")
		}
		path, flags = a[0], os.O_RDONLY
		if len(a) > 1 && a[1].IsInt() {
			flags = int(a[1].Int())
		} else if len(a) > 1 {
			if flags, err = openFlags(a[1].String()); err != nil {
				return nil, 0, err
			}
		}
		if len(a) > 2 && a[2].IsInt() {
			perm = os.FileMode(a[2].Int())
		}
	} else if fd, ok, err := streamFd(mrb, v); err != nil {
		return nil, 0, err
	} else if ok {
		// a duplicate, so closing ours leaves the Ruby IO open
		f, err := dupFile(fd)
		return f, 0, err
	}
	if path.Type() != pure.MrbTTString && !mrb.RespondTo(path, mrb.Intern("to_path")) {
		return nil, 0, pure.EArgumentError("wrong exec redirect action")
	}
	name, err := mrb.FSPath(path)
	if err != nil {
		return nil, 0, err
	}
	f, err = os.OpenFile(name, flags, perm)
	return f, 0, err
}

// openFlags are the open(2) flags of a mode String.
func openFlags(mode string) (int, error) {
	access, _, _ := strings.Cut(mode, ":")
	plus := strings.Contains(access, "+")
	switch rest := strings.Trim(access, "bt+"); {
	case rest == "r" && plus:
		return os.O_RDWR, nil
	case rest == "r":
		return os.O_RDONLY, nil
	case rest == "w" && plus:
		return os.O_RDWR | os.O_CREATE | os.O_TRUNC, nil
	case rest == "w":
		return os.O_WRONLY | os.O_CREATE | os.O_TRUNC, nil
	case rest == "a" && plus:
		return os.O_RDWR | os.O_CREATE | os.O_APPEND, nil
	case rest == "a":
		return os.O_WRONLY | os.O_CREATE | os.O_APPEND, nil
	}
	return 0, pure.EArgumentError("invalid access mode %s", mode)
}

func removeEnv(env []string, name string) []string {
	out := env[:0]
	for _, kv := range env {
		if key, _, _ := strings.Cut(kv, "="); !sameEnvName(key, name) {
			out = append(out, kv)
		}
	}
	return out
}

// runExec starts and waits for the command (other Ruby threads run while it
// does), sets $? and returns the wait status, or the error that kept it from
// starting.
func runExec(mrb *pure.MrbState, statusCls *pure.RClass, spec *execSpec) (waitStatus, error) {
	defer spec.close()
	if err := spec.start(); err != nil {
		// as MRI: a command that cannot run leaves $? at exit 127
		mrb.GVSet(mrb.Intern("$?"), processStatus(mrb, statusCls, 0, exitedWith(127)))
		return 0, err
	}
	var werr error
	left := &leftExec{pid: spec.cmd.Process.Pid, done: make(chan struct{})}
	go func() {
		werr = spec.cmd.Wait()
		if st := spec.cmd.ProcessState; st != nil {
			left.raw = stateStatus(st)
		}
		close(left.done)
	}()
	finished := false
	defer func() {
		if !finished { // also when Thread#kill ended the wait
			leaveExec(left)
		}
	}()
	if err := waitDone(mrb, left.done); err != nil {
		return 0, err
	}
	finished = true
	var raw waitStatus
	if st := spec.cmd.ProcessState; st != nil {
		raw = stateStatus(st)
	} else if werr != nil {
		return 0, werr
	}
	mrb.GVSet(mrb.Intern("$?"), processStatus(mrb, statusCls, int64(spec.cmd.Process.Pid), raw))
	return raw, nil
}

// raiseExecError raises the Errno MRI raises for a command that cannot run
// (Errno::ENOENT.new(name): "No such file or directory - name").
func raiseExecError(mrb *pure.MrbState, name string, err error) pure.Value {
	errno := syscall.ENOENT
	var en syscall.Errno
	var re *pure.RubyError
	if errors.As(err, &re) {
		return mrb.RaiseError(err)
	} else if errors.As(err, &en) {
		errno = pure.OSErrno(en)
	} else if !errors.Is(err, exec.ErrNotFound) && !errors.Is(err, exec.ErrDot) && !errors.Is(err, os.ErrNotExist) {
		return mrb.RaiseError(err)
	}
	// SystemCallError.new(name, errno) is the Errno subclass, as in MRI
	exc, err := mrb.Funcall(mrb.ESystemCallError().Value(), "new", mrb.StrNew(name), pure.IntValue(int64(errno)))
	if err == nil {
		return mrb.ExcRaise(exc)
	}
	return mrb.SysFail(&os.PathError{Op: "exec", Path: name, Err: errno})
}

func initExec(mrb *pure.MrbState, statusCls *pure.RClass) {
	system := func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		spec, err := parseExec(mrb, mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		raw, err := runExec(mrb, statusCls, spec)
		if err != nil {
			var re *pure.RubyError
			if errors.As(err, &re) { // a signal's handler raised
				return mrb.RaiseError(err)
			}
			if spec.exception {
				return raiseExecError(mrb, spec.name, err)
			}
			return pure.NilValue()
		}
		if shellNotFound(spec.cmd, raw) {
			return pure.NilValue()
		}
		ok := raw.Exited() && raw.ExitStatus() == 0
		if !ok && spec.exception {
			how := fmt.Sprintf("exit %d", raw.ExitStatus())
			if raw.Signaled() {
				how = fmt.Sprintf("signal %d", int(raw.Signal()))
			}
			return mrb.Raise(mrb.ERuntimeError(), "Command failed with "+how+": "+strings.Join(spec.cmd.Args, " "))
		}
		return pure.BoolValue(ok)
	}
	backtick := func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		line, err := execWord(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		spec, err := parseExec(mrb, []pure.Value{mrb.StrNew(line)})
		if err != nil {
			return mrb.RaiseError(err)
		}
		var out bytes.Buffer
		spec.cmd.Stdout = &out
		if _, err := runExec(mrb, statusCls, spec); err != nil {
			return raiseExecError(mrb, spec.name, err)
		}
		return mrb.StrNew(textOutput(out.String()))
	}
	spawn := func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		spec, err := parseExec(mrb, mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		err = spec.start()
		spec.close() // the child has its own copies
		if err != nil {
			name := spec.name
			// spawn names the chdir: directory (system names the program)
			var pe *os.PathError
			if errors.As(err, &pe) && pe.Op == "chdir" {
				name = pe.Path
			}
			return raiseExecError(mrb, name, err)
		}
		pid := spec.cmd.Process.Pid
		leaveChild(spec.cmd.Process)
		return pure.IntValue(int64(pid))
	}
	// wait: Process.wait(pid = -1, flags = 0), its pid (nil for WNOHANG and
	// no child done) and $?. Any child (-1) is any child in the program's
	// process group (0): the eval compiler, also a child, has its own.
	wait := func(mrb *pure.MrbState) (int, pure.Value, bool) {
		args := mrb.GetArgs()
		pid, flags := -1, 0
		if len(args) > 0 && !args[0].IsNil() {
			pid = int(args[0].Int())
		}
		if len(args) > 1 && !args[1].IsNil() {
			flags = int(args[1].Int())
		}
		if pid == -1 {
			pid = 0
		}
		got, raw, err, interrupted := waitChild(mrb, pid, flags)
		if interrupted != nil {
			return 0, mrb.RaiseError(interrupted), false
		}
		if err != nil {
			return 0, mrb.SysFail(err), false
		}
		if got == 0 {
			return 0, pure.NilValue(), false
		}
		st := processStatus(mrb, statusCls, int64(got), raw)
		mrb.GVSet(mrb.Intern("$?"), st)
		return got, st, true
	}
	waitPid := func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		got, v, ok := wait(mrb)
		if !ok {
			return v
		}
		return pure.IntValue(int64(got))
	}
	waitPid2 := func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		got, v, ok := wait(mrb)
		if !ok {
			return v
		}
		return mrb.AryNewFromValues(pure.IntValue(int64(got)), v)
	}
	initPopen(mrb, statusCls)
	proc := mrb.ModuleGet("Process")
	proc.DefineModuleFunction("spawn", spawn, mrb.ArgsAny())
	for _, name := range []string{"wait", "waitpid"} {
		proc.DefineModuleFunction(name, waitPid, mrb.ArgsOpt(2))
	}
	for _, name := range []string{"wait2", "waitpid2"} {
		proc.DefineModuleFunction(name, waitPid2, mrb.ArgsOpt(2))
	}
	proc.DefineModuleFunction("last_status", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		return mrb.GVGet(mrb.Intern("$?"))
	}, mrb.ArgsNone())
	mrb.ConstSet(proc, mrb.Intern("WNOHANG"), pure.IntValue(wNoHang))
	mrb.ConstSet(proc, mrb.Intern("WUNTRACED"), pure.IntValue(wUntraced))
	k := mrb.KernelModule()
	k.DefineModuleFunction("spawn", spawn, mrb.ArgsAny())
	k.DefineModuleFunction("system", system, mrb.ArgsAny())
	k.DefineModuleFunction("`", backtick, mrb.ArgsReq(1))
}

func arySlice(mrb *pure.MrbState, ary pure.Value) []pure.Value {
	out := make([]pure.Value, pure.RArrayLen(ary))
	for i := range out {
		out[i] = mrb.AryEntry(ary, i)
	}
	return out
}
