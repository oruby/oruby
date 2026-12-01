//go:build oruby_pure

// Package rt provides a thin facade over the active ORuby runtime backend
// (cgo root package by default, or cgo-free pure under -tags oruby_pure).
package rt

import "github.com/oruby/oruby/pure"

type (
	MrbState  = pure.MrbState
	Value     = pure.Value
	MrbValue  = pure.MrbValue
	RClass    = *pure.RClass
	RHash     = pure.HashRef
	MrbAspec  = pure.MrbAspec
	MrbFuncT  = pure.MrbFuncT
	MrbSym    = pure.MrbSym
	Type      = pure.Type
	RArgs     = pure.ValueSlice
	InitError = pure.InitError
)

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
	MrbTTHash      = pure.MrbTTHash
	MrbTTCData     = pure.MrbTTCData
	MrbTTArray     = pure.MrbTTArray
	MrbTTRange     = pure.MrbTTRange
	MrbTTString    = pure.MrbTTString
	MrbTTBigInt    = pure.MrbTTBigInt
	MrbTTException = pure.MrbTTException
	MrbTTUndef     = pure.MrbTTUndef

	AotIdxHashAref = pure.AotIdxHashAref

	StrASCII  = pure.StrASCII
	StrValid  = pure.StrValid
	StrBroken = pure.StrBroken
	StrBytes  = pure.StrBytes
)

var (
	Nil   = pure.NilValue()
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

func MrbFixnum(v Value) int           { return int(v.Int()) }
func MrbFixnumValue(n int) Value      { return pure.IntValue(int64(n)) }
func MrbSymbol(v Value) MrbSym        { return v.Sym() }
func RArraySlice(v Value) []Value     { return pure.RArraySlice(v) }
func RArrayLen(v Value) int           { return pure.RArrayLen(v) }
func RHashEntries(v Value) [][2]Value { return pure.RHashEntries(v) }
func MrbSetInstanceTT(c RClass, tt Type) {
	pure.MrbSetInstanceTT(c, tt)
}
func StrBinary(s Value) bool { return pure.StrBinary(s) }
func RegisterRegexpRangeValidator(fn func(source string, extended bool) error) {
}
func Yield1(mrb *MrbState, blk MrbValue, arg MrbValue) (Value, error) {
	return mrb.Yield(blk.Value(), arg.Value())
}
func Funcall(mrb *MrbState, self Value, name string, args ...interface{}) (Value, error) {
	vals := make([]Value, len(args))
	for i, a := range args {
		vals[i] = mrb.Value(a)
	}
	return mrb.Funcall(self, name, vals...)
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
