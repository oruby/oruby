//go:build oruby_pure

// Package rt provides a thin facade over the active ORuby runtime backend
// (cgo root package by default, or cgo-free pure under -tags oruby_pure).
package rt

import (
	"fmt"
	"syscall"

	"github.com/oruby/oruby/pure"
)

type (
	MrbState  = pure.MrbState
	Value     = pure.Value
	MrbValue  = pure.MrbValue
	RClass    = *pure.RClass
	RHash     = pure.HashRef
	RProc     = *pure.RProc
	RubyError = *pure.RubyError
	MrbAspec  = pure.MrbAspec
	MrbFuncT  = pure.MrbFuncT
	MrbSym    = pure.MrbSym
	Type      = pure.Type
	RArgs     = pure.ValueSlice
	InitError = pure.InitError
)

// Pure reports whether this build uses the pure Go VM.
const Pure = true

const (
	MrbTTFalse     = pure.MrbTTFalse
	MrbTTTrue      = pure.MrbTTTrue
	MrbTTSymbol    = pure.MrbTTSymbol
	MrbTTFloat     = pure.MrbTTFloat
	MrbTTInteger   = pure.MrbTTInteger
	MrbTTFixnum    = pure.MrbTTInteger
	MrbTTObject    = pure.MrbTTObject
	MrbTTClass     = pure.MrbTTClass
	MrbTTModule    = pure.MrbTTModule
	MrbTTSClass    = pure.MrbTTSClass
	MrbTTHash      = pure.MrbTTHash
	MrbTTCData     = pure.MrbTTCData
	MrbTTArray     = pure.MrbTTArray
	MrbTTRange     = pure.MrbTTRange
	MrbTTString    = pure.MrbTTString
	MrbTTStruct    = pure.MrbTTStruct
	MrbTTIStruct   = pure.MrbTTIStruct
	MrbTTBigInt    = pure.MrbTTBigInt
	MrbTTException = pure.MrbTTException
	MrbTTProc      = pure.MrbTTProc
	MrbTTCptr      = pure.MrbTTCptr
	MrbTTUndef     = pure.MrbTTUndef

	AotIdxHashAref = pure.AotIdxHashAref

	StrASCII  = pure.StrASCII
	StrValid  = pure.StrValid
	StrBroken = pure.StrBroken
	StrBytes  = pure.StrBytes
)

var (
	Nil   = pure.NilValue()
	True  = pure.BoolValue(true)
	False = pure.FalseValue()
)

func MrbOpen() *MrbState { return pure.Open() }

func Gem(name string, initFn func(*MrbState) interface{}) { pure.Gem(name, initFn) }
func LazyGem(name string, initFn func(*MrbState) interface{}) {
	pure.LazyGem(name, initFn)
}
func GemAlias(name, target string) { pure.GemAlias(name, target) }
func GemNames() []string           { return pure.GemNames() }
func GemExists(name string) bool   { return pure.GemExists(name) }

func ArgsReq(n uint32) MrbAspec    { return pure.ArgsReq(n) }
func ArgsOpt(n uint32) MrbAspec    { return pure.ArgsOpt(n) }
func ArgsArg(r, o uint32) MrbAspec { return pure.ArgsArg(r, o) }
func ArgsNone() MrbAspec           { return pure.ArgsNone() }
func ArgsAny() MrbAspec            { return pure.ArgsAny() }
func ArgsRest() MrbAspec           { return pure.ArgsRest() }
func ArgsBlock() MrbAspec          { return pure.ArgsBlock() }
func ArgsKey(n, d uint32) MrbAspec { return pure.ArgsKey(n, d != 0) }

func Bool(b bool) Value   { return pure.BoolValue(b) }
func Int(i int) Value     { return pure.IntValue(int64(i)) }
func Int64(i int64) Value { return pure.IntValue(i) }
func Integer(i int) Value { return pure.IntValue(int64(i)) }

func ETypeError(format string, args ...interface{}) error {
	return pure.ETypeError(format, args...)
}
func EArgumentError(format string, args ...interface{}) error {
	return pure.EArgumentError(format, args...)
}
func EFloatDomainError(format string, args ...interface{}) error {
	return pure.EFloatDomainError(format, args...)
}
func ERangeError(format string, args ...interface{}) error {
	return pure.ERangeError(format, args...)
}
func EIndexError(format string, args ...interface{}) error {
	return pure.EIndexError(format, args...)
}
func EError(cls, format string, args ...interface{}) error {
	return pure.EError(cls, format, args...)
}
func EFrozenError(format string, args ...interface{}) error {
	return pure.EFrozenError(format, args...)
}
func ERuntimeError(format string, args ...interface{}) error {
	return pure.ERuntimeError(format, args...)
}
func ENoMethodError(format string, args ...interface{}) error {
	return &pure.TypedError{Class: "NoMethodError", Msg: fmt.Sprintf(format, args...)}
}

func MrbFixnum(v Value) int               { return int(v.Int()) }
func MrbFixnumValue(n int) Value          { return pure.IntValue(int64(n)) }
func MrbFloat(v Value) float64            { return v.Float() }
func MrbSymbol(v Value) MrbSym            { return v.Sym() }
func RArraySlice(v Value) []Value         { return pure.RArraySlice(v) }
func RArrayLen(v Value) int               { return pure.RArrayLen(v) }
func RHashEntries(v Value) [][2]Value     { return pure.RHashEntries(v) }
func AsHash(mrb *MrbState, v Value) RHash { return mrb.RHash(v) }
func MrbRHashProcDefaultP(v Value) bool   { return pure.RHashProcDefaultP(v) }
func HasBasic(v Value) bool               { return v.Type() >= pure.MrbTTObject }
func IsFrozen(v Value) bool               { return pure.ObjFrozen(v) }
func SetFrozen(v Value, frozen bool)      { pure.ObjSetFrozen(v, frozen) }
func RStringLen(v Value) int              { return len(v.Bytes()) }

// StrSnapshot: String v's bytes as a string the caller may keep, shared
// copy-on-write with v (ok false: not a String)
func StrSnapshot(v Value) (string, bool) { return pure.StrSnapshot(v) }
func MrbStringP(v Value) bool            { return v.IsString() }
func RStringMem(v Value) (*byte, int) {
	b := v.Bytes()
	if len(b) == 0 {
		return nil, 0
	}
	return &b[0], len(b)
}
func AryPush(mrb *MrbState, a, v Value)    { mrb.AryPush(a, v) }
func Inspect(mrb *MrbState, v Value) Value { res, _ := mrb.Inspect(v); return mrb.StrNew(res) }
func ConstDefined(mrb *MrbState, c RClass, sym MrbSym) bool {
	v, _ := mrb.ConstGet(c, sym)
	return !v.IsNil() && !v.IsUndef()
}
func ConstGet(mrb *MrbState, c RClass, sym MrbSym) Value {
	v, _ := mrb.ConstGet(c, sym)
	return v
}
func HasExc(mrb *MrbState) bool { return !mrb.Exc().IsNil() }
func ClearExc(mrb *MrbState)    { mrb.ClearExc() }
func MrbSetInstanceTT(c RClass, tt Type) {
	pure.MrbSetInstanceTT(c, tt)
}
func StrBinary(s Value) bool  { return pure.StrBinary(s) }
func StrEncoded(s Value) bool { return pure.StrEncoded(s) }

// StrPlainBinary reports whether s is known, without asking Ruby, to be in
// BINARY (ASCII-8BIT)
func StrPlainBinary(s Value) bool { return pure.StrPlainBinary(s) }
func StrByteIndex(mrb *MrbState, v Value, pos int) (int, bool, bool) {
	if !v.IsString() {
		return 0, false, false
	}
	b, ok := mrb.StrByteIndex(v, pos)
	return b, ok, true
}
func StrCharIndex(mrb *MrbState, v Value, byteOff int) (int, bool) {
	if !v.IsString() {
		return 0, false
	}
	return mrb.StrCharIndex(v, byteOff), true
}
func RegisterRegexpRangeValidator(fn func(source string, extended bool) error) {
}
func Yield1(mrb *MrbState, blk MrbValue, arg MrbValue) (Value, error) {
	return mrb.Yield(blk.Value(), arg.Value())
}
func YieldArgv(mrb *MrbState, blk Value, args []Value) (Value, error) {
	return mrb.YieldArgv(blk, args)
}
func FSPath(mrb *MrbState, v Value) (string, error) {
	return mrb.FSPath(v)
}
func GetArgsKwHash(mrb *MrbState) RHash {
	return mrb.RHash(mrb.GetArgsKw())
}
func ObjNew(mrb *MrbState, c RClass, args ...interface{}) (Value, error) {
	vals := make([]Value, len(args))
	for i, a := range args {
		vals[i] = mrb.Value(a)
	}
	return mrb.ObjNew(c, vals...)
}
func SetIV(mrb *MrbState, obj Value, name string, val interface{}) {
	mrb.SetIV(obj, name, mrb.Value(val))
}
func YieldE(mrb *MrbState, blk Value, args ...interface{}) (Value, error) {
	vals := make([]Value, len(args))
	for i, a := range args {
		vals[i] = mrb.Value(a)
	}
	return mrb.Yield(blk, vals...)
}
func Uintptr(v Value) uintptr {
	return uintptr(v.Ptr())
}
func ErrClassName(mrb *MrbState, err error) string {
	if re, ok := err.(*pure.RubyError); ok {
		return mrb.ClassName(mrb.ClassOf(re.Exception()))
	}
	return ""
}
func Funcall(mrb *MrbState, self Value, name string, args ...interface{}) (Value, error) {
	vals := make([]Value, len(args))
	for i, a := range args {
		vals[i] = mrb.Value(a)
	}
	return mrb.Funcall(self, name, vals...)
}

// CheckFuncall is v.name() if v has the method (MRI's rb_check_funcall); ok is
// false when it has none.
func CheckFuncall(mrb *MrbState, v Value, name string) (ret Value, ok bool, err error) {
	return mrb.CheckFuncall(v, mrb.Intern(name))
}

// ToEnum is self.to_enum(mid) with the running method's arguments and keywords.
func ToEnum(mrb *MrbState, self Value, mid MrbSym) Value {
	vals := append([]Value{pure.SymbolValue(mid)}, mrb.GetArgs()...)
	if n := len(vals) - 1; n > 0 && !mrb.GetArgsKw().IsNil() && vals[n].Identical(mrb.GetArgsKw()) {
		vals = vals[:n]
	}
	v, err := mrb.FuncallArgvKw(self, mrb.Intern("to_enum"), vals, mrb.GetArgsKw(), nil)
	if err != nil {
		return mrb.RaiseError(err).Value()
	}
	return v
}
func FuncallWithBlock(mrb *MrbState, self Value, name string, args ...interface{}) (Value, error) {
	return mrb.FuncallWithBlock(self, name, args...)
}
func SingletonClass(mrb *MrbState, v Value) RClass {
	c, _ := mrb.SingletonClass(v)
	return c
}
func Require(mrb *MrbState, name string) (bool, error) {
	return mrb.Require(name)
}
func IsOrbVirtualPath(p string) bool { return pure.IsOrbVirtualPath(p) }

// RubyErrno is the number Ruby's Errno classes have for a Go errno (it
// differs on Windows)
func RubyErrno(e syscall.Errno) int { return int(e) } // pure has no Windows port

type SharedRuntime = pure.SharedRuntime

func NewSharedRuntime() *SharedRuntime { return pure.NewSharedRuntime() }

func OpenShared(shared *SharedRuntime) *MrbState { return pure.OpenShared(shared) }

// SetIOFlusher: the pure runtime's IO has no write buffer (nothing flushes
// it at exit there), so there is nothing to set
func SetIOFlusher(func(mrb *MrbState, all bool)) {}

// FlushStdIO: nothing is buffered in the pure runtime
func FlushStdIO(*MrbState) {}

// SigPipe is what a write to a broken pipe does before it raises: under
// trap("PIPE", "SYSTEM_DEFAULT") it ends the process, which the OS, Go's
// runtime having the signal, does not.
func SigPipe() {
	if pure.SignalAtSystemDefault(syscall.SIGPIPE) {
		pure.SignalKillSelf(syscall.SIGPIPE)
	}
}
