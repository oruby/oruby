//go:build !oruby_pure

// Package gemtest runs the Go gems' Ruby tests on the runtime being built.
package gemtest

import (
	"testing"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/core_ext"
	_ "github.com/oruby/oruby/gem/load"
	_ "github.com/oruby/oruby/gem/stdlib"
)

// Run evaluates code in a new state and fails the test if it raises.
func Run(t *testing.T, code string) {
	t.Helper()
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	if _, err := mrb.Eval(code); err != nil {
		t.Fatal(err)
	}
}
