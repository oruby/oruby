//go:build oruby_pure

package bigdecimal_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/bigdecimal"
	_ "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
)

func TestBigDecimalPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("bigdecimal"); err != nil {
		t.Fatalf("require bigdecimal: %v", err)
	}

	a, err := mrb.Funcall(mrb.TopSelf(), "BigDecimal", mrb.StrNew("1.23"))
	if err != nil {
		t.Fatalf("BigDecimal('1.23'): %v", err)
	}
	b, err := mrb.Funcall(mrb.TopSelf(), "BigDecimal", mrb.StrNew("4.56"))
	if err != nil {
		t.Fatalf("BigDecimal('4.56'): %v", err)
	}

	sum, err := mrb.Funcall(a, "+", b)
	if err != nil {
		t.Fatalf("a + b: %v", err)
	}
	s, err := mrb.Funcall(sum, "to_s", mrb.StrNew("F"))
	if err != nil || s.String() != "5.79" {
		t.Fatalf("(1.23 + 4.56).to_s('F') = %v, %v; want 5.79", s, err)
	}

	prod, err := mrb.Funcall(a, "*", pure.IntValue(2))
	if err != nil {
		t.Fatalf("a * 2: %v", err)
	}
	ps, err := mrb.Funcall(prod, "to_s", mrb.StrNew("F"))
	if err != nil || ps.String() != "2.46" {
		t.Fatalf("(1.23 * 2).to_s('F') = %v, %v; want 2.46", ps, err)
	}

	cmp, err := mrb.Funcall(a, "<=>", b)
	if err != nil || cmp.Int() != -1 {
		t.Fatalf("a <=> b = %v, %v; want -1", cmp, err)
	}
}
