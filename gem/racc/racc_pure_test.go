//go:build oruby_pure

package racc_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/racc"
	"github.com/oruby/oruby/pure"
)

func TestRaccPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("racc/cparse"); err != nil {
		t.Fatalf("require racc/cparse: %v", err)
	}

	raccMod, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Racc"))
	if err != nil {
		t.Fatalf("Racc const: %v", err)
	}
	cpCls, err := mrb.ConstGet(raccMod.Class(), mrb.Intern("CparseParams"))
	if err != nil || cpCls.IsNil() {
		t.Fatalf("Racc::CparseParams const: %v, %v", cpCls, err)
	}
}
