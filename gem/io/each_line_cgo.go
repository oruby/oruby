//go:build !oruby_pure

package io

import rt "github.com/oruby/oruby/rt"

// ioEachLine is defined on pure only (each_line_pure.go); cgo's IO#each_line
// is mruby-io's
var ioEachLine func(*rt.MrbState, rt.Value) rt.MrbValue

// the line readers of pure (each_line_pure.go); cgo's are core_ext's
var (
	readLinePure   func(*rt.MrbState, rt.Value, rt.RArgs, rt.RHash, int) ([]byte, error)
	readlinesPure  func(*rt.MrbState, rt.Value) rt.MrbValue
	sReadlinesPure func(*rt.MrbState) rt.MrbValue
	sForeachPure   func(*rt.MrbState, rt.Value) rt.MrbValue
	readableCheck  func(*rt.MrbState, rt.Value) error
	linesEnum      func(*rt.MrbState, rt.Value, string) rt.MrbValue
	countLine      func(*rt.MrbState, rt.Value)
)

// WithoutKw: with cgo, GetArgs leaves the keywords out itself
func WithoutKw(args rt.RArgs, _ rt.RHash) rt.RArgs { return args }
