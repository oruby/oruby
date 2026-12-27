// Kernel#exit, #exit!, #abort and #at_exit, SystemExit, and how a program
// ends (FinishProgram, ReportException) as MRI's.
// Port of: none (MRI's process.c rb_f_exit, rb_f_abort; eval_jump.c)

package pure

import (
	"errors"
	"io"
	"os"
)

func (mrb *MrbState) initExit() {
	k := mrb.kernelModule
	se := mrb.ClassGet("SystemExit")
	// SystemExit.new(status = 0, message = "exit"); status true/false is 0/1
	mrb.DefineMethodV(se, "initialize", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		status, msg := int64(0), Value(mrb.StrNew("exit"))
		if len(args) > 0 {
			switch a := args[0]; {
			case a.IsInt():
				status = a.Int()
				args = args[1:]
			case a.Type() == MrbTTTrue:
				args = args[1:]
			case a.Type() == MrbTTFalse:
				status = 1
				args = args[1:]
			}
		}
		if len(args) > 0 {
			msg = args[0]
		}
		_ = mrb.SetIV(self, "@status", IntValue(status))
		if self.Type() == MrbTTException {
			self.exc().mesg = msg
		}
		return self
	}, ArgsAny())
	mrb.DefineMethodV(se, "status", func(mrb *MrbState, self Value) Value {
		if v := mrb.GetIV(self, "@status"); v.IsInt() {
			return v
		}
		return IntValue(0)
	}, ArgsNone())
	mrb.DefineMethodV(se, "success?", func(mrb *MrbState, self Value) Value {
		v := mrb.GetIV(self, "@status")
		return BoolValue(!v.IsInt() || v.Int() == 0)
	}, ArgsNone())
	mrb.DefineModuleFunctionV(k, "exit", func(mrb *MrbState, self Value) Value {
		status, err := exitStatus(mrb, mrb.GetArgs(), 0)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.raiseSystemExit(status, mrb.StrNew("exit"))
	}, ArgsOpt(1))
	mrb.DefineModuleFunctionV(k, "exit!", func(mrb *MrbState, self Value) Value {
		status, err := exitStatus(mrb, mrb.GetArgs(), 1)
		if err != nil {
			return mrb.RaiseError(err)
		}
		flushWriter(mrb.Stdout)
		flushWriter(mrb.Stderr)
		os.Exit(int(status)) // no ensure, no at_exit handlers, as MRI
		return nilValue
	}, ArgsOpt(1))
	mrb.DefineModuleFunctionV(k, "abort", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		msg := Value(mrb.StrNew("exit"))
		if len(args) > 0 {
			m, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			_, _ = io.WriteString(mrb.Stderr, m.String()+"\n")
			msg = m
		}
		return mrb.raiseSystemExit(1, msg)
	}, ArgsOpt(1))
	mrb.DefineNotImplemented(k, "fork")
	mrb.DefineModuleFunctionV(k, "at_exit", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			return mrb.Raise(mrb.argumentError, "called without a block")
		}
		escapeValue(blk)
		mrb.atExit = append(mrb.atExit, blk)
		return blk
	}, ArgsNone())
}

// AtExit runs blk with the at_exit handlers.
func (mrb *MrbState) AtExit(blk *RProc) {
	v := blk.Value()
	escapeValue(v)
	mrb.atExit = append(mrb.atExit, v)
}

// exitStatus is exit's or exit!'s status argument: true 0, false 1, an
// Integer; def when absent.
func exitStatus(mrb *MrbState, args []Value, def int64) (int64, error) {
	if len(args) == 0 {
		return def, nil
	}
	switch a := args[0]; {
	case a.Type() == MrbTTTrue:
		return 0, nil
	case a.Type() == MrbTTFalse && !a.IsNil():
		return 1, nil
	default:
		v, err := mrb.convertType(a, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			return 0, err
		}
		return v.Int(), nil
	}
}

func (mrb *MrbState) raiseSystemExit(status int64, msg Value) Value {
	exc, err := mrb.FuncallArgv(mrb.ClassGet("SystemExit").Value(), mrb.Intern("new"), []Value{IntValue(status), msg}, nil)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.RaiseValue(exc)
}

// systemExitStatus is the status of a SystemExit err.
func (mrb *MrbState) systemExitStatus(err error) (int, bool) {
	var re *RubyError
	if !errors.As(err, &re) || re.exc == nil {
		return 0, false
	}
	exc := re.Exception()
	if !mrb.IsKindOf(exc, mrb.ClassGet("SystemExit")) {
		return 0, false
	}
	if v := mrb.GetIV(exc, "@status"); v.IsInt() {
		return int(v.Int()), true
	}
	return 0, true
}

// runAtExit runs the at_exit handlers, the last registered first, and
// returns the exit status: code, or the status of an exit one calls. An
// error one raises is reported and the others still run (MRI).
func (mrb *MrbState) runAtExit(code int) int {
	if run := mrb.threads.sig.exitTrap; run != nil {
		mrb.threads.sig.exitTrap = nil
		if err := run(); err != nil {
			if status, ok := mrb.systemExitStatus(err); ok {
				code = status
			} else {
				mrb.printError(mrb.GVGet(mrb.Intern("$0")).String(), err)
				code = 1
			}
		}
	}
	for len(mrb.atExit) > 0 {
		blk := mrb.atExit[len(mrb.atExit)-1]
		mrb.atExit = mrb.atExit[:len(mrb.atExit)-1]
		if _, err := mrb.CallProc(blk.proc(), mrb.topSelf, nil, nil); err != nil {
			if status, ok := mrb.systemExitStatus(err); ok {
				code = status
				continue
			}
			// printed as an uncaught error is (MRI's rb_ec_error_print)
			mrb.printError(mrb.GVGet(mrb.Intern("$0")).String(), err)
			code = 1
		}
	}
	// then the finalizers of objects still alive, as MRI's rb_objspace_call_finalizer;
	// an error in one is ignored
	for len(mrb.finalizers) > 0 {
		fn, id := mrb.finalizers[0], mrb.finalizerIDs[0]
		mrb.finalizers, mrb.finalizerIDs = mrb.finalizers[1:], mrb.finalizerIDs[1:]
		_, _ = mrb.Funcall(fn, "call", IntValue(int64(id)))
	}
	return code
}

// FinishProgram ends a program that ran to its end: the at_exit handlers
// run, and the exit status is returned.
func (mrb *MrbState) FinishProgram(prog string) int {
	return mrb.runAtExit(0)
}

// FlushOutput writes what $stdout and $stderr hold back.
func (mrb *MrbState) FlushOutput() {
	flushWriter(mrb.Stdout)
	flushWriter(mrb.Stderr)
}

func flushWriter(w io.Writer) {
	if f, ok := w.(interface{ Flush() error }); ok {
		_ = f.Flush()
	}
}
