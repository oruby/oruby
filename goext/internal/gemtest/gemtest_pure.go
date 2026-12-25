//go:build oruby_pure

// Package gemtest runs the Go gems' Ruby tests on the runtime being built.
package gemtest

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/stdlib"
	"github.com/oruby/oruby/pure"
)

// Run evaluates code in a new state and fails the test if it raises. The
// test's Ruby is compiled by bin/orubyc (without it, the test is skipped).
func Run(t *testing.T, code string) {
	t.Helper()
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	if _, err := mrb.EvalString(code, "test.rb", 1, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
		t.Fatal(err)
	}
}
