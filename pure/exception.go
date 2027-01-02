// RException, RubyError and raising.
// Port of: src/error.c, include/mruby/error.h, src/backtrace.c

package pure

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/oruby/oruby/internal/oserr"
)

type rawBacktraceFrame struct {
	ir  *Irep
	aot *rubySourceFrame
	pc  int32
	mid MrbSym
}

// RException is an Exception (struct RException).
type RException struct {
	RBasic
	mesg      Value
	backtrace Value
	rawBT     []rawBacktraceFrame
	// btFrames: the raised backtrace's frames once rawBT is resolved, and
	// locations their Thread::Backtrace::Locations (backtrace_locations),
	// made on first use; set_backtrace keeps both, as MRI's
	btFrames    []rubySourceFrame
	locations   Value
	noBacktrace bool
	errno       int64 // SystemCallError#errno, when hasErrno
	hasErrno    bool
	// throwTag/throwVal: what Kernel#throw carries to its catch
	throwTag, throwVal Value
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
	mrb   *MrbState
	exc   *RBasic
	token *errToken
}

// errToken lives as long as the last RubyError of a state: the tables its
// exceptions are in go with it (closeHeap). It has a pointer because Go packs
// small objects without one into a block with others, which would then keep
// it, and a closed state, in use.
type errToken struct{ _ *byte }

func (mrb *MrbState) rubyError(exc *RBasic) *RubyError {
	if mrb != nil && mrb.errToken == nil {
		mrb.errToken = new(errToken)
	}
	var tok *errToken
	if mrb != nil {
		tok = mrb.errToken
	}
	return &RubyError{mrb: mrb, exc: exc, token: tok}
}

// Exception returns the exception object.
func (e *RubyError) Exception() Value { return objValue(e.exc) }

func (e *RubyError) Error() string {
	if e.exc.tt == MrbTTBreak {
		return "break from proc-closure (LocalJumpError)"
	}
	v := objValue(e.exc)
	msg := e.mrb.excMessage(v)
	cls := e.mrb.ClassName(realClass(e.mrb.basicClass(e.exc)))
	if msg == "" {
		return cls
	}
	return msg + " (" + cls + ")"
}

// newExc makes an exception of class c with message msg (mrb_exc_new).
func (mrb *MrbState) newExc(c *RClass, msg string) Value {
	e := &RException{}
	e.tt = MrbTTException
	e.setClass(c)
	e.mesg = mrb.StrNew(msg)
	return mrb.registerObj(&e.RBasic)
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
		return mrb.ClassName(realClass(mrb.basicClass(&v.exc().RBasic)))
	}
	if m.IsSym() {
		return mrb.Name(m.Sym())
	}
	saved := mrb.exc
	v, err := mrb.FuncallArgv(m, mrb.sym.toS, nil, nil)
	mrb.exc = saved
	if err != nil || !v.IsString() {
		return mrb.inspectString(m)
	}
	return v.String()
}

// errorf returns a Go error carrying a new Ruby exception; it does not
// raise. VM code turns it into a raise with mrb.raiseErr.
func (mrb *MrbState) errorf(c *RClass, format string, args ...any) error {
	msg := format
	if len(args) > 0 {
		msg = fmt.Sprintf(format, args...)
	}
	return mrb.rubyError(mrb.newExc(c, msg).basic())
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
	// (%w): re-raising keeps its class, message and backtrace. The common
	// unwrapped errors first: errors.As's target escapes (an allocation)
	switch e := err.(type) {
	case *AotError:
		if !e.Exc.IsNil() {
			return e.Exc.basic()
		}
	case *RubyError:
		if e.exc != nil {
			return e.exc
		}
	}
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
	// a Go error of a system call (an *os.PathError of os.Open) is its
	// Errno, as the cgo build's getErrorKlass maps it
	var en syscall.Errno
	if errors.As(err, &en) {
		en = osErrno(en)
		if name, ok := errnoNames[en]; ok {
			if c := mrb.constGetOpt(mrb.ModuleGet("Errno"), mrb.Intern(name)); c.Class() != nil {
				exc := mrb.newExc(c.Class(), mrb.osMessage(err, en))
				exc.exc().errno, exc.exc().hasErrno = int64(en), true
				return exc.basic()
			}
		}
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
	return mrb.rubyError(mrb.exc)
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

// osMessage is the message of err, an OS error, as MRI words it: "No such file
// or directory @ rb_sysopen - /x".
func (mrb *MrbState) osMessage(err error, en syscall.Errno) string {
	if fn, detail, ok := oserr.Describe(err, mrb.SymName(mrb.GetMID())); ok {
		return strerror(int64(en)) + " @ " + fn + " - " + detail
	}
	return errnoMessage(err, en)
}

// errnoMessage is the text of err, an OS error: MRI's own for a bare errno
// ("No child processes").
func errnoMessage(err error, en syscall.Errno) string {
	if _, bare := err.(syscall.Errno); bare {
		return strerror(int64(en))
	}
	return pipeErrMessage(err, en)
}

// pipeErrMessage leaves out the name Go gives a pipe or a socket: "Broken
// pipe", not "write |1: broken pipe".
func pipeErrMessage(err error, en syscall.Errno) string {
	if pe, ok := err.(*os.PathError); ok && (strings.HasPrefix(pe.Path, "|") || en == syscall.EPIPE) {
		return strerror(int64(en))
	}
	return err.Error()
}

// OSErrno is the errno of a system call's error, as the Errno classes have
// it (a Win32 error code's on Windows).
func OSErrno(e syscall.Errno) syscall.Errno { return osErrno(e) }

// SysFail raises err, an OS error, as its Errno class (Errno::ENOENT for a
// missing file), as MRI's rb_sys_fail; SystemCallError for a code pure has no
// class for.
func (mrb *MrbState) SysFail(err error) Value {
	if err == nil {
		return nilValue
	}
	var en syscall.Errno
	if errors.As(err, &en) {
		en = osErrno(en)
		if name, ok := errnoNames[en]; ok {
			if c := mrb.constGetOpt(mrb.ModuleGet("Errno"), mrb.Intern(name)); c.Class() != nil {
				exc := mrb.newExc(c.Class(), mrb.osMessage(err, en))
				exc.exc().errno, exc.exc().hasErrno = int64(en), true
				return mrb.ExcRaise(exc.Value())
			}
		}
	}
	return mrb.Raise(mrb.ESystemCallError(), err.Error())
}

// SysFailDetail is SysFail with MRI's "<strerror> - <detail>" message, as
// rb_syserr_fail_str gives it ("Connection refused - connect(2) for ...").
// An error that is no OS error raises nothing: ok is false.
func (mrb *MrbState) SysFailDetail(err error, detail string) (Value, bool) {
	var en syscall.Errno
	if !errors.As(err, &en) {
		return nilValue, false
	}
	en = osErrno(en)
	name, ok := errnoNames[en]
	if !ok {
		return nilValue, false
	}
	c := mrb.constGetOpt(mrb.ModuleGet("Errno"), mrb.Intern(name))
	if c.Class() == nil {
		return nilValue, false
	}
	exc := mrb.newExc(c.Class(), strerror(int64(en))+" - "+detail)
	exc.exc().errno, exc.exc().hasErrno = int64(en), true
	return mrb.ExcRaise(exc.Value()), true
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
	return mrb.excBacktrace(v.exc())
}

func (mrb *MrbState) SetExcBacktrace(v, bt Value) error {
	if v.Type() != MrbTTException {
		return ETypeError("exception expected")
	}
	e := v.exc()
	mrb.excBacktrace(e) // backtrace_locations keeps the raised frames
	e.backtrace = bt
	mrb.wb(&e.RBasic, bt)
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
	e := mrb.rubyError(mrb.exc)
	mrb.exc = nil
	return e
}

// Exc returns the pending exception (nil Value when none).
func (mrb *MrbState) Exc() Value { return objValue(mrb.exc) }

// ClearExc drops the pending exception.
func (mrb *MrbState) ClearExc() { mrb.exc = nil }

func (mrb *MrbState) frozenErr(v Value) error {
	var repr string
	if mrb.inFrozenInspect {
		repr = "..."
	} else {
		mrb.inFrozenInspect = true
		defer func() { mrb.inFrozenInspect = false }()
		repr = mrb.inspectString(v)
	}
	exc := mrb.newExc(mrb.frozenError, fmt.Sprintf("can't modify frozen %s: %s", mrb.ClassName(mrb.ObjClass(v)), repr))
	_ = mrb.IVSet(exc, mrb.Intern("@receiver"), v)
	return mrb.rubyError(exc.basic())
}

// keyErr is the KeyError for a missing key of recv, with #receiver and #key.
func (mrb *MrbState) keyErr(recv, key Value) error {
	exc := mrb.newExc(mrb.keyError, "key not found: "+mrb.inspectString(key))
	_ = mrb.IVSet(exc, mrb.Intern("@receiver"), recv)
	_ = mrb.IVSet(exc, mrb.Intern("@key"), key)
	return mrb.rubyError(exc.basic())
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

func (mrb *MrbState) captureRawBacktrace() []rawBacktraceFrame {
	c := mrb.c
	if c == nil {
		return nil
	}
	items := mrb.sourceItems()
	frames := make([]rawBacktraceFrame, 0, len(items))
	for _, it := range items {
		if !it.vm {
			af := it.src
			frames = append(frames, rawBacktraceFrame{aot: &af})
			continue
		}
		ci := c.cis[it.ci]
		if ci.proc == nil || ci.proc.irep == nil {
			continue
		}
		ir := ci.proc.irep
		pc := ci.pc - 1
		if cd := mrb.irepCode(ir); cd != nil {
			pc = cd.byteAddr(pc)
		}
		pc = max(pc, 0)
		frames = append(frames, rawBacktraceFrame{
			ir:  ir,
			pc:  int32(pc),
			mid: ci.mid,
		})
	}
	return frames
}

func formatBacktraceLine(file string, line int, label string) string {
	if file == "" {
		file = "-"
	}
	var buf [128]byte
	b := buf[:0]
	b = append(b, file...)
	b = append(b, ':')
	b = strconv.AppendInt(b, int64(line), 10)
	if label != "" {
		b = append(b, ":in '"...)
		b = append(b, label...)
		b = append(b, '\'')
	}
	return string(b)
}

func internalFrame(f rubySourceFrame) bool { return strings.HasPrefix(f.file, "<internal:") }

// hideInternalFrames shows the frames of a library's own Ruby code
// (<internal:socket.rb>) as MRI shows a method written in C: the method
// called, once, at the line that calls it.
func hideInternalFrames(frames []rubySourceFrame) []rubySourceFrame {
	if !slices.ContainsFunc(frames, internalFrame) {
		return frames
	}
	out := frames[:0:0]
	for i, f := range frames {
		if internalFrame(f) && i+1 < len(frames) {
			if internalFrame(frames[i+1]) {
				continue
			}
			f.file, f.line = frames[i+1].file, frames[i+1].line
		}
		out = append(out, f)
	}
	return out
}

func (mrb *MrbState) excBacktrace(e *RException) Value {
	if e.backtrace.IsNil() && len(e.rawBT) > 0 {
		frames := make([]rubySourceFrame, len(e.rawBT))
		for i, f := range e.rawBT {
			var file, label string
			var line int
			if f.ir != nil {
				file = f.ir.Filename(int(f.pc))
				line = f.ir.Line(int(f.pc))
				if f.mid != 0 {
					label = mrb.Name(f.mid)
				}
			} else if f.aot != nil {
				file = f.aot.file
				line = f.aot.line
				label = f.aot.label
			}
			frames[i] = rubySourceFrame{file: file, line: line, label: label}
		}
		frames = hideInternalFrames(frames)
		vals := make([]Value, len(frames))
		for i, f := range frames {
			vals[i] = mrb.StrNew(formatBacktraceLine(f.file, f.line, f.label))
		}
		e.backtrace = mrb.AryNewFrom(vals)
		e.rawBT, e.btFrames, e.locations = nil, frames, nilValue
		mrb.wb(&e.RBasic, e.backtrace)
	}
	return e.backtrace
}

// excBacktraceLocations is Exception#backtrace_locations: the raised
// backtrace as Thread::Backtrace::Locations, nil when the exception was not
// raised with one (new, or raise's third argument), as MRI's.
func (mrb *MrbState) excBacktraceLocations(e *RException) Value {
	if !e.locations.IsNil() {
		return e.locations
	}
	mrb.excBacktrace(e)
	if e.btFrames == nil {
		return nilValue
	}
	out := make([]Value, len(e.btFrames))
	for i, f := range e.btFrames {
		out[i] = mrb.newBacktraceLocation(f)
	}
	e.locations = mrb.aryValue(out)
	mrb.wb(&e.RBasic, e.locations)
	return e.locations
}

// backtraceOf builds a backtrace of the current frames, innermost first.
func (mrb *MrbState) backtrace() []string {
	var lines []string
	mrb.walkSourceFrames(mrb.c.ci, func(f rubySourceFrame) bool {
		lines = append(lines, formatBacktraceLine(f.file, f.line, f.label))
		return true
	})
	return lines
}

// rescueMatch is the test of a rescue clause: mod === exc, which only a ===
// written in Ruby makes different from kind_of?.
func (mrb *MrbState) rescueMatch(exc, mod Value) (bool, error) {
	c := mod.Class()
	if c == nil {
		return false, mrb.errorf(mrb.typeError, "class or module required for rescue clause")
	}
	if mrb.AotIsUnwindValue(exc) {
		return false, nil // a compiled break or return is never rescued
	}
	if m, _ := mrb.FindMethod(mrb.ClassOf(mod), mrb.sym.eqq); m.rubyCode() {
		v, err := mrb.FuncallArgv(mod, mrb.sym.eqq, []Value{exc}, nil)
		return v.Truthy(), err
	}
	return mrb.IsKindOf(exc, c), nil
}

func (mrb *MrbState) scriptErrorClass() *RClass { return mrb.scriptError }

func (mrb *MrbState) noMethodErr(recv Value, mid MrbSym) error {
	return mrb.noMethodErrArgs(recv, mid, nil)
}

// noMethodErrArgs is the NoMethodError of calling mid on recv with args:
// with #name, #receiver and #args set, as mrblib's NameError and
// NoMethodError keep them (@name, @receiver, @args).
func (mrb *MrbState) noMethodErrArgs(recv Value, mid MrbSym, args []Value) error {
	exc := mrb.newExc(mrb.noMethodError, fmt.Sprintf("undefined method '%s' for %s", mrb.Name(mid), mrb.describeForError(recv)))
	_ = mrb.IVSet(exc, mrb.Intern("@name"), SymbolValue(mid))
	_ = mrb.IVSet(exc, mrb.Intern("@receiver"), recv)
	_ = mrb.IVSet(exc, mrb.Intern("@args"), mrb.AryNewFrom(args))
	return mrb.rubyError(exc.basic())
}

// vcallErr is the NameError of the running bytecode frame's call to mid when
// that is one written as a variable, `mid` (the code generator's OP_SSEND of
// no arguments; `mid()` is an OP_SSEND0), and otherwise nil.
func (mrb *MrbState) vcallErr(recv Value, mid MrbSym) error {
	c := mrb.c
	i := c.ci - 1
	// `super` in a Ruby method_missing: the call it stands for
	for i > 0 && c.cis[i].mid == mrb.sym.methodMissing {
		i--
	}
	if i < 0 {
		return nil
	}
	ci := c.cis[i]
	if ci.proc == nil || ci.proc.irep == nil || !c.stack[ci.base].Identical(recv) {
		return nil
	}
	ir := ci.proc.irep
	cd := mrb.irepCode(ir)
	if cd == nil || ci.pc < 1 {
		return nil
	}
	in := Decode(ir.Iseq, cd.byteAddr(ci.pc-1))
	if in.Invalid || in.Op != OpSSEND || in.C != 0 || int(in.B) >= len(ir.Syms) || ir.Syms[in.B] != mid {
		return nil
	}
	return mrb.undefinedLocalErr(recv, mid)
}

// vcallSite is the call a compiled `mid` (AotVcall) handed to a
// method_missing written in Ruby, whose super raises the NameError of one.
type vcallSite struct {
	recv Value
	mid  MrbSym
}

// aotVcallErr is vcallErr for a compiled call that runs a method_missing.
func (mrb *MrbState) aotVcallErr(recv Value, mid MrbSym) error {
	if st := mrb.aot; st != nil && st.vcall.mid == mid && mid != 0 && st.vcall.recv.Identical(recv) {
		return mrb.undefinedLocalErr(recv, mid)
	}
	return nil
}

// undefinedLocalErr is the NameError of a variable-like call of mid.
func (mrb *MrbState) undefinedLocalErr(recv Value, mid MrbSym) error {
	exc := mrb.newExc(mrb.nameError, "undefined local variable or method '"+mrb.Name(mid)+"' for "+mrb.describeForError(recv))
	_ = mrb.IVSet(exc, mrb.Intern("@name"), SymbolValue(mid))
	_ = mrb.IVSet(exc, mrb.Intern("@receiver"), recv)
	return mrb.rubyError(exc.basic())
}

// noSuperErr is the NoMethodError of a super in mid that finds no method.
func (mrb *MrbState) noSuperErr(recv Value, mid MrbSym, args []Value) error {
	err := mrb.noMethodErrArgs(recv, mid, args)
	(*RException)(unsafe.Pointer(mrb.errExc(err))).mesg = mrb.StrNew("super: no superclass method '" + mrb.Name(mid) + "' for " + mrb.describeForError(recv))
	return err
}

// visibilityErr is the NoMethodError of calling recv's private or protected
// method mid from outside.
func (mrb *MrbState) visibilityErr(recv Value, mid MrbSym, vis uint8, args []Value) error {
	what := "private"
	if vis == VisProtected {
		what = "protected"
	}
	err := mrb.noMethodErrArgs(recv, mid, args)
	(*RException)(unsafe.Pointer(mrb.errExc(err))).mesg = mrb.StrNew(what + " method '" + mrb.Name(mid) + "' called for " + mrb.describeForError(recv))
	return err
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
		return "main"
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
