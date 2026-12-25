//go:build !oruby_pure

// Package glue loads the Ruby part of a Go gem: from its source with cgo,
// from its bytecode on pure, which has no compiler of its own. go generate
// makes the bytecode, and must run after the source changes.
package glue

import (
	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
)

// Load runs src, whose bytecode is mrbc.
func Load(mrb *oruby.MrbState, name string, src, _ []byte) {
	rb.LoadRuby(mrb, name, src)
}

// LoadE is Load for Ruby that can fail: what it raised is the error.
func LoadE(mrb *oruby.MrbState, name string, src, _ []byte) error {
	return rb.LoadRubyE(mrb, name, src)
}
