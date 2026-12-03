// RException, RubyError and raising.
// Port of: src/error.c, include/mruby/error.h, src/backtrace.c

package pure

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
)

// RException is an Exception (struct RException).
type RException struct {
	RBasic
	mesg      Value
	backtrace Value
}

func (e *RException) Value() Value { return objValue(&e.RBasic) }

func (mrb *MrbState) makeSysStackError() *RClass {
	if c := mrb.constGetOpt(mrb.objectClass, mrb.Intern("SystemStackError")); c.Class() != nil {
		return c.Class()
	}
	return mrb.runtimeError
}

// RubyError is a Ruby exception (or a non-local exit in flight) seen from
// Go: what Funcall, Yield, Load and the like return when Ruby code raised.
type RubyError struct {
	mrb *MrbState
	exc *RBasic
}

// Exception returns the exception object.
func (e *RubyError) Exception() Value { return objValue(e.exc) }

func (e *RubyError) Error() string {
	if e.exc.tt == MrbTTBreak {
		return "break from proc-closure (LocalJumpError)"
	}
	v := objValue(e.exc)
	msg := e.mrb.excMessage(v)
	cls := e.mrb.ClassName(realClass(e.exc.c))
	if msg == "" {
		return cls
	}
	return msg + " (" + cls + ")"
}

// newExc makes an exception of class c with message msg (mrb_exc_new).
func (mrb *MrbState) newExc(c *RClass, msg string) Value {
	e := &RException{}
	e.tt, e.c = MrbTTException, c
	e.mesg = mrb.StrNew(msg)
	return e.Value()
}

// ExcNew makes an exception object without raising it.
func (mrb *MrbState) ExcNew(c *RClass, msg string) Value { return mrb.newExc(c, msg) }

func (mrb *MrbState) excMessage(v Value) string {
	if v.Type() != MrbTTException {
		return ""
	}
	m := v.exc().mesg
	if m.Type() == MrbTTString {
		return m.String()
	}
	if m.IsNil() {
		return mrb.ClassName(realClass(v.exc().c))
	}
	return mrb.inspectString(m)
}

// errorf returns a Go error carrying a new Ruby exception; it does not
// raise. VM code turns it into a raise with mrb.raiseErr.
func (mrb *MrbState) errorf(c *RClass, format string, args ...any) error {
	msg := format
	if len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	}
	return &RubyError{mrb: mrb, exc: mrb.newExc(c, msg).basic()}
}

// Errorf is errorf for Go code building on the package.
func (mrb *MrbState) Errorf(c *RClass, format string, args ...any) error {
	return mrb.errorf(c, format, args...)
}

// Raise records an exception of class c as pending and returns nil. A Go
// method raises with `return mrb.Raise(...)`; the VM unwinds when the
// method returns (mrb_raise without the longjmp).
func (mrb *MrbState) Raise(c *RClass, msg string) Value {
	mrb.exc = mrb.newExc(c, msg).basic()
	return nilValue
}

// Raisef is Raise with formatting (mrb_raisef).
func (mrb *MrbState) Raisef(c *RClass, format string, args ...any) Value {
	return mrb.Raise(c, fmt.Sprintf(format, args...))
}

// RaiseError makes err pending: a RubyError re-raises its exception, any
// other error becomes a RuntimeError.
func (mrb *MrbState) RaiseError(err error) Value {
	if err == nil {
		return nilValue
	}
	mrb.exc = mrb.errExc(err)
	return nilValue
}

// RaiseValue raises an exception object (mrb_exc_raise).
func (mrb *MrbState) RaiseValue(exc Value) Value {
	if exc.Type() != MrbTTException {
		return mrb.Raise(mrb.typeError, "exception object expected")
	}
	mrb.exc = exc.basic()
	return nilValue
}

func (mrb *MrbState) errExc(err error) *RBasic {
	// the exception itself, also from compiled code (AotError) or wrapped
	// (%w): re-raising keeps its class, message and backtrace
	var re *RubyError
	if errors.As(err, &re) && re.exc != nil {
		return re.exc
	}
	var ae *AotError
	if errors.As(err, &ae) && !ae.Exc.IsNil() {
		return ae.Exc.basic()
	}
	if te, ok := err.(*TypedError); ok {
		cls := mrb.runtimeError
		if te.Class != "" {
			if c := mrb.constGetOpt(mrb.objectClass, mrb.Intern(te.Class)); c.Class() != nil {
				cls = c.Class()
			}
		}
		return mrb.newExc(cls, te.Msg).basic()
	}
	return mrb.newExc(mrb.runtimeError, err.Error()).basic()
}

// TypedError is a Go error that maps to a named Ruby exception class when
// passed to (*MrbState).RaiseError.
type TypedError struct {
	Class string
	Msg   string
}

func (e *TypedError) Error() string {
	if e.Class == "" {
		return e.Msg
	}
	return e.Class + ": " + e.Msg
}

func ETypeError(format string, args ...any) error {
	return &TypedError{Class: "TypeError", Msg: fmt.Sprintf(format, args...)}
}

func EArgumentError(format string, args ...any) error {
	return &TypedError{Class: "ArgumentError", Msg: fmt.Sprintf(format, args...)}
}

func EFloatDomainError(format string, args ...any) error {
	return &TypedError{Class: "FloatDomainError", Msg: fmt.Sprintf(format, args...)}
}

func ERangeError(format string, args ...any) error {
	return &TypedError{Class: "RangeError", Msg: fmt.Sprintf(format, args...)}
}

func ERuntimeError(format string, args ...any) error {
	return &TypedError{Class: "RuntimeError", Msg: fmt.Sprintf(format, args...)}
}

func (mrb *MrbState) Err() error {
	if mrb.exc == nil {
		return nil
	}
	return &RubyError{mrb: mrb, exc: mrb.exc}
}

func (mrb *MrbState) RaiseObj(obj Value) Value {
	return mrb.RaiseValue(obj)
}

func (mrb *MrbState) ExcRaise(obj Value) Value {
	return mrb.RaiseValue(obj)
}

func (mrb *MrbState) NotImplemented() Value {
	return mrb.Raise(mrb.notImpError, "not implemented")
}

// SysFail raises err, an OS error, as its Errno class (Errno::ENOENT for a
// missing file), as MRI's rb_sys_fail; SystemCallError for a code pure has no
// class for.
func (mrb *MrbState) SysFail(err error) Value {
	if err == nil {
		return nilValue
	}
	var en syscall.Errno
	if errors.As(err, &en) {
		if name, ok := errnoNames[en]; ok {
			if c := mrb.constGetOpt(mrb.ModuleGet("Errno"), mrb.Intern(name)); c.Class() != nil {
				return mrb.Raise(c.Class(), err.Error())
			}
		}
	}
	return mrb.Raise(mrb.ESystemCallError(), err.Error())
}

// errnoNames are the Errno classes of the codes an OS error carries.
var errnoNames = map[syscall.Errno]string{
	syscall.ENOENT: "ENOENT", syscall.EACCES: "EACCES", syscall.EEXIST: "EEXIST",
	syscall.ENOTDIR: "ENOTDIR", syscall.EISDIR: "EISDIR", syscall.EINVAL: "EINVAL",
	syscall.EPERM: "EPERM", syscall.EPIPE: "EPIPE", syscall.EAGAIN: "EAGAIN",
	syscall.EBADF: "EBADF", syscall.EXDEV: "EXDEV", syscall.ENOTEMPTY: "ENOTEMPTY",
	syscall.ENODEV: "ENODEV", syscall.ENFILE: "ENFILE", syscall.EMFILE: "EMFILE",
	syscall.ENOSPC: "ENOSPC", syscall.EROFS: "EROFS", syscall.ESPIPE: "ESPIPE",
	syscall.ECONNREFUSED: "ECONNREFUSED", syscall.ECONNRESET: "ECONNRESET",
	syscall.ETIMEDOUT: "ETIMEDOUT",
}

func EIndexError(format string, args ...any) error {
	return &TypedError{Class: "IndexError", Msg: fmt.Sprintf(format, args...)}
}

func EError(cls, format string, args ...any) error {
	return &TypedError{Class: cls, Msg: fmt.Sprintf(format, args...)}
}

func EFrozenError(format string, args ...any) error {
	return &TypedError{Class: "FrozenError", Msg: fmt.Sprintf(format, args...)}
}

func (mrb *MrbState) ExcMessage(v Value) Value {
	if v.Type() != MrbTTException {
		return nilValue
	}
	return v.exc().mesg
}

func (mrb *MrbState) SetExcMessage(v, msg Value) error {
	if v.Type() != MrbTTException {
		return ETypeError("exception expected")
	}
	v.exc().mesg = msg
	return nil
}

func (mrb *MrbState) ExcBacktrace(v Value) Value {
	if v.Type() != MrbTTException {
		return nilValue
	}
	return v.exc().backtrace
}

func (mrb *MrbState) SetExcBacktrace(v, bt Value) error {
	if v.Type() != MrbTTException {
		return ETypeError("exception expected")
	}
	v.exc().backtrace = bt
	return nil
}

// ERegexpError returns RegexpError, defining it under Object if needed.
func (mrb *MrbState) ERegexpError() *RClass {
	if c := mrb.constGetOpt(mrb.objectClass, mrb.Intern("RegexpError")).Class(); c != nil {
		return c
	}
	return mrb.DefineClass("RegexpError", mrb.standardError)
}

func (mrb *MrbState) EFloatDomainError() *RClass {
	return mrb.floatDomainError
}

func (mrb *MrbState) TypeName(v Value) string {
	return mrb.typeNameForError(v)
}

func (mrb *MrbState) ExcGet(name string) *RClass {
	return mrb.ClassGet(name)
}

func (mrb *MrbState) ENotImplementedError() *RClass {
	return mrb.notImpError
}

func (mrb *MrbState) ArgnumError(given, min, max int) Value {
	return mrb.RaiseError(mrb.argnumErrorRange(given, min, max))
}

// takeError returns the pending exception as an error and clears it.
func (mrb *MrbState) takeError() error {
	if mrb.exc == nil {
		return nil
	}
	e := &RubyError{mrb: mrb, exc: mrb.exc}
	mrb.exc = nil
	return e
}

// Exc returns the pending exception (nil Value when none).
func (mrb *MrbState) Exc() Value { return objValue(mrb.exc) }

// ClearExc drops the pending exception.
func (mrb *MrbState) ClearExc() { mrb.exc = nil }

func (mrb *MrbState) frozenErr(v Value) error {
	return mrb.errorf(mrb.frozenError, "can't modify frozen %s: %s", mrb.ClassName(mrb.ObjClass(v)), mrb.inspectString(v))
}

func (mrb *MrbState) argnumError(given, req int) error {
	return mrb.errorf(mrb.argumentError, "wrong number of arguments (given %d, expected %d)", given, req)
}

func (mrb *MrbState) argnumErrorRange(given, lo, hi int) error {
	if hi < 0 {
		return mrb.errorf(mrb.argumentError, "wrong number of arguments (given %d, expected %d+)", given, lo)
	}
	if lo == hi {
		return mrb.argnumError(given, lo)
	}
	return mrb.errorf(mrb.argumentError, "wrong number of arguments (given %d, expected %d..%d)", given, lo, hi)
}

// backtraceOf builds a backtrace of the current frames, innermost first.
func (mrb *MrbState) backtrace() []string {
	c := mrb.c
	var lines []string
	for i := c.ci; i >= 0; i-- {
		ci := c.cis[i]
		if ci.proc == nil || ci.proc.irep == nil {
			continue
		}
		ir := ci.proc.irep
		pc := ci.pc - 1
		if ir.code != nil {
			pc = ir.code.byteAddr(pc) // instruction index -> byte offset
		}
		if pc < 0 {
			pc = 0
		}
		file := ir.Filename(pc)
		line := ir.Line(pc)
		var sb strings.Builder
		if file == "" {
			file = "-"
		}
		fmt.Fprintf(&sb, "%s:%d", file, line)
		if ci.mid != 0 {
			fmt.Fprintf(&sb, ":in '%s'", mrb.Name(ci.mid))
		}
		lines = append(lines, sb.String())
	}
	return lines
}

func (mrb *MrbState) scriptErrorClass() *RClass { return mrb.scriptError }

func (mrb *MrbState) noMethodErr(recv Value, mid MrbSym) error {
	return mrb.errorf(mrb.noMethodError, "undefined method '%s' for %s", mrb.Name(mid), mrb.describeForError(recv))
}

// describeForError renders the receiver part of a NoMethodError message
// the way MRI 4.1 does: "nil", "an instance of Foo", "class Foo".
func (mrb *MrbState) describeForError(v Value) string {
	switch {
	case v.IsNil():
		return "nil"
	case v.IsTrue():
		return "true"
	case v.IsFalse():
		return "false"
	case v.Type() == MrbTTClass:
		return "class " + mrb.ClassName(v.class())
	case v.Type() == MrbTTModule:
		return "module " + mrb.ClassName(v.class())
	case v.IsUndef():
		return "main"
	}
	if v.Identical(mrb.topSelf) {
		return "main:Object"
	}
	return "an instance of " + mrb.ClassName(mrb.ObjClass(v))
}

// errClass returns the top-level class name, or def when it is missing.
func (mrb *MrbState) errClass(name string, def *RClass) *RClass {
	if v, ok := mrb.objectClass.iv.get(mrb.Intern(name)); ok && v.Class() != nil {
		return v.Class()
	}
	return def
}
