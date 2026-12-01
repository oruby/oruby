//go:build oruby_pure

package rack_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/rack"
	_ "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
)

func TestRackPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("oruby/rack"); err != nil {
		t.Fatalf("require oruby/rack: %v", err)
	}

	orubyMod, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("ORuby"))
	if err != nil {
		t.Fatalf("ORuby const: %v", err)
	}
	rackMod, err := mrb.ConstGet(orubyMod.Class(), mrb.Intern("Rack"))
	if err != nil {
		t.Fatalf("ORuby::Rack const: %v", err)
	}

	body := mrb.AryNewFromValues(mrb.StrNew("hello "), mrb.StrNew("rack"))
	collected, err := mrb.Funcall(rackMod, "__collect_body", body)
	if err != nil {
		t.Fatalf("__collect_body: %v", err)
	}
	if collected.Len() != 2 || mrb.AryEntry(collected, 0).String() != "hello " || mrb.AryEntry(collected, 1).String() != "rack" {
		t.Fatalf("collected = %v", collected)
	}
}
