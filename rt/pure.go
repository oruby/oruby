//go:build oruby_pure

// Package rt provides a thin facade over the active ORuby runtime backend
// (cgo root package by default, or cgo-free pure under -tags oruby_pure).
package rt

import "github.com/oruby/oruby/pure"

type (
	MrbState = pure.MrbState
	Value    = pure.Value
	MrbValue = pure.MrbValue
	RClass   = *pure.RClass
	RHash    = pure.HashRef
	MrbAspec = pure.MrbAspec
	MrbFuncT = pure.MrbFuncT
	MrbSym   = pure.MrbSym
	Type     = pure.Type
)

const (
	MrbTTFalse   = pure.MrbTTFalse
	MrbTTTrue    = pure.MrbTTTrue
	MrbTTSymbol  = pure.MrbTTSymbol
	MrbTTFloat   = pure.MrbTTFloat
	MrbTTInteger = pure.MrbTTInteger
	MrbTTObject  = pure.MrbTTObject
	MrbTTClass   = pure.MrbTTClass
	MrbTTModule  = pure.MrbTTModule
	MrbTTHash    = pure.MrbTTHash
	MrbTTCData   = pure.MrbTTCData
	MrbTTArray   = pure.MrbTTArray
	MrbTTString  = pure.MrbTTString
	MrbTTBigInt  = pure.MrbTTBigInt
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
