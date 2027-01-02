package io

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unicode/utf8"
	"unsafe"

	rt "github.com/oruby/oruby/rt"
)

func unsafeBytes(p *byte, n int) []byte { return unsafe.Slice(p, n) }

// ioInitCopy is IO#initialize_copy(orig): self is the new copy, so the
// descriptor to duplicate is orig's
func ioInitCopy(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	src := self
	if mrb.GetArgsCount() > 0 {
		src = mrb.GetArgsFirst()
	}
	if isClosed(mrb, src) {
		return RaiseIOError(mrb, "closed stream")
	}
	if err := wbufFlush(mrb, src); err != nil { // MRI's dup flushes
		return mrb.RaiseError(mapWriteErr(err))
	}
	if f, ok := mrb.Data(src).(*os.File); ok {
		f2, err := platformDup(f)
		if err != nil {
			return mrb.SysFail(err)
		}
		mrb.DataSetInterface(self, f2)
		// a dup is closed on exec and closes its descriptor, whatever the
		// original says (MRI)
		_ = mrb.IVSet(self, mrb.Intern("@autoclose"), rt.True)
		_ = setCloseOnExec(f2, true)
		rbufSet(mrb, self, nil)
		return self
	}

	return mrb.EArgumentError().Raise("IO stream is not a file and does not support cloning")
}

func valueToS(mrb *rt.MrbState, v rt.Value) (rt.Value, error) {
	if v.Type() == rt.MrbTTString {
		return v, nil
	}

	sv, err := rt.FuncallWithBlock(mrb, v, "to_s")
	if err != nil {
		return mrb.NilValue(), err
	}
	if sv.Type() == rt.MrbTTString {
		return sv, nil
	}
	return mrb.StrNew(mrb.String(sv)), nil
}

// closedCheck is MRI's rb_io_check_closed
// closedCheck: self must be open. What its write buffer holds goes out
// first: every operation on an IO but a write is a flush point, as in MRI
// (reads, seeks, pos, stat, fileno, ...).
func closedCheck(mrb *rt.MrbState, self rt.Value) error {
	if err := openCheck(mrb, self); err != nil {
		return err
	}
	if err := wbufFlush(mrb, self); err != nil {
		return mapWriteErr(err)
	}
	return nil
}

// openCheck: self must be open (write and syswrite: no flush, as in MRI)
func openCheck(mrb *rt.MrbState, self rt.Value) error {
	if isClosed(mrb, self) {
		// IO.allocate: nothing was ever opened
		if v := mrb.GetIV(self, "@closed"); v.IsNil() || !v.Bool() {
			return rt.EError("IOError", "uninitialized stream")
		}
		return rt.EError("IOError", "closed stream")
	}
	return nil
}

func ioSetAutosclose(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	arg := mrb.GetArgsFirst()
	_ = mrb.IVSet(self, mrb.Intern("@autoclose"), rt.Bool(arg.Bool()))
	keepOpen(mrb.Data(self), !arg.Bool())
	return arg
}

func ioIsAutoclose(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	return rt.Bool(autoclose(mrb, self))
}

// InitAutoclose keeps the autoclose: option of IO.new and File.new: without it
// the close of an IO made of someone else's descriptor closes theirs
func InitAutoclose(mrb *rt.MrbState, self rt.Value, opt rt.Value) {
	if !opt.IsHash() {
		return
	}
	if v := mrb.HashFetch(opt, mrb.SymbolValue(mrb.Intern("autoclose")), rt.True); !v.Bool() {
		_ = mrb.IVSet(self, mrb.Intern("@autoclose"), rt.False)
		keepOpen(mrb.Data(self), true)
	}
}

func autoclose(mrb *rt.MrbState, self rt.Value) bool {
	sym := mrb.Intern("@autoclose")
	return !mrb.IVDefined(self, sym) || mrb.IVGet(self, sym).Bool()
}

func ioBinmode(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	if rt.Pure {
		SetTextMode(mrb, self, 0)
		rt.SetIV(mrb, self, "@binmode", rt.True)
		if enc := mrb.EncodingClass(); !enc.IsNil() {
			rt.SetIV(mrb, self, "@external_encoding", rt.ConstGet(mrb, enc, mrb.Intern("BINARY")))
		}
	}
	return self
}

// readStr makes a String of text read from self. On pure it gets the
// stream's external encoding here (with cgo, core_ext's Ruby does that).
func readStr(mrb *rt.MrbState, self rt.Value, text string) rt.Value {
	v := mrb.StrNew(text)
	if rt.Pure {
		if ext := mrb.GetIV(self, "@external_encoding"); !ext.IsNil() {
			rt.Funcall(mrb, v, "force_encoding", ext)
		}
	}
	return v
}

// readCharOf is readChar, a byte at a time from a binary stream on pure.
func readCharOf(mrb *rt.MrbState, self rt.Value, sr *streamReader) ([]byte, bool, error) {
	if rt.Pure {
		if ext := mrb.GetIV(self, "@external_encoding"); !ext.IsNil() && mrb.String(mrb.Call(ext, "to_s")) == "ASCII-8BIT" {
			b, err := sr.ReadByte()
			return []byte{b}, true, err
		}
	}
	return readChar(sr)
}

func ioIsBinbode(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if rt.Pure {
		if err := closedCheck(mrb, self); err != nil {
			return mrb.RaiseError(err)
		}
		if TextMode {
			return rt.Bool(textModeSet(mrb, self) == 0)
		}
		return rt.Bool(mrb.GetIV(self, "@binmode").Bool() ||
			mrb.ClassDefined("BasicSocket") && mrb.ObjIsKindOf(self, mrb.ClassGet("BasicSocket")))
	}
	return rt.True
}

func ioExternalEncoding(mrb *rt.MrbState, self rt.Value) rt.Value {
	v := mrb.GetIV(self, "@external_encoding")
	if !v.IsNil() {
		return v
	}
	encMod := mrb.EncodingClass()
	if !encMod.IsNil() && mrb.RespondTo(encMod.Value(), mrb.Intern("default_external")) {
		defExt, err := rt.Funcall(mrb, encMod.Value(), "default_external")
		if err == nil && !defExt.IsNil() {
			return defExt
		}
	}
	return mrb.NilValue()
}

func ioInternalEncoding(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.GetIV(self, "@internal_encoding")
}

// ioSetReadEncoding configures the pure IO read path from Encoding objects
// or names, including a single external:internal specification.
func ioSetReadEncoding(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	ext, internal := mrb.GetArgs2()
	if internal.IsHash() && !mrb.KeywordArgs().IsNil() {
		internal = rt.Nil
	}
	if ext.IsString() && internal.IsNil() {
		if name, target, ok := strings.Cut(ext.String(), ":"); ok {
			ext = mrb.StrNew(name)
			internal = mrb.StrNew(target)
		}
	}
	enc := mrb.EncodingClass()
	resolve := func(value rt.Value) (rt.Value, error) {
		if value.IsNil() || mrb.ObjIsKindOf(value, enc) {
			return value, nil
		}
		return rt.Funcall(mrb, enc.Value(), "find", value)
	}
	ext, err := resolve(ext)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if internal.IsString() && internal.String() == "-" {
		internal = rt.Nil
	} else {
		internal, err = resolve(internal)
		if err != nil {
			return mrb.RaiseError(err)
		}
	}
	rt.SetIV(mrb, self, "@external_encoding", ext)
	rt.SetIV(mrb, self, "@internal_encoding", internal)
	return self
}

func isClosed(mrb *rt.MrbState, self rt.Value) bool {
	v := mrb.IVGet(self, ioSymsOf(mrb).closed)
	if !v.IsNil() && v.Bool() {
		return true
	}
	f := mrb.Data(self)
	if f == nil {
		return true
	}
	if file, ok := f.(*os.File); ok {
		if RawFd(file) < 0 {
			return true
		}
	}
	return false
}

// kept keeps the files of the IOs with autoclose = false: Go closes an
// os.File it collects, and the descriptor must stay open
var (
	keptMu sync.Mutex
	kept   = map[*os.File]struct{}{}
)

func keepOpen(data interface{}, on bool) {
	f, ok := data.(*os.File)
	if !ok || f == nil {
		return
	}
	keptMu.Lock()
	defer keptMu.Unlock()
	if on {
		kept[f] = struct{}{}
	} else {
		delete(kept, f)
	}
}

func ioClose(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if isClosed(mrb, self) {
		return mrb.NilValue()
	}
	// what the write buffer holds goes out first; a failure (EPIPE) is
	// raised once the IO is closed, as MRI's rb_io_close does
	if ferr := wbufFlush(mrb, self); ferr != nil {
		wbufDiscard(mrb, self)
		ioCloseNow(mrb, self)
		return mrb.RaiseError(mapWriteErr(ferr))
	}
	return ioCloseNow(mrb, self)
}

func ioCloseNow(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	// a frozen IO can be closed (MRI): the closed mark is state, not content
	if rt.IsFrozen(self) {
		rt.SetFrozen(self, false)
		mrb.SetIV(self, "@closed", mrb.TrueValue())
		rt.SetFrozen(self, true)
	} else {
		mrb.SetIV(self, "@closed", mrb.TrueValue())
	}
	rbufSet(mrb, self, nil)
	f := mrb.Data(self)
	if !autoclose(mrb, self) {
		keepOpen(f, true)
		return mrb.NilValue()
	}
	if closer, ok := f.(io.Closer); ok {
		var ci *CloseInterrupted
		if errors.As(closeIOStream(closer), &ci) {
			return mrb.RaiseError(ci.Err)
		}
	}
	return mrb.NilValue()
}

// CloseInterrupted is a stream's Close error when an exception (Err: from
// Thread#raise, a Timeout, a signal handler) ended its wait for the child of
// an IO.popen. The stream is closed; IO#close raises Err.
type CloseInterrupted struct{ Err error }

func (e *CloseInterrupted) Error() string { return e.Err.Error() }

func ioSetCloseOnExec(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	arg := mrb.GetArgsFirst()
	f, err := getFile(mrb, self)
	if err != nil {
		return arg
	}
	if err := setCloseOnExec(f, arg.Bool()); err != nil {
		return mrb.SysFail(err)
	}
	return arg
}

func ioIsCloseOnExec(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	f, err := getFile(mrb, self)
	if err != nil {
		return rt.True
	}
	on, err := closeOnExec(f)
	if err != nil {
		return mrb.SysFail(err)
	}
	return rt.Bool(on)
}

func ioIsClosed(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return rt.Bool(isClosed(mrb, self))
}

func raiseRead(mrb *rt.MrbState, err error) rt.MrbValue {
	if errors.Is(err, io.EOF) {
		return RaiseEOF(mrb)
	}
	return mrb.RaiseError(mapReadErr(err))
}

// yieldOne calls block with v; the error is what it raised, or on pure its
// break.
func yieldOne(mrb *rt.MrbState, block rt.Value, v rt.MrbValue) error {
	if rt.Pure {
		_, err := rt.Yield1(mrb, block, v)
		return err
	}
	mrb.Yield(block, v.Value())
	if rt.HasExc(mrb) {
		return mrb.Err()
	}
	return nil
}

func ioEachByte(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	block := mrb.GetArgsBlock()
	if block.IsNil() {
		return enumFor(mrb, self, "each_byte")
	}
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	sr.text = textModeSet(mrb, self).bytes()
	for {
		b, err := sr.ReadByte()
		if errors.Is(err, io.EOF) {
			return self
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		if err := yieldOne(mrb, block.Value(), rt.Int(int(b))); err != nil {
			return mrb.RaiseError(err)
		}
	}
}

// enumFor: an Enumerator over each_x with no size (an IO has none)
func enumFor(mrb *rt.MrbState, self rt.Value, meth string) rt.MrbValue {
	v, err := rt.Funcall(mrb, mrb.ModuleGet("Kernel").Value(), "__oruby_io_enum", self, mrb.SymbolValue(mrb.Intern(meth)))
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

// readChar reads one UTF-8 character; an invalid or cut short sequence is
// its first byte (ok false)
func readChar(sr *streamReader) ([]byte, bool, error) {
	b0, err := sr.ReadByte()
	if err != nil {
		return nil, false, err
	}
	need := 1
	switch {
	case b0 >= 0xF0 && b0 < 0xF8:
		need = 4
	case b0 >= 0xE0:
		need = 3
	case b0 >= 0xC2:
		need = 2
	}
	if b0 >= 0xF8 {
		need = 1
	}
	if need == 1 {
		return []byte{b0}, b0 < 0x80, nil
	}
	rest, err := sr.ReadN(need - 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	c := append([]byte{b0}, rest...)
	if utf8.Valid(c) {
		return c, true, nil
	}
	rbufUnread(sr.mrb, sr.self, rest)
	return c[:1], false, nil
}

func ioEachChar(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	block := mrb.GetArgsBlock()
	if block.IsNil() {
		return enumFor(mrb, self, "each_char")
	}
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	for {
		c, _, err := readCharOf(mrb, self, sr)
		if errors.Is(err, io.EOF) {
			return self
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		if err := yieldOne(mrb, block.Value(), readStr(mrb, self, string(c))); err != nil {
			return mrb.RaiseError(err)
		}
	}
}

func ioEachCodepoint(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	block := mrb.GetArgsBlock()
	if block.IsNil() {
		return enumFor(mrb, self, "each_codepoint")
	}
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	binary := false
	if v, err := rt.Funcall(mrb, self, "binmode?"); err == nil {
		binary = v.Bool()
	}
	if rt.Pure { // its binmode? is always true
		ext := mrb.GetIV(self, "@external_encoding")
		binary = !ext.IsNil() && mrb.String(mrb.Call(ext, "to_s")) == "ASCII-8BIT"
	}
	for {
		var cp int
		if binary {
			b, err := sr.ReadByte()
			if errors.Is(err, io.EOF) {
				return self
			}
			if err != nil {
				return mrb.RaiseError(err)
			}
			cp = int(b)
		} else {
			c, ok, err := readChar(sr)
			if errors.Is(err, io.EOF) {
				return self
			}
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !ok && c[0] >= 0x80 {
				return mrb.Raise(mrb.EArgumentError(), "invalid byte sequence in UTF-8")
			}
			cp = int(c[0])
			if len(c) > 1 {
				r, _ := utf8.DecodeRune(c)
				cp = int(r)
			}
		}
		if err := yieldOne(mrb, block.Value(), rt.Int(cp)); err != nil {
			return mrb.RaiseError(err)
		}
	}
}

func ioIsEof(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	eof, err := sr.AtEOF()
	if err != nil {
		return mrb.RaiseError(err)
	}
	return rt.Bool(eof)
}

func ioFileno(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	f, err := getFile(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}

	return rt.Int(Fileno(f))
}

func ioIsTty(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	f, err := getFile(mrb, self)
	if err != nil {
		return mrb.FalseValue()
	}
	return rt.Bool(platformIsatty(f))
}

func ioFlush(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	return self
}

func getFile(mrb *rt.MrbState, self rt.Value) (*os.File, error) {
	if f, ok := mrb.Data(self).(*os.File); ok {
		return f, nil
	}
	if rt.Pure {
		// IO.popen's: the pipe it reads, else the one it writes
		if p, ok := mrb.Data(self).(interface {
			ReadFile() *os.File
			WriteFile() *os.File
		}); ok {
			if f := p.ReadFile(); f != nil {
				return f, nil
			}
			if f := p.WriteFile(); f != nil {
				return f, nil
			}
		}
	}
	return nil, rt.EError("IOError", "IO stream is not a file")
}

func ioFsync(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	f, err := getFile(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}

	_ = f.Sync()
	return rt.Int(0)
}

func ioGetbyte(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	sr.text = textModeSet(mrb, self).bytes()
	b, err := sr.ReadByte()
	if errors.Is(err, io.EOF) {
		return mrb.NilValue()
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	return rt.Int(int(b))
}

func ioGetc(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	c, _, err := readCharOf(mrb, self, sr)
	if errors.Is(err, io.EOF) {
		return mrb.NilValue()
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	return readStr(mrb, self, string(c))
}

func setLastLine(mrb *rt.MrbState, self rt.Value, line string) rt.Value {
	v := readStr(mrb, self, line)
	mrb.GVSet(mrb.Intern("$_"), v)
	if rt.Pure {
		countLine(mrb, self)
		return v
	}

	lineno := mrb.Intern("@lineno")
	noV := mrb.IVGet(self, lineno)
	no := 0
	if !noV.IsNil() {
		no = int(noV.Int())
	}
	_ = mrb.IVSet(self, lineno, rt.MrbFixnumValue(no+1))

	return v
}

func setLineNo(mrb *rt.MrbState, self rt.Value, v int) {
	_ = mrb.IVSet(self, mrb.Intern("@lineno"), rt.Int(int(v)))
}

func ioGets(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	line, err := readLine(mrb, self, mrb.GetArgs(), mrb.KeywordArgs(), 0)
	if err != nil {
		mrb.SetGV("$_", mrb.NilValue())
		if errors.Is(err, io.EOF) {
			return mrb.NilValue()
		}
		return mrb.RaiseError(err)
	}

	return setLastLine(mrb, self, string(line))
}

// ioInspect is MRI's rb_io_inspect: #<Class:path> or #<Class:fd N>, and
// (closed)
func ioInspect(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	name := mrb.ClassName(mrb.ObjClass(self))
	what := ""
	if p := mrb.IVGet(self, mrb.Intern("@__oruby_path")); p.IsString() {
		what = mrb.String(p)
	} else if p := mrb.GetIV(self, "@path"); p.IsString() && mrb.ClassDefined("File") && mrb.ObjIsKindOf(self, mrb.ClassGet("File")) {
		// a File opened by path
		what = mrb.String(p)
	} else if f, ok := mrb.Data(self).(*os.File); ok && f != nil {
		switch f {
		case os.Stdin:
			what = "<STDIN>"
		case os.Stdout:
			what = "<STDOUT>"
		case os.Stderr:
			what = "<STDERR>"
		default:
			if fd := Fileno(f); fd >= 0 {
				what = fmt.Sprintf("fd %d", fd)
			}
		}
	} else if rt.Pure {
		if f, err := getFile(mrb, self); err == nil && !isClosed(mrb, self) {
			what = fmt.Sprintf("fd %d", RawFd(f))
		}
	}
	if isClosed(mrb, self) {
		if what == "" {
			return mrb.StrNew(fmt.Sprintf("#<%s:(closed)>", name))
		}
		return mrb.StrNew(fmt.Sprintf("#<%s:%s (closed)>", name, what))
	}
	return mrb.StrNew(fmt.Sprintf("#<%s:%s>", name, what))
}

func ioLineno(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if rt.Pure {
		if err := readableCheck(mrb, self); err != nil {
			return mrb.RaiseError(err)
		}
		if mrb.IVGet(self, mrb.Intern("@lineno")).IsNil() {
			return rt.Int(0)
		}
	}
	return mrb.IVGet(self, mrb.Intern("@lineno"))
}

func ioSetLineno(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if rt.Pure {
		if err := readableCheck(mrb, self); err != nil {
			return mrb.RaiseError(err)
		}
		n, err := offArg(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if n != int64(int32(n)) {
			return mrb.RaiseError(rt.ERangeError("integer %d too big to convert to 'int'", n))
		}
		setLineNo(mrb, self, int(n))
		return rt.Int(int(n))
	}
	no := int(mrb.GetArgsFirst().Int())
	setLineNo(mrb, self, no)
	return rt.Int(no)
}

func ioPid(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.NilValue()
}

// offArg is an off_t argument: Integer or #to_int, RangeError past int64
func offArg(mrb *rt.MrbState, v rt.Value) (int64, error) {
	if v.Type() == rt.MrbTTFloat {
		f := v.Float64()
		if f >= math.MaxInt64 || f < math.MinInt64 {
			return 0, rt.ERangeError("float %v out of range of off_t", f)
		}
		return int64(f), nil
	}
	if !v.IsInteger() && v.Type() != rt.MrbTTBigInt {
		r, err := rt.Funcall(mrb, mrb.ModuleGet("Kernel").Value(), "__to_int", v)
		if err != nil {
			return 0, err
		}
		v = r
	}
	n, err := mrb.AsInt64(v)
	if err != nil {
		return 0, rt.ERangeError("bignum too big to convert into 'long long'")
	}
	return n, nil
}

func ioPos(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	s, ok := mrb.Data(self).(io.Seeker)
	if !ok {
		return RaiseIOError(mrb, "stream cannot tell position")
	}
	pos, err := s.Seek(0, io.SeekCurrent)
	if err != nil {
		return mrb.SysFail(err)
	}
	pos -= int64(rbufLen(mrb, self))
	if pos < 0 {
		pos = 0
	}
	return rt.Int64(pos)
}

func ioSetPos(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	pos, err := offArg(mrb, mrb.GetArgsFirst())
	if err != nil {
		return mrb.RaiseError(err)
	}
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	s, ok := mrb.Data(self).(io.Seeker)
	if !ok {
		return RaiseIOError(mrb, "stream cannot tell position")
	}
	rbufSet(mrb, self, nil)
	if _, err := s.Seek(pos, io.SeekStart); err != nil {
		return mrb.SysFail(err)
	}
	return rt.Int64(pos)
}

// ioPread is IO#pread(maxlen, offset[, outbuf]): one positioned read, the
// file position and the buffer left alone
func ioPread(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	maxlen, err := offArg(mrb, args.Item(0))
	if err != nil {
		return mrb.RaiseError(err)
	}
	offset, err := offArg(mrb, args.Item(1))
	if err != nil {
		return mrb.RaiseError(err)
	}
	outbuf := args.Item(2)
	if !outbuf.IsNil() {
		if outbuf, err = bufArg(mrb, outbuf); err != nil {
			return mrb.RaiseError(err)
		}
	}
	if maxlen < 0 {
		return mrb.RaiseError(rt.EArgumentError("negative length %d given", maxlen))
	}
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	if !rubyReadable(mrb, self) {
		return RaiseIOError(mrb, "not opened for reading")
	}
	if maxlen == 0 {
		if outbuf.IsString() {
			mrb.StrResize(outbuf, 0)
			return outbuf
		}
		return binaryStringValue(mrb, nil)
	}
	if offset < 0 {
		return mrb.SysFail(syscall.EINVAL)
	}
	r, ok := mrb.Data(self).(io.ReaderAt)
	if !ok {
		return RaiseIOError(mrb, "not opened for reading")
	}
	buf := make([]byte, maxlen)
	n, err := r.ReadAt(buf, offset)
	if n == 0 {
		if outbuf.IsString() {
			mrb.StrResize(outbuf, 0)
		}
		if err == nil || errors.Is(err, io.EOF) {
			return RaiseEOF(mrb)
		}
		return mrb.RaiseError(mapReadErr(err))
	}
	if outbuf.IsString() {
		mrb.StrResize(outbuf, 0)
		mrb.StrCatBytes(outbuf, buf[:n])
		return outbuf
	}
	return binaryStringValue(mrb, buf[:n])
}

// strArg is a String argument: String or #to_str
func strArg(mrb *rt.MrbState, v rt.Value) (rt.Value, error) {
	if v.IsString() {
		return v, nil
	}
	return rt.Funcall(mrb, mrb.ModuleGet("Kernel").Value(), "__implicit", v, mrb.ClassGet("String"))
}

// ioPwrite is IO#pwrite(string, offset)
func ioPwrite(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	str, off := mrb.GetArgs2()
	offset, err := offArg(mrb, off)
	if err != nil {
		return mrb.RaiseError(err)
	}
	s, err := valueToS(mrb, str)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	if offset < 0 {
		return mrb.SysFail(syscall.EINVAL)
	}
	w, ok := mrb.Data(self).(io.WriterAt)
	if !ok {
		return RaiseIOError(mrb, "not opened for writing")
	}
	n, err := w.WriteAt(s.Bytes(), offset)
	if err != nil {
		return mrb.RaiseError(mapWriteErr(err))
	}
	return rt.Int(n)
}

func binaryStringValue(mrb *rt.MrbState, buf []byte) rt.Value {
	v := mrb.BytesValue(buf)
	if mrb.RespondTo(v, mrb.Intern("force_encoding")) {
		modEnc := mrb.EncodingClass()
		if !modEnc.IsNil() && rt.ConstDefined(mrb, modEnc, mrb.Intern("BINARY")) {
			binEnc := rt.ConstGet(mrb, modEnc, mrb.Intern("BINARY"))
			rt.Funcall(mrb, v, "force_encoding", binEnc)
		} else {
			rt.Funcall(mrb, v, "force_encoding", mrb.StringValue("ASCII-8BIT"))
		}
	}
	return v
}

// lengthArg: a read length, Integer or #to_int, not negative
func lengthArg(mrb *rt.MrbState, l rt.Value) (int64, error) {
	if !l.IsInteger() {
		r, err := rt.Funcall(mrb, mrb.ModuleGet("Kernel").Value(), "__implicit", l, mrb.ClassGet("Integer"))
		if err != nil {
			return 0, err
		}
		l = r
	}
	n := l.Int64()
	if n < 0 {
		return 0, rt.EArgumentError("negative length %d given", n)
	}
	return n, nil
}

// bufArg: an output buffer, String or #to_str, not frozen
func bufArg(mrb *rt.MrbState, outbuf rt.Value) (rt.Value, error) {
	if outbuf.IsNil() {
		return outbuf, nil
	}
	b, err := strArg(mrb, outbuf)
	if err != nil {
		return rt.Nil, err
	}
	if err := mrb.CheckFrozen(b); err != nil {
		return rt.Nil, err
	}
	return b, nil
}

func ioRead(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	l, outbuf := mrb.GetArgs2()
	var length int64
	var err error
	if !l.IsNil() {
		if length, err = lengthArg(mrb, l); err != nil {
			return mrb.RaiseError(err)
		}
	}
	if outbuf, err = bufArg(mrb, outbuf); err != nil {
		return mrb.RaiseError(err)
	}
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}

	if !l.IsNil() && length == 0 {
		if outbuf.IsString() {
			mrb.StrResize(outbuf, 0)
			return outbuf
		}
		return binaryStringValue(mrb, nil)
	}

	internal := rt.Nil
	if rt.Pure && l.IsNil() {
		internal = ioInternalEncoding(mrb, self).Value()
	}

	if scheduler := mrb.FiberScheduler(); !scheduler.IsNil() {
		if _, file := mrb.Data(self).(*os.File); file &&
			mrb.RespondTo(scheduler, mrb.Intern("io_read")) && mrb.RespondTo(self, mrb.Intern("__oruby_read_scheduled")) {
			pending := rbufView(mrb, self)
			if l.IsNil() || int64(len(pending)) < length {
				request := mrb.NilValue()
				if !l.IsNil() {
					request = mrb.Int64Value(length)
				}
				prefix := binaryStringValue(mrb, pending)
				rbufTake(mrb, self, len(pending))
				buffer := outbuf
				if !internal.IsNil() {
					buffer = rt.Nil
				}
				value, err := rt.Funcall(mrb, self, "__oruby_read_scheduled", scheduler, request, buffer, prefix)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if l.IsNil() && value.IsString() && sr.text.on {
					text := sr.text.all(append([]byte(nil), value.Bytes()...))
					mrb.StrResize(value, 0)
					mrb.StrCatBytes(value, text)
				}
				if !internal.IsNil() && value.IsString() {
					return ioReadTranscoded(mrb, self, value.Bytes(), outbuf, internal)
				}
				return value
			}
		}
	}

	var buf []byte
	if l.IsNil() {
		buf, err = sr.ReadAll()
	} else {
		sr.text = newlines{} // the file's own bytes
		buf, err = sr.ReadN(int(length))
		if errors.Is(err, io.EOF) {
			buf, err = nil, nil
		}
	}
	if err != nil {
		return mrb.RaiseError(err)
	}

	if !l.IsNil() && len(buf) == 0 {
		if outbuf.IsString() {
			mrb.StrResize(outbuf, 0)
		}
		return mrb.NilValue()
	}
	if !internal.IsNil() {
		return ioReadTranscoded(mrb, self, buf, outbuf, internal)
	}
	if outbuf.IsString() {
		mrb.StrResize(outbuf, 0)
		mrb.StrCatBytes(outbuf, buf)
		// read(length, buf) keeps buf's encoding, as MRI's IO#read and
		// StringIO#read
		if l.IsNil() {
			if ext := ioExternalEncoding(mrb, self); !ext.IsNil() {
				rt.Funcall(mrb, outbuf, "force_encoding", ext)
			}
		}
		return outbuf
	}
	if !l.IsNil() {
		return binaryStringValue(mrb, buf)
	}
	ret := mrb.BytesValue(buf)
	if ext := ioExternalEncoding(mrb, self); !ext.IsNil() {
		rt.Funcall(mrb, ret, "force_encoding", ext)
	}
	return ret
}

// ioReadTranscoded decodes the complete byte stream before updating outbuf.
// Bounded reads bypass conversion because their length is measured in bytes.
func ioReadTranscoded(mrb *rt.MrbState, self rt.Value, buf []byte, outbuf, internal rt.Value) rt.MrbValue {
	text := mrb.BytesValue(buf)
	if external := ioExternalEncoding(mrb, self); !external.IsNil() {
		if _, err := rt.Funcall(mrb, text, "force_encoding", external); err != nil {
			return mrb.RaiseError(err)
		}
	}
	if _, err := rt.Funcall(mrb, text, "encode!", internal); err != nil {
		return mrb.RaiseError(err)
	}
	if outbuf.IsNil() {
		return text
	}
	mrb.StrResize(outbuf, 0)
	mrb.StrCatBytes(outbuf, text.Bytes())
	if _, err := rt.Funcall(mrb, outbuf, "force_encoding", internal); err != nil {
		return mrb.RaiseError(err)
	}
	return outbuf
}

func ioReadbyte(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	sr.text = textModeSet(mrb, self).bytes()
	b, err := sr.ReadByte()
	if err != nil {
		return raiseRead(mrb, err)
	}
	return rt.Int(int(b))
}

func ioReadchar(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	c, _, err := readCharOf(mrb, self, sr)
	if err != nil {
		return raiseRead(mrb, err)
	}
	return readStr(mrb, self, string(c))
}

func ioReadline(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	line, err := readLine(mrb, self, mrb.GetArgs(), mrb.KeywordArgs(), 0)
	if err != nil {
		mrb.SetGV("$_", mrb.NilValue())
		return raiseRead(mrb, err)
	}
	return setLastLine(mrb, self, string(line))
}

func ioReadlines(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if rt.Pure {
		return readlinesPure(mrb, self)
	}
	a := mrb.GetArgs()
	kwargs := mrb.KeywordArgs()
	lines := mrb.AryNewCapa(15)
	for {
		line, err := readLine(mrb, self, a, kwargs, 0)
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return mrb.RaiseError(err)
		}
		setLastLine(mrb, self, string(line))
		rt.AryPush(mrb, lines.Value(), readStr(mrb, self, string(line)))
	}
	return lines
}

// ioReadpartial is IO#readpartial(maxlen[, outbuf]): what is buffered, or
// what one read gives; it waits only while nothing is there
func ioReadpartial(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	l, outbuf := mrb.GetArgs2()
	length, err := lengthArg(mrb, l)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if outbuf, err = bufArg(mrb, outbuf); err != nil {
		return mrb.RaiseError(err)
	}
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if length == 0 {
		if outbuf.IsString() {
			mrb.StrResize(outbuf, 0)
			return outbuf
		}
		return binaryStringValue(mrb, nil)
	}
	buf, err := sr.Partial(int(length))
	if err != nil {
		if outbuf.IsString() {
			mrb.StrResize(outbuf, 0)
		}
		return raiseRead(mrb, err)
	}
	if outbuf.IsString() {
		mrb.StrResize(outbuf, 0)
		mrb.StrCatBytes(outbuf, buf)
		return outbuf
	}
	return binaryStringValue(mrb, buf)
}

// ioSysread is IO#sysread(maxlen[, outbuf]): one read of the descriptor,
// which buffered bytes would put out of order
func ioSysread(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	l, outbuf := mrb.GetArgs2()
	length, err := lengthArg(mrb, l)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if outbuf, err = bufArg(mrb, outbuf); err != nil {
		return mrb.RaiseError(err)
	}
	if length == 0 {
		if outbuf.IsString() {
			mrb.StrResize(outbuf, 0)
			return outbuf
		}
		return binaryStringValue(mrb, nil)
	}
	sr, err := ioReader(mrb, self)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if rbufLen(mrb, self) > 0 {
		return RaiseIOError(mrb, "sysread for buffered IO")
	}
	chunk := make([]byte, length)
	if textModeSet(mrb, self)&textFile != 0 {
		b, err := sr.partialText(int(length))
		if err != nil {
			if outbuf.IsString() {
				mrb.StrResize(outbuf, 0)
			}
			return raiseRead(mrb, err)
		}
		if outbuf.IsString() {
			mrb.StrResize(outbuf, 0)
			mrb.StrCatBytes(outbuf, b)
			return outbuf
		}
		return binaryStringValue(mrb, b)
	}
	n, err := interruptible(mrb, sr.r).Read(chunk)
	if n == 0 {
		if outbuf.IsString() {
			mrb.StrResize(outbuf, 0)
		}
		if err == nil || errors.Is(err, io.EOF) {
			return mrb.Raise(mrb.ExcGet("EOFError"), "end of file reached")
		}
		return mrb.RaiseError(mapReadErr(err))
	}
	if outbuf.IsString() {
		mrb.StrResize(outbuf, 0)
		mrb.StrCatBytes(outbuf, chunk[:n])
		return outbuf
	}
	return binaryStringValue(mrb, chunk[:n])
}

func ioRewind(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	setLineNo(mrb, self, 0)
	rbufSet(mrb, self, nil)
	if seeker, ok := mrb.Data(self).(io.Seeker); ok {
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return mrb.SysFail(err)
		}
	}
	return rt.Int(0)
}

// whenceArg: an Integer or :SET, :CUR, :END (and :DATA, :HOLE where the OS
// has them)
func whenceArg(mrb *rt.MrbState, v rt.Value) (int, error) {
	if v.IsNil() {
		return io.SeekStart, nil
	}
	if v.Type() == rt.MrbTTSymbol {
		switch mrb.SymName(v.Symbol()) {
		case "SET":
			return io.SeekStart, nil
		case "CUR":
			return io.SeekCurrent, nil
		case "END":
			return io.SeekEnd, nil
		case "DATA":
			return seekData, nil
		case "HOLE":
			return seekHole, nil
		}
		return 0, rt.EArgumentError("unknown whence: %s", mrb.SymName(v.Symbol()))
	}
	n, err := offArg(mrb, v)
	return int(n), err
}

func seekArgs(mrb *rt.MrbState) (int64, int, error) {
	args := mrb.GetArgs()
	offset, err := offArg(mrb, args.Item(0))
	if err != nil {
		return 0, 0, err
	}
	whence, err := whenceArg(mrb, args.Item(1))
	return offset, whence, err
}

func ioSeek(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	offset, whence, err := seekArgs(mrb)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	seeker, ok := mrb.Data(self).(io.Seeker)
	if !ok || seeker == nil {
		return RaiseIOError(mrb, "IO object does not support seek")
	}
	if whence == io.SeekCurrent {
		offset -= int64(rbufLen(mrb, self))
	}
	rbufSet(mrb, self, nil)
	if _, err := seeker.Seek(offset, whence); err != nil {
		return mrb.SysFail(err)
	}
	return rt.Int(0)
}

// ioSysseek: the descriptor's own seek; it returns the new offset
func ioSysseek(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	offset, whence, err := seekArgs(mrb)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	if rbufLen(mrb, self) > 0 {
		return RaiseIOError(mrb, "sysseek for buffered IO")
	}
	seeker, ok := mrb.Data(self).(io.Seeker)
	if !ok || seeker == nil {
		return RaiseIOError(mrb, "IO object does not support seek")
	}
	pos, err := seeker.Seek(offset, whence)
	if err != nil {
		return mrb.SysFail(err)
	}
	return rt.Int64(pos)
}

// FileStat is IO#stat of an open file; gem/io/file sets it to add what
// the platform's stat has beyond os.FileInfo (the file index on Windows)
var FileStat = func(f *os.File) (os.FileInfo, error) { return f.Stat() }

func ioStat(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := closedCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	f, ok := mrb.Data(self).(*os.File)
	if !ok {
		// a stream over a pipe (IO.popen): the pipe's
		if rf, isPipe := mrb.Data(self).(interface{ ReadFile() *os.File }); isPipe {
			f = rf.ReadFile()
			ok = f != nil
		}
	}
	if ok {
		stat, err := FileStat(f)
		if err != nil {
			return mrb.SysFail(err)
		}
		return mrb.Value(stat)
	}
	return mrb.EArgumentError().Raise("IO object does not support stat")
}

func ioToIo(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return self
}

// ioUngetbyte is IO#ungetbyte(byte | string | nil): the bytes go back in
// front of the buffer
func ioUngetbyte(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	arg := mrb.GetArgsFirst()
	if _, err := ioReader(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	var b []byte
	switch {
	case arg.IsNil():
		return mrb.NilValue()
	case arg.IsInteger() || arg.Type() == rt.MrbTTBigInt:
		n, err := rt.Funcall(mrb, arg, "&", 0xff)
		if err != nil {
			return mrb.RaiseError(err)
		}
		b = []byte{byte(n.Int())}
	default:
		s, err := strArg(mrb, arg)
		if err != nil {
			return mrb.RaiseError(err)
		}
		b = rubyBytesOf(s)
	}
	rbufUnread(mrb, self, b)
	return mrb.NilValue()
}

// ioUngetc is IO#ungetc(char | codepoint): the character goes back in front
// of the buffer
func ioUngetc(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	arg := mrb.GetArgsFirst()
	if _, err := ioReader(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	var b []byte
	switch {
	case arg.IsInteger():
		// the character in the stream's encoding (the Ruby side's, which
		// set_encoding changes)
		var enc rt.Value
		enc, err := rt.Funcall(mrb, self, "external_encoding")
		if err != nil || enc.IsNil() {
			enc = ioExternalEncoding(mrb, self)
		}
		ch, err := rt.Funcall(mrb, arg, "chr", enc)
		if err != nil {
			ch, err = rt.Funcall(mrb, arg, "chr")
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		b = rubyBytesOf(ch)
	case arg.Type() == rt.MrbTTBigInt:
		return mrb.Raise(mrb.ERangeError(), "bignum out of char range")
	default:
		s, err := strArg(mrb, arg)
		if err != nil {
			return mrb.RaiseError(err)
		}
		b = rubyBytesOf(s)
	}
	rbufUnread(mrb, self, b)
	return mrb.NilValue()
}

// ioWrite is IO#write(*objects): the read-ahead goes back first, so the
// bytes land where the program is
func ioWrite(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	if ioFrozen(self) {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
	}
	if err := openCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	w, ok := mrb.Data(self).(io.Writer)
	if !ok || w == nil {
		return RaiseIOError(mrb, "not opened for writing")
	}
	conv := convNone
	var text textBits
	if rt.Pure {
		text = textModeSet(mrb, self)
	} else {
		conv = writeConvOf(mrb, self)
	}
	total, added := 0, 0
	var singlePart [1][]byte
	parts := singlePart[:0]
	if args.Len() > 1 {
		parts = make([][]byte, 0, args.Len())
	}
	for i := 0; i < args.Len(); i++ {
		s, err := valueToS(mrb, args.Item(i))
		if err != nil {
			return mrb.RaiseError(err)
		}
		var b []byte
		switch {
		case conv == convCRLF && !rt.StrEncoded(s):
			// Windows text mode alone, a UTF-8 string: "\n" is "\r\n"
			b = crlfBytes(rubyBytesView(s))
		case conv != convNone:
			if s, err = rt.Funcall(mrb, self, "__oruby_write_conv", s); err != nil {
				return mrb.RaiseError(err)
			}
			fallthrough
		default:
			// a view: the buffer copies it now; a direct write copies first
			b = rubyBytesView(s)
			if text&textFile != 0 && text&textWriteLF == 0 {
				n := len(b)
				b = crlfBytes(b)
				added += len(b) - n
			}
		}
		total += len(b)
		parts = append(parts, b)
	}
	if total == 0 {
		return rt.Int(0)
	}
	// a descriptor not open for writing fails with EBADF: IOError
	rbufDrop(mrb, self)
	if wbufBuffered(mrb, self, w) {
		n, err := wbufWrite(mrb, self, w, parts, total)
		if err != nil {
			return raiseWriteErr(mrb, self, err)
		}
		return rt.Int(n)
	}
	// set sync since: what was buffered goes first (MRI)
	if err := wbufFlush(mrb, self); err != nil {
		return raiseWriteErr(mrb, self, err)
	}
	// the write may let other threads run: the bytes are its own
	for i, b := range parts {
		parts[i] = append([]byte(nil), b...)
	}
	w = interruptibleWriter(mrb, w)
	cnt := int64(0)
	for _, b := range parts {
		n, err := w.Write(b)
		cnt += int64(n)
		if err != nil {
			return raiseWriteErr(mrb, self, err)
		}
	}
	if added > 0 && mrb.GetIV(self, "@external_encoding").IsNil() {
		cnt -= int64(added) // MRI counts the "\r" only if there is an encoding
	}
	return rt.Int64(cnt)
}

// What a write of self converts: nothing, Windows text mode alone
// ("\n" as "\r\n", done here for UTF-8 strings), or what
// __oruby_write_conv (33_io_encoding.rb) does: an encoding or newline
// option. An external encoding of BINARY alone converts nothing ("wb").
const (
	convNone = iota
	convCRLF
	convRuby
)

func writeConvOf(mrb *rt.MrbState, self rt.Value) int {
	syms := ioSymsOf(mrb)
	// @__enc2, @__ecopts
	if mrb.IVGet(self, syms.conv[1]).Bool() || mrb.IVGet(self, syms.conv[2]).Bool() {
		return convRuby
	}
	wintext := mrb.IVGet(self, syms.conv[3]).Bool()
	if enc := mrb.IVGet(self, syms.conv[0]); enc.Bool() && uintptr(enc.Ptr()) != syms.binary(mrb) {
		return convRuby
	}
	if wintext {
		return convCRLF
	}
	return convNone
}

// crlfBytes is b with each "\n" as "\r\n" (a copy when there is one)
func crlfBytes(b []byte) []byte {
	n := bytes.Count(b, []byte{'\n'})
	if n == 0 {
		return b
	}
	out := make([]byte, 0, len(b)+n)
	for {
		i := bytes.IndexByte(b, '\n')
		if i < 0 {
			return append(out, b...)
		}
		out = append(append(out, b[:i]...), '\r', '\n')
		b = b[i+1:]
	}
}

// ioSyms are the instance variables a write looks at, interned once a state
type ioSyms struct {
	conv [4]rt.MrbSym // @__enc @__enc2 @__ecopts @__wintext
	sync rt.MrbSym    // @__oruby_sync
	closed,
	rbuf, rpos rt.MrbSym // @closed, the read buffer (rbuf.go)
	bin atomic.Uintptr
}

// binary is Encoding::BINARY (its address: encodings stay)
func (s *ioSyms) binary(mrb *rt.MrbState) uintptr {
	if p := s.bin.Load(); p != 0 {
		return p
	}
	v := mrb.ClassGet("Encoding").ConstGet("BINARY")
	if v.IsNil() {
		return 0
	}
	s.bin.Store(uintptr(v.Ptr()))
	return uintptr(v.Ptr())
}

var ioSymsByState sync.Map // *rt.MrbState -> *ioSyms

func ioSymsOf(mrb *rt.MrbState) *ioSyms {
	if v, ok := ioSymsByState.Load(mrb); ok {
		return v.(*ioSyms)
	}
	s := &ioSyms{sync: mrb.Intern("@__oruby_sync"), closed: mrb.Intern("@closed"),
		rbuf: mrb.Intern("__oruby_rbuf"), rpos: mrb.Intern("__oruby_rpos")}
	for i, n := range [...]string{"@__enc", "@__enc2", "@__ecopts", "@__wintext"} {
		s.conv[i] = mrb.Intern(n)
	}
	v, loaded := ioSymsByState.LoadOrStore(mrb, s)
	if c, ok := any(mrb).(interface{ AtClose(func()) }); ok && !loaded {
		c.AtClose(func() { ioSymsByState.Delete(mrb) })
	}
	return v.(*ioSyms)
}

// raiseWriteErr raises what a write of self failed with
func raiseWriteErr(mrb *rt.MrbState, self rt.Value, err error) rt.MrbValue {
	if errors.Is(err, syscall.EPIPE) {
		rt.SigPipe() // ends the process under trap("PIPE", "SYSTEM_DEFAULT")
		// MRI's FMODE_SIGNAL_ON_EPIPE: a closed stdout or stderr ends
		// the program as SIGPIPE would
		if f, ok := mrb.Data(self).(*os.File); ok && (f == os.Stdout || f == os.Stderr) {
			if exc, e := rt.Funcall(mrb, mrb.ClassGet("SignalException").Value(), "new", "PIPE"); e == nil {
				return mrb.RaiseObj(exc)
			}
		}
	}
	return mrb.RaiseError(mapWriteErr(err))
}

// ioSyswrite is IO#syswrite: the bytes of to_s, written at once
func ioSyswrite(mrb *rt.MrbState, self rt.Value) rt.MrbValue { return sysWrite(mrb, self, true) }

// ioRawSyswrite is IO.copy_stream's: no text mode
func ioRawSyswrite(mrb *rt.MrbState, self rt.Value) rt.MrbValue { return sysWrite(mrb, self, false) }

func sysWrite(mrb *rt.MrbState, self rt.Value, text bool) rt.MrbValue {
	if err := openCheck(mrb, self); err != nil {
		return mrb.RaiseError(err)
	}
	f, ok := mrb.Data(self).(*os.File)
	if !ok {
		return ioWrite(mrb, self)
	}
	str, err := valueToS(mrb, mrb.GetArgsFirst())
	if err != nil {
		return mrb.RaiseError(err)
	}
	b := rubyBytesOf(str)
	if len(b) == 0 {
		return rt.Int(0)
	}
	rbufDrop(mrb, self)
	size := len(b)
	if text {
		b = textWritten(mrb, self, b)
	}
	n, err := writeOnce(mrb, f, b)
	if err != nil {
		if errors.Is(err, syscall.EPIPE) {
			rt.SigPipe()
		}
		return mrb.RaiseError(mapWriteErr(err))
	}
	if n == len(b) {
		n = size
	}
	return rt.Int(n)
}

// mapWriteErr: a descriptor not open for writing is MRI's IOError; a broken
// pipe is Errno::EPIPE (oruby ignores SIGPIPE the way MRI does)
func mapWriteErr(err error) error {
	if errors.Is(err, syscall.EBADF) || errors.Is(err, os.ErrClosed) || notOpened(err) {
		return rt.EError("IOError", "not opened for writing")
	}
	return err
}

// RawFd returns the descriptor of f without switching it to blocking mode
// (os.File.Fd does that for pollable files such as non-blocking sockets).
// Returns -1 for a closed file.
func RawFd(f *os.File) int {
	fd := -1
	sc, err := f.SyscallConn()
	if err != nil {
		return -1
	}
	if err := sc.Control(func(p uintptr) { fd = int(p) }); err != nil {
		return -1
	}
	return fd
}

// NotOpened: err is a read or write the stream was not opened for (an
// IOError in Ruby), as other gems see it
func NotOpened(err error) bool { return notOpened(err) }
