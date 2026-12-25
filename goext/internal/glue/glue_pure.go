//go:build oruby_pure

// Package glue loads the Ruby part of a Go gem: from its source with cgo,
// from its bytecode on pure, which has no compiler of its own. go generate
// makes the bytecode, and must run after the source changes.
package glue

import (
	"fmt"

	"github.com/oruby/oruby"
)

// Load runs src, whose bytecode is mrbc.
func Load(mrb *oruby.MrbState, name string, _, mrbc []byte) {
	if _, err := mrb.LoadIrepBytes(mrbc); err != nil {
		panic(fmt.Sprintf("%s: %v", name, err))
	}
}

// LoadE is Load for Ruby that can fail: what it raised is the error.
func LoadE(mrb *oruby.MrbState, _ string, _, mrbc []byte) error {
	_, err := mrb.LoadIrepBytes(mrbc)
	return err
}
