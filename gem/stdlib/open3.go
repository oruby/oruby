package stdlib

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"syscall"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

type open3ArgumentError string

func (e open3ArgumentError) Error() string { return string(e) }

func raiseOpen3Error(mrb *rt.MrbState, err error) rt.MrbValue {
	var argument open3ArgumentError
	if errors.As(err, &argument) {
		return mrb.Raise(mrb.EArgumentError(), argument.Error())
	}
	var path *os.PathError
	if errors.As(err, &path) && errors.Is(path.Err, exec.ErrNotFound) {
		return rb.Raise(mrb, "Errno::ENOENT", "No such file or directory - %s", path.Path)
	}
	// a chdir: directory that is not there, as MRI's spawn reports it
	var errno syscall.Errno
	if path != nil && errors.As(path.Err, &errno) {
		if name, ok := open3Errnos[errno]; ok {
			msg := errno.Error()
			return rb.Raise(mrb, "Errno::"+name, "%s - %s", strings.ToUpper(msg[:1])+msg[1:], path.Path)
		}
	}
	return mrb.RaiseError(err)
}

var open3Errnos = map[syscall.Errno]string{syscall.ENOENT: "ENOENT", syscall.ENOTDIR: "ENOTDIR", syscall.EACCES: "EACCES"}

func open3Command(mrb *rt.MrbState, env, command, chdir rt.Value) (*exec.Cmd, error) {
	var argv []string
	var path string
	for i, value := range rt.RArraySlice(command) {
		if i == 0 && value.Type() == rt.MrbTTArray {
			pair := rt.RArraySlice(value)
			if len(pair) != 2 {
				return nil, open3ArgumentError("expected a [command, argv0] pair")
			}
			path = mrb.String(pair[0])
			argv = append(argv, mrb.String(pair[1]))
		} else {
			argv = append(argv, mrb.String(value))
		}
	}
	if len(argv) == 0 {
		return nil, open3ArgumentError("wrong number of arguments (given 0, expected 1+)")
	}
	if path == "" {
		if len(argv) == 1 && strings.ContainsAny(argv[0], "*?{}[]<>()~&|\\$;'`\"\n# ") {
			argv = open3ShellArgv(argv[0])
		}
		path = argv[0]
	}
	if !strings.Contains(path, "/") {
		resolved, err := exec.LookPath(path)
		if err != nil {
			return nil, &os.PathError{Op: "exec", Path: path, Err: err}
		}
		path = resolved
	}

	cmd := &exec.Cmd{Path: path, Args: argv}
	open3Prepare(cmd)
	if !chdir.IsNil() {
		cmd.Dir = mrb.String(chdir)
		// checked here: ForkExec's bare errno would not say it was the chdir
		if fi, err := os.Stat(cmd.Dir); err != nil {
			errno := syscall.ENOENT
			_ = errors.As(err, &errno)
			return nil, &os.PathError{Op: "chdir", Path: cmd.Dir, Err: errno}
		} else if !fi.IsDir() {
			return nil, &os.PathError{Op: "chdir", Path: cmd.Dir, Err: syscall.ENOTDIR}
		}
	}
	if !env.IsNil() {
		overrides := map[string]rt.Value{}
		for _, key := range rt.RArraySlice(mrb.HashKeys(env).Value()) {
			overrides[mrb.String(key)] = mrb.HashGet(env, key)
		}
		for _, entry := range cmd.Environ() {
			key, _, _ := strings.Cut(entry, "=")
			if _, replaced := overrides[key]; !replaced {
				cmd.Env = append(cmd.Env, entry)
			}
		}
		for key, value := range overrides {
			if !value.IsNil() {
				cmd.Env = append(cmd.Env, key+"="+mrb.String(value))
			}
		}
	}
	return cmd, nil
}

func open3Capture(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	cmd, err := open3Command(mrb, args[0], args[1], args[2])
	if err != nil {
		return raiseOpen3Error(mrb, err)
	}
	if !args[4].IsNil() {
		cmd.Stdin = strings.NewReader(mrb.String(args[4]))
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	switch mrb.String(args[3]) {
	case "combined":
		cmd.Stderr = &stdout
	case "stdout":
		cmd.Stderr = io.Discard
	}
	mrb.Blocking(func() { err = cmd.Run() })
	var exited *exec.ExitError
	if err != nil && !errors.As(err, &exited) {
		return mrb.RaiseError(err)
	}
	statusClass := mrb.ClassGetUnder(mrb.ModuleGet("Process"), "Status")
	result, err := rt.Funcall(mrb, statusClass.Value(), "__oruby_for", rt.Int(cmd.ProcessState.Pid()), rt.Int(waitStatusInt(cmd.ProcessState)))
	if err != nil {
		return mrb.RaiseError(err)
	}
	buildString := func(b *bytes.Buffer) rt.Value {
		if args[5].Bool() {
			return mrb.BytesValue(b.Bytes()).Value()
		}
		return mrb.StrNew(b.String()).Value()
	}
	return mrb.AryNewFromValues(buildString(&stdout), buildString(&stderr), result)
}
