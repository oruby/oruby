//go:build !oruby_pure

package io

import rt "github.com/oruby/oruby/rt"

// ioEachLine is defined on pure only (each_line_pure.go); cgo's IO#each_line
// is mruby-io's
var ioEachLine func(*rt.MrbState, rt.Value) rt.MrbValue
