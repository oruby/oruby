//go:build !oruby_pure

// Package rt provides a thin facade over the active ORuby runtime backend
// (cgo root package by default, or cgo-free pure under -tags oruby_pure).
package rt

import (
	"syscall"

	"github.com/oruby/oruby"
)

type (
	MrbState  = oruby.MrbState
	Value     = oruby.Value
	MrbValue  = oruby.MrbValue
	RClass    = oruby.RClass
	RHash     = oruby.RHash
	RProc     = oruby.RProc
	RubyError = oruby.RubyError
	MrbAspec  = oruby.MrbAspec
	MrbFuncT  = oruby.MrbFuncT
	MrbSym    = oruby.MrbSym
	Type      = oruby.Type
	RArgs     = oruby.RArgs
	InitError = oruby.InitError
)

// Pure reports whether this build uses the pure Go VM.
const Pure = false

const (
	MrbTTFalse     = oruby.MrbTTFalse
	MrbTTTrue      = oruby.MrbTTTrue
	MrbTTSymbol    = oruby.MrbTTSymbol
	MrbTTFloat     = oruby.MrbTTFloat
	MrbTTInteger   = oruby.MrbTTInteger
	MrbTTFixnum    = oruby.MrbTTFixnum
	MrbTTObject    = oruby.MrbTTObject
	MrbTTClass     = oruby.MrbTTClass
	MrbTTModule    = oruby.MrbTTModule
	MrbTTSClass    = oruby.MrbTTSClass
	MrbTTHash      = oruby.MrbTTHash
	MrbTTCData     = oruby.MrbTTCData
	MrbTTArray     = oruby.MrbTTArray
	MrbTTRange     = oruby.MrbTTRange
	MrbTTString    = oruby.MrbTTString
	MrbTTStruct    = oruby.MrbTTStruct
	MrbTTIStruct   = oruby.MrbTTIStruct
	MrbTTBigInt    = oruby.MrbTTBigInt
	MrbTTException = oruby.MrbTTException
	MrbTTProc      = oruby.MrbTTProc
	MrbTTCptr      = oruby.MrbTTCptr
	MrbTTUndef     = oruby.MrbTTUndef

	AotIdxHashAref = oruby.AotIdxHashAref

	StrASCII  = oruby.StrASCII
	StrValid  = oruby.StrValid
	StrBroken = oruby.StrBroken
	StrBytes  = oruby.StrBytes
)

var (
	Nil   = oruby.Nil
	True  = oruby.True
	False = oruby.False
)

func MrbOpen() *MrbState { return oruby.MrbOpen() }

func Gem(name string, initFn func(*MrbState) interface{}) { oruby.Gem(name, initFn) }
func LazyGem(name string, initFn func(*MrbState) interface{}) {
	oruby.LazyGem(name, initFn)
}
func GemAlias(name, target string) { oruby.GemAlias(name, target) }
func GemNames() []string           { return oruby.GemNames() }
func GemExists(name string) bool   { return oruby.GemExists(name) }

func ArgsReq(n uint32) MrbAspec    { return oruby.ArgsReq(n) }
func ArgsOpt(n uint32) MrbAspec    { return oruby.ArgsOpt(n) }
func ArgsArg(r, o uint32) MrbAspec { return oruby.ArgsArg(r, o) }
func ArgsNone() MrbAspec           { return oruby.ArgsNone() }
func ArgsAny() MrbAspec            { return oruby.ArgsAny() }
func ArgsRest() MrbAspec           { return oruby.ArgsRest() }
func ArgsBlock() MrbAspec          { return oruby.ArgsBlock() }
func ArgsKey(n, d uint32) MrbAspec { return oruby.ArgsKey(n, d) }

func Bool(b bool) Value   { return oruby.Bool(b).Value() }
func Int(i int) Value     { return oruby.Int(i).Value() }
func Int64(i int64) Value { return oruby.Int64(i).Value() }
func Integer(i int) Value { return oruby.Integer(i).Value() }

func ETypeError(format string, args ...interface{}) error {
	return oruby.ETypeError(format, args...)
}
func EArgumentError(format string, args ...interface{}) error {
	return oruby.EArgumentError(format, args...)
}
func EFloatDomainError(format string, args ...interface{}) error {
	return oruby.EFloatDomainError(format, args...)
}
func ERangeError(format string, args ...interface{}) error {
	return oruby.ERangeError(format, args...)
}
func EIndexError(format string, args ...interface{}) error {
	return oruby.EIndexError(format, args...)
}
func EError(cls, format string, args ...interface{}) error {
	return oruby.EError(cls, format, args...)
}
func EFrozenError(format string, args ...interface{}) error {
	return oruby.EFrozenError(format, args...)
}
func ERuntimeError(format string, args ...interface{}) error {
	return oruby.ERuntimeError(format, args...)
}
func ENoMethodError(format string, args ...interface{}) error {
	return oruby.ENoMethodError(format, args...)
}

func MrbFixnum(v MrbValue) int        { return oruby.MrbFixnum(v) }
func MrbFixnumValue(n int) Value      { return oruby.MrbFixnumValue(n) }
func MrbFloat(v MrbValue) float64     { return float64(oruby.MrbFloat(v)) }
func MrbSymbol(v MrbValue) MrbSym     { return oruby.MrbSymbol(v) }
func RArraySlice(v Value) []Value     { return oruby.RArraySlice(v) }
func RArrayLen(v Value) int           { return oruby.RArrayLen(v) }
func RHashEntries(v Value) [][2]Value { return oruby.RHashEntries(v) }
func AsHash(mrb *MrbState, v Value) RHash {
	if v.Type() != MrbTTHash {
		return RHash{}
	}
	h, _ := mrb.EnsureHashType(v)
	return h
}
func MrbRHashProcDefaultP(v Value) bool { return oruby.MrbRHashProcDefaultP(v) }
func HasBasic(v Value) bool             { return v.HasBasic() }
func IsFrozen(v Value) bool             { return v.Frozen() }
func SetFrozen(v Value, frozen bool) {
	if v.HasBasic() {
		v.RBasic().SetFrozen(frozen)
	}
}
func RStringLen(v Value) int { return oruby.RStringLen(v) }

// StrSnapshot: the cgo runtime has no shared Go view of a String: ok is
// false and the caller copies
func StrSnapshot(v Value) (string, bool)   { return "", false }
func MrbStringP(v Value) bool              { return oruby.MrbStringP(v) }
func RStringMem(v Value) (*byte, int)      { return oruby.RStringMem(v) }
func AryPush(mrb *MrbState, a, v Value)    { mrb.AryPush(a, v) }
func Inspect(mrb *MrbState, v Value) Value { return mrb.Inspect(v) }
func ConstDefined(mrb *MrbState, c RClass, sym MrbSym) bool {
	return mrb.ConstDefined(c, sym)
}
func ConstGet(mrb *MrbState, c RClass, sym MrbSym) Value {
	return mrb.ConstGet(c, sym)
}
func HasExc(mrb *MrbState) bool { return mrb.Exc() != nil }
func ClearExc(mrb *MrbState)    { mrb.SetExc(nil) }
func MrbSetInstanceTT(c RClass, tt Type) {
	oruby.MrbSetInstanceTT(c, tt)
}
func StrBinary(s Value) bool  { return oruby.StrBinary(s) }
func StrEncoded(s Value) bool { return oruby.StrBinary(s) }

// StrPlainBinary reports whether s is known, without asking Ruby, to be in
// BINARY (ASCII-8BIT); never here, where another encoding has the same flag
func StrPlainBinary(Value) bool { return false }
func StrByteIndex(mrb *MrbState, v Value, pos int) (int, bool, bool) {
	if !v.IsString() || mrb.StrCoderange(v) != StrASCII {
		return 0, false, false
	}
	n := oruby.RStringLen(v)
	if pos < 0 {
		pos += n
	}
	if pos < 0 || pos > n {
		return 0, false, true
	}
	return pos, true, true
}
func StrCharIndex(mrb *MrbState, v Value, byteOff int) (int, bool) {
	if !v.IsString() || mrb.StrCoderange(v) != StrASCII {
		return 0, false
	}
	return byteOff, true
}
func RegisterRegexpRangeValidator(fn func(source string, extended bool) error) {
	oruby.RegisterRegexpRangeValidator(fn)
}
func Yield1(mrb *MrbState, blk MrbValue, arg MrbValue) (Value, error) {
	return mrb.YieldE(blk, arg)
}
func YieldArgv(mrb *MrbState, blk Value, args []Value) (Value, error) {
	vals := make([]interface{}, len(args))
	for i, a := range args {
		vals[i] = a
	}
	return mrb.YieldArgv(blk, vals...), nil
}
func FSPath(mrb *MrbState, v Value) (string, error) {
	return mrb.FSPath(v), nil
}
func GetArgsKwHash(mrb *MrbState) RHash {
	_, kw, _ := mrb.GetAllArgs()
	return kw
}
func ObjNew(mrb *MrbState, c RClass, args ...interface{}) (Value, error) {
	v, err := mrb.ObjNew(c, args...)
	return v.Value(), err
}
func SetIV(mrb *MrbState, obj Value, name string, val interface{}) {
	mrb.SetIV(obj, name, val)
}
func YieldE(mrb *MrbState, blk Value, args ...interface{}) (Value, error) {
	if len(args) == 1 {
		if mv, ok := args[0].(MrbValue); ok {
			return mrb.YieldE(blk, mv)
		}
	}
	v := mrb.YieldArgv(blk, args...)
	return v, mrb.Err()
}
func Uintptr(v Value) uintptr {
	return v.Uintptr()
}
func ErrClassName(mrb *MrbState, err error) string {
	if re, ok := err.(*oruby.RubyError); ok {
		return re.Class
	}
	return ""
}
func Funcall(mrb *MrbState, self Value, name string, args ...interface{}) (Value, error) {
	return mrb.Funcall(self, mrb.Intern(name), args...)
}

// CheckFuncall is v.name() if v has the method (MRI's rb_check_funcall); ok is
// false when it has none.
func CheckFuncall(mrb *MrbState, v Value, name string) (ret Value, ok bool, err error) {
	return mrb.CheckFuncall(v, mrb.Intern(name))
}

// ToEnum is self.to_enum(mid) with the running method's arguments and keywords.
func ToEnum(mrb *MrbState, self Value, mid MrbSym) Value {
	args := mrb.GetArgs()
	callArgs := []interface{}{mid}
	for i := 0; i < args.Len(); i++ {
		callArgs = append(callArgs, args.Item(i))
	}
	if kw := mrb.KeywordArgs(); !kw.IsNil() {
		callArgs = append(callArgs, kw.Value())
	}
	return mrb.Call(self, "to_enum", callArgs...).Value()
}
func FuncallWithBlock(mrb *MrbState, self Value, name string, args ...interface{}) (Value, error) {
	return mrb.FuncallWithBlock(self, mrb.Intern(name), args...)
}
func SingletonClass(mrb *MrbState, v Value) RClass {
	return mrb.SingletonClass(v)
}
func Require(mrb *MrbState, name string) (bool, error) {
	return mrb.Require(name), nil
}
func IsOrbVirtualPath(p string) bool { return oruby.IsOrbVirtualPath(p) }

// RubyErrno is the number Ruby's Errno classes have for a Go errno (it
// differs on Windows)
func RubyErrno(e syscall.Errno) int { return oruby.RubyErrno(e) }

type SharedRuntime struct{}

func NewSharedRuntime() *SharedRuntime { return &SharedRuntime{} }

func OpenShared(_ *SharedRuntime) *MrbState { return MrbOpen() }

// SetIOFlusher sets what FlushIO and FlushStdIO run (gem/io's write buffers)
func SetIOFlusher(f func(mrb *MrbState, all bool)) { oruby.SetIOFlusher(f) }

// FlushStdIO writes out what $stdout and $stderr hold (before a child starts)
func FlushStdIO(mrb *MrbState) { mrb.FlushStdIO() }

// SigPipe is for the pure runtime: here the OS ends a process whose SIGPIPE
// has its default action.
func SigPipe() {}
