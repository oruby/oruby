//go:build !oruby_pure

package regexp_test

import (
	"testing"

	"github.com/oruby/oruby"
)

func TestSubBang(t *testing.T) {
	mrb, err := oruby.New()
	if err != nil {
		t.Fatal(err)
	}
	defer mrb.Close()
	v, err := mrb.Eval(subBangProgram)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != subBangWant {
		t.Errorf("got:\n%s\nwant:\n%s", got, subBangWant)
	}
}
