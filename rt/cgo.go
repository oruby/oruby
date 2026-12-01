//go:build !oruby_pure

// Package rt provides a thin facade over the active ORuby runtime backend
// (cgo root package by default, or cgo-free pure under -tags oruby_pure).
package rt

import "github.com/oruby/oruby"

type (
	MrbState  = oruby.MrbState
	Value     = oruby.Value
	MrbValue  = oruby.MrbValue
	RClass    = oruby.RClass
	RHash     = oruby.RHash
	MrbAspec  = oruby.MrbAspec
	MrbFuncT  = oruby.MrbFuncT
	MrbSym    = oruby.MrbSym
	Type      = oruby.Type
	RArgs     = oruby.RArgs
	InitError = oruby.InitError
)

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
	MrbTTHash      = oruby.MrbTTHash
	MrbTTCData     = oruby.MrbTTCData
	MrbTTArray     = oruby.MrbTTArray
	MrbTTRange     = oruby.MrbTTRange
	MrbTTString    = oruby.MrbTTString
	MrbTTBigInt    = oruby.MrbTTBigInt
	MrbTTException = oruby.MrbTTException
	MrbTTUndef     = oruby.MrbTTUndef

	AotIdxHashAref = oruby.AotIdxHashAref

	StrASCII  = oruby.StrASCII
	StrValid  = oruby.StrValid
	StrBroken = oruby.StrBroken
	StrBytes  = oruby.StrBytes
)

var (
	Nil   = oruby.Nil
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

func MrbFixnum(v MrbValue) int        { return oruby.MrbFixnum(v) }
func MrbFixnumValue(n int) Value      { return oruby.MrbFixnumValue(n) }
func MrbSymbol(v MrbValue) MrbSym     { return oruby.MrbSymbol(v) }
func RArraySlice(v Value) []Value     { return oruby.RArraySlice(v) }
func RArrayLen(v Value) int           { return oruby.RArrayLen(v) }
func RHashEntries(v Value) [][2]Value { return oruby.RHashEntries(v) }
func MrbSetInstanceTT(c RClass, tt Type) {
	oruby.MrbSetInstanceTT(c, tt)
}
func StrBinary(s Value) bool { return oruby.StrBinary(s) }
func RegisterRegexpRangeValidator(fn func(source string, extended bool) error) {
	oruby.RegisterRegexpRangeValidator(fn)
}
func Yield1(mrb *MrbState, blk MrbValue, arg MrbValue) (Value, error) {
	return mrb.Yield(blk, arg), nil
}
func Funcall(mrb *MrbState, self Value, name string, args ...interface{}) (Value, error) {
	return mrb.Funcall(self, mrb.Intern(name), args...)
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
