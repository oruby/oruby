//go:build !oruby_pure

// Package rt provides a thin facade over the active ORuby runtime backend
// (cgo root package by default, or cgo-free pure under -tags oruby_pure).
package rt

import "github.com/oruby/oruby"

type (
	MrbState = oruby.MrbState
	Value    = oruby.Value
	MrbValue = oruby.MrbValue
	RClass   = oruby.RClass
	RHash    = oruby.RHash
	MrbAspec = oruby.MrbAspec
	MrbFuncT = oruby.MrbFuncT
	MrbSym   = oruby.MrbSym
	Type     = oruby.Type
)

const (
	MrbTTFalse   = oruby.MrbTTFalse
	MrbTTTrue    = oruby.MrbTTTrue
	MrbTTSymbol  = oruby.MrbTTSymbol
	MrbTTFloat   = oruby.MrbTTFloat
	MrbTTInteger = oruby.MrbTTInteger
	MrbTTObject  = oruby.MrbTTObject
	MrbTTClass   = oruby.MrbTTClass
	MrbTTModule  = oruby.MrbTTModule
	MrbTTHash    = oruby.MrbTTHash
	MrbTTCData   = oruby.MrbTTCData
	MrbTTArray   = oruby.MrbTTArray
	MrbTTString  = oruby.MrbTTString
	MrbTTBigInt  = oruby.MrbTTBigInt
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
