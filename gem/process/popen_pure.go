//go:build oruby_pure

// IO.popen for the pure runtime. The cgo build's is gem/io/popen.
// Port of: io.c (rb_io_s_popen, popen_extract_opts, pipe_open) of MRI 4.1;
// "-" (fork) is not implemented, as where MRI has no fork.

package process

import (
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"syscall"

	rbio "github.com/oruby/oruby/gem/io"
	"github.com/oruby/oruby/pure"
)

// popenPipe is the Go value of a popen stream: the pipes from the child's
// stdout and to its stdin (nil: not open that way).
type popenPipe struct {
	r, w   *os.File
	pid    int
	done   atomic.Bool
	mrb    *pure.MrbState
	status *pure.RClass // Process::Status
}

// GCLeaf: it holds no Ruby objects the program can lose.
func (p *popenPipe) GCLeaf() {}

// ReadFile and WriteFile are the pipes: gem/io reads and writes them so that
// signals and other threads get their turn.
func (p *popenPipe) ReadFile() *os.File  { return p.r }
func (p *popenPipe) WriteFile() *os.File { return p.w }

func (p *popenPipe) Read(b []byte) (int, error) {
	if p.r == nil {
		return 0, &os.PathError{Op: "read", Path: "pipe", Err: syscall.EBADF}
	}
	return p.r.Read(b)
}

func (p *popenPipe) Write(b []byte) (int, error) {
	if p.w == nil {
		return 0, &os.PathError{Op: "write", Path: "pipe", Err: syscall.EBADF}
	}
	return p.w.Write(b)
}

// Seek: a pipe cannot.
func (p *popenPipe) Seek(int64, int) (int64, error) { return 0, syscall.ESPIPE }

// Fd is the descriptor IO.select and the *_nonblock methods use.
func (p *popenPipe) Fd() uintptr {
	f := p.r
	if f == nil {
		f = p.w
	}
	return uintptr(rbio.RawFd(f))
}

// Close closes the pipes, waits for the child and sets $?.
func (p *popenPipe) Close() error {
	if p.done.Swap(true) {
		return nil
	}
	if p.w != nil {
		_ = p.w.Close()
	}
	if p.r != nil {
		_ = p.r.Close()
	}
	_, raw, err, interrupted := waitChild(p.mrb, p.pid, 0)
	if interrupted != nil {
		return interrupted
	}
	st := pure.NilValue() // Process.wait had it already
	if err == nil {
		st = processStatus(p.mrb, p.status, int64(p.pid), raw)
	}
	p.mrb.GVSet(p.mrb.Intern("$?"), st)
	return nil
}

// popenIOOptions are popen's keywords that open an IO; the others are for
// the command, as spawn's.
var popenIOOptions = map[string]bool{
	"mode": true, "flags": true, "external_encoding": true, "internal_encoding": true, "encoding": true,
	"textmode": true, "binmode": true, "autoclose": true, "newline": true, "universal_newline": true,
	"crlf_newline": true, "cr_newline": true, "lf_newline": true, "invalid": true, "undef": true,
	"replace": true, "xml": true, "fallback": true,
}

// popenExecOptions are the ones parseExecWith knows; popen passes over what
// neither side does, as MRI.
var popenExecOptions = map[string]bool{
	"chdir": true, "unsetenv_others": true, "pgroup": true, "new_pgroup": true, "close_others": true, "in": true, "out": true, "err": true,
}

// popenAccess is how a mode (String, Integer or nil) opens the stream.
func popenAccess(mrb *pure.MrbState, mode, flags pure.Value) (read, write bool, err error) {
	if mode.IsNil() && flags.IsInt() {
		mode = flags
	}
	if mode.IsNil() {
		return true, false, nil
	}
	if mode.IsInt() {
		acc := int(mode.Int()) & (os.O_WRONLY | os.O_RDWR)
		return acc != os.O_WRONLY, acc != os.O_RDONLY, nil
	}
	s, err := mrb.FSPath(mode)
	if err != nil {
		return false, false, err
	}
	fl, err := openFlags(s)
	if err != nil {
		return false, false, err
	}
	acc := fl & (os.O_WRONLY | os.O_RDWR)
	return acc != os.O_WRONLY, acc != os.O_RDONLY, nil
}

// popenBinary: a stream opened in binary mode, which only Windows has apart.
func popenBinary(mrb *pure.MrbState, mode, opts pure.Value) bool {
	if mrb.HashGet(opts, mrb.SymbolValue(mrb.Intern("binmode"))).Truthy() {
		return true
	}
	if !mode.IsString() {
		return false
	}
	access, _, _ := strings.Cut(mode.String(), ":")
	return strings.Contains(access, "b")
}

func initPopen(mrb *pure.MrbState, statusCls *pure.RClass) {
	if _, err := mrb.Require("io"); err != nil {
		return
	}
	cIO := mrb.ClassGet("IO")
	pipeOf := func(mrb *pure.MrbState, self pure.Value) *popenPipe {
		p, _ := mrb.Data(self).(*popenPipe)
		return p
	}
	cIO.DefineClassMethod("popen", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		stream, err := popenStart(mrb, self, statusCls)
		if err != nil {
			return mrb.RaiseError(err)
		}
		blk := mrb.GetArgsBlock()
		if blk.IsNil() {
			return stream
		}
		v, err := mrb.Yield(blk.Value(), stream)
		if !mrb.GetIV(stream, "@closed").Truthy() {
			_ = mrb.SetIV(stream, "@closed", pure.BoolValue(true))
			_ = pipeOf(mrb, stream).Close()
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, mrb.ArgsAny())
	cIO.DefineMethod("pid", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		if mrb.Call(self, "closed?").Truthy() {
			return rbio.RaiseIOError(mrb, "closed stream")
		}
		if p := pipeOf(mrb, self); p != nil {
			return pure.IntValue(int64(p.pid))
		}
		return pure.NilValue()
	}, mrb.ArgsNone())
	// io_methods.rb's close_read and close_write ask these. Every popen
	// stream is duplex, as in MRI: closing the side it has not got does
	// nothing. @mode is how gem/io knows which way a stream is open.
	cIO.DefineMethod("__oruby_popen_duplex?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		return pure.BoolValue(pipeOf(mrb, self) != nil)
	}, mrb.ArgsNone())
	side := func(read bool) func(*pure.MrbState, pure.Value) pure.MrbValue {
		return func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			p := pipeOf(mrb, self)
			if p == nil {
				return pure.NilValue()
			}
			f, left, other := &p.r, os.O_WRONLY, p.w
			if !read {
				f, left, other = &p.w, os.O_RDONLY, p.r
			}
			if *f != nil {
				_ = (*f).Close()
			}
			if other != nil { // the last one stays for Close
				*f = nil
				_ = mrb.SetIV(self, "@mode", pure.IntValue(int64(left)))
			}
			return pure.NilValue()
		}
	}
	cIO.DefineMethod("__oruby_popen_close_read", side(true), mrb.ArgsNone())
	cIO.DefineMethod("__oruby_popen_close_write", side(false), mrb.ArgsNone())
}

// popenStart runs IO.popen([env,] cmd [, mode] [, options]) up to the block:
// it starts the command and returns the stream, an instance of self.
func popenStart(mrb *pure.MrbState, self pure.Value, statusCls *pure.RClass) (pure.Value, error) {
	none := pure.NilValue()
	args := append([]pure.Value(nil), mrb.GetArgs()...)
	ioOpts, execOpts := mrb.HashNew(), mrb.HashNew()
	if n := len(args); n > 1 && args[n-1].IsHash() {
		for _, k := range arySlice(mrb, mrb.HashKeys(args[n-1])) {
			to := execOpts
			if k.IsSym() {
				if name := mrb.Name(k.Sym()); popenIOOptions[name] {
					to = ioOpts
				} else if !popenExecOptions[name] {
					continue
				}
			}
			mrb.HashSet(to, k, mrb.HashGet(args[n-1], k))
		}
		args = args[:n-1]
	}
	env := none
	if len(args) > 1 && args[0].IsHash() {
		env, args = args[0], args[1:]
	}
	if len(args) < 1 || len(args) > 2 {
		return none, pure.EArgumentError("wrong number of arguments (given %d, expected 1..2)", len(args))
	}
	cmdArg := args[0]
	mode := mrb.HashFetch(ioOpts, mrb.SymbolValue(mrb.Intern("mode")), none)
	if len(args) > 1 && !args[1].IsNil() {
		mode = args[1]
	}
	read, write, err := popenAccess(mrb, mode, mrb.HashFetch(ioOpts, mrb.SymbolValue(mrb.Intern("flags")), none))
	if err != nil {
		return none, err
	}
	if !mode.IsNil() {
		mrb.HashSet(ioOpts, mrb.SymbolValue(mrb.Intern("mode")), mode)
	}
	enc, err := rbio.ReadEncOf(mrb, ioOpts)
	if err != nil {
		return none, err
	}

	// the command: a String (for the shell, if it needs one) or an argv
	// with its own env and options; popen's env goes over the argv's
	base := execBase{}
	words := []pure.Value{cmdArg}
	if cmdArg.Type() == pure.MrbTTArray {
		base.argv = true
		words = arySlice(mrb, cmdArg)
		if len(words) > 0 && words[0].IsHash() {
			merged := mrb.HashNew()
			for _, h := range []pure.Value{words[0], env} {
				if h.IsNil() {
					continue
				}
				for _, k := range arySlice(mrb, mrb.HashKeys(h)) {
					mrb.HashSet(merged, k, mrb.HashGet(h, k))
				}
			}
			env, words = merged, words[1:]
		}
		if n := len(words); n > 0 && words[n-1].IsHash() {
			for _, k := range arySlice(mrb, mrb.HashKeys(words[n-1])) {
				mrb.HashSet(execOpts, k, mrb.HashGet(words[n-1], k))
			}
			words = words[:n-1]
		}
		if len(words) == 0 {
			return none, pure.EArgumentError("wrong number of arguments (given 0, expected 1+)")
		}
	} else if s, err := execWord(mrb, cmdArg); err != nil {
		return none, err
	} else if s == "-" {
		return none, mrb.Errorf(mrb.ENotImplementedError(), "fork() function is unimplemented on this machine")
	}

	p := &popenPipe{mrb: mrb, status: statusCls}
	fail := func(err error) (pure.Value, error) {
		for _, f := range []*os.File{p.r, p.w, base.stdin, base.stdout} {
			if f != nil {
				_ = f.Close()
			}
		}
		return none, err
	}
	if read {
		if p.r, base.stdout, err = os.Pipe(); err != nil {
			return fail(err)
		}
	}
	if write {
		if base.stdin, p.w, err = os.Pipe(); err != nil {
			return fail(err)
		}
	}
	all := make([]pure.Value, 0, len(words)+2)
	if !env.IsNil() {
		all = append(all, env)
	}
	spec, err := parseExecWith(mrb, append(append(all, words...), execOpts), base)
	if err != nil {
		var pe *os.PathError
		if errors.As(err, &pe) && pe.Op == "exec" {
			err = execError(mrb, pe.Path, err)
		}
		return fail(err)
	}
	err = spec.cmd.Start()
	spec.close()
	if err != nil {
		mrb.GVSet(mrb.Intern("$?"), processStatus(mrb, statusCls, 0, exitedWith(127)))
		name := spec.name
		var pe *os.PathError
		if errors.As(err, &pe) && pe.Op == "chdir" {
			name = "chdir"
		}
		return fail(execError(mrb, name, err))
	}
	for _, f := range []*os.File{base.stdin, base.stdout} {
		if f != nil {
			_ = f.Close()
		}
	}
	p.pid = spec.cmd.Process.Pid
	leaveChild(spec.cmd.Process) // Close, or Process.wait, reaps it

	stream := mrb.DataWrapInterface(mrb.ClassPtr(self), p).Value()
	acc := os.O_RDONLY
	switch {
	case read && write:
		acc = os.O_RDWR
	case write:
		acc = os.O_WRONLY
	}
	_ = mrb.SetIV(stream, "@mode", pure.IntValue(int64(acc)))
	enc.Label(mrb, stream)
	_ = mrb.SetIV(stream, "@__oruby_sync", pure.BoolValue(true)) // as MRI's
	if !popenBinary(mrb, mode, ioOpts) {
		rbio.SetTextMode(mrb, stream, rbio.TextPipe)
	} else {
		_ = mrb.SetIV(stream, "@binmode", pure.TrueValue())
	}
	return stream, nil
}

// execError is the exception raiseExecError raises, as an error.
func execError(mrb *pure.MrbState, name string, err error) error {
	raiseExecError(mrb, name, err)
	err = mrb.Err()
	mrb.ClearExc()
	return err
}
