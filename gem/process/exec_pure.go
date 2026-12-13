//go:build oruby_pure

// Kernel#system and Kernel#` for the pure runtime, on os/exec: an optional
// env Hash, then a command string (run by /bin/sh when it needs a shell, as
// MRI decides) or a program and its arguments, then options (exception:,
// chdir:, in:, out:, err:, unsetenv_others:). $? is the child's
// Process::Status. The cgo build has the full spawn options (process.go).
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
	"strings"
	"syscall"

	"github.com/oruby/oruby/pure"
)

// shellMeta are the characters for which MRI runs a command string with
// /bin/sh rather than splitting it into words (rb_exec_fillarg).
const shellMeta = "*?{}[]<>()~&|\\$;'`\"\n#="

// shellWords are the reserved words and special built-ins that make MRI run
// a command string with the shell.
var shellWords = map[string]bool{
	"case": true, "do": true, "done": true, "elif": true, "else": true, "esac": true, "fi": true,
	"for": true, "if": true, "in": true, "then": true, "until": true, "while": true, "!": true,
	".": true, ":": true, "break": true, "continue": true, "eval": true, "exec": true, "exit": true,
	"export": true, "readonly": true, "return": true, "set": true, "shift": true, "times": true,
	"trap": true, "unset": true,
}

type execSpec struct {
	cmd       *exec.Cmd
	name      string // the program, for error messages
	exception bool
	closers   []io.Closer
}

func (s *execSpec) close() {
	for _, c := range s.closers {
		_ = c.Close()
	}
}

// parseExec reads [env,] command... [, options] into a Cmd.
func parseExec(mrb *pure.MrbState, args []pure.Value) (*execSpec, error) {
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
			s, err := mrb.FSPath(pair[0])
			if err != nil {
				return nil, err
			}
			words[0] = s
			argv0 = pair[1].String()
			continue
		}
		s, err := mrb.FSPath(a)
		if err != nil {
			return nil, err
		}
		words[i] = s
	}
	spec := &execSpec{}
	if len(words) == 1 && argv0 == "" {
		line := words[0]
		fields := strings.Fields(line)
		if strings.ContainsAny(line, shellMeta) || len(fields) > 0 && shellWords[fields[0]] {
			spec.cmd = exec.Command("/bin/sh", "-c", line)
			spec.name = line
		} else {
			if len(fields) == 0 {
				return nil, &os.PathError{Op: "exec", Path: line, Err: syscall.ENOENT}
			}
			spec.cmd = exec.Command(fields[0], fields[1:]...)
			spec.name = fields[0]
		}
	} else {
		spec.cmd = exec.Command(words[0], words[1:]...)
		spec.name = words[0]
		if argv0 != "" {
			spec.cmd.Args[0] = argv0
		}
	}
	cmd := spec.cmd
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Env = os.Environ()
	unsetOthers := false
	if !opts.IsNil() {
		var err error
		for _, k := range arySlice(mrb, mrb.HashKeys(opts)) {
			v := mrb.HashGet(opts, k)
			key := k.String()
			if k.IsSym() {
				key = mrb.Name(k.Sym())
			}
			switch key {
			case "exception":
				spec.exception = v.Truthy()
			case "chdir":
				if cmd.Dir, err = mrb.FSPath(v); err != nil {
					return nil, err
				}
			case "unsetenv_others":
				unsetOthers = v.Truthy()
			case "pgroup":
				// true or 0: a new group; an Integer: join it; nil/false: none
				switch {
				case v.IsInt():
					setPgroup(cmd, int(v.Int()))
				case v.Truthy():
					setPgroup(cmd, 0)
				}
			case "close_others":
				// os/exec passes the child only its stdio and ExtraFiles
			case "in", "out", "err":
				f, err := redirectFile(mrb, v, key == "in")
				if err != nil {
					spec.close()
					return nil, err
				}
				if f != nil {
					spec.closers = append(spec.closers, f)
				}
				// :close leaves the stream unset (nil interfaces, not a nil
				// *os.File: exec gives the child /dev/null)
				switch {
				case key == "in" && f == nil:
					cmd.Stdin = nil
				case key == "in":
					cmd.Stdin = f
				case key == "out" && f == nil:
					cmd.Stdout = nil
				case key == "out":
					cmd.Stdout = f
				case f == nil:
					cmd.Stderr = nil
				default:
					cmd.Stderr = f
				}
			default:
				spec.close()
				return nil, pure.EArgumentError("wrong exec option symbol: %s", key)
			}
		}
	}
	if unsetOthers {
		cmd.Env = nil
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

// redirectFile opens what an in:/out:/err: option names: a path (File::NULL
// included), :close (nothing), or an IO (its descriptor, shared).
func redirectFile(mrb *pure.MrbState, v pure.Value, read bool) (*os.File, error) {
	if v.IsSym() && mrb.Name(v.Sym()) == "close" {
		return nil, nil
	}
	if v.Type() == pure.MrbTTString {
		if read {
			return os.Open(v.String())
		}
		return os.OpenFile(v.String(), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	}
	fd, err := mrb.Funcall(v, "fileno")
	if err != nil {
		return nil, err
	}
	if !fd.IsInt() {
		return nil, pure.EArgumentError("wrong exec redirect action")
	}
	// a duplicate, so closing ours leaves the Ruby IO open
	nfd, err := syscall.Dup(int(fd.Int()))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(nfd), "redirect"), nil
}

func removeEnv(env []string, name string) []string {
	out := env[:0]
	for _, kv := range env {
		if !strings.HasPrefix(kv, name+"=") {
			out = append(out, kv)
		}
	}
	return out
}

// runExec starts and waits for the command (other Ruby threads run while it
// does), sets $? and returns the wait status, or the error that kept it from
// starting.
func runExec(mrb *pure.MrbState, statusCls *pure.RClass, spec *execSpec) (syscall.WaitStatus, error) {
	defer spec.close()
	if err := spec.cmd.Start(); err != nil {
		// as MRI: a command that cannot run leaves $? at exit 127
		mrb.GVSet(mrb.Intern("$?"), processStatus(mrb, statusCls, 0, syscall.WaitStatus(127<<8)))
		return 0, err
	}
	var werr error
	mrb.Blocking(func() { werr = spec.cmd.Wait() })
	var raw syscall.WaitStatus
	if st := spec.cmd.ProcessState; st != nil {
		raw, _ = st.Sys().(syscall.WaitStatus)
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
	if errors.As(err, &en) {
		errno = en
	} else if !errors.Is(err, exec.ErrNotFound) && !errors.Is(err, os.ErrNotExist) {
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
			if spec.exception {
				return raiseExecError(mrb, spec.name, err)
			}
			return pure.NilValue()
		}
		if raw.Exited() && raw.ExitStatus() == 127 && spec.cmd.Path == "/bin/sh" {
			return pure.NilValue() // the shell found no such command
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
		line, err := mrb.FSPath(mrb.GetArgsFirst())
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
		return mrb.StrNew(out.String())
	}
	spawn := func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		spec, err := parseExec(mrb, mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		err = spec.cmd.Start()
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
		_ = spec.cmd.Process.Release() // Process.wait reaps it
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
		var raw syscall.WaitStatus
		var got int
		var err error
		mrb.Blocking(func() {
			for {
				got, err = syscall.Wait4(pid, &raw, flags, nil)
				if err != syscall.EINTR {
					return
				}
			}
		})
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
	mrb.ConstSet(proc, mrb.Intern("WNOHANG"), pure.IntValue(syscall.WNOHANG))
	mrb.ConstSet(proc, mrb.Intern("WUNTRACED"), pure.IntValue(syscall.WUNTRACED))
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
