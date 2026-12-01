//go:build oruby_pure

package yaml_test

import (
	"strings"
	"testing"

	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/yaml"
	"github.com/oruby/oruby/pure"
)

func TestYAMLPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("yaml"); err != nil {
		t.Fatalf("require yaml: %v", err)
	}

	yamlMod, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("YAML"))
	if err != nil {
		t.Fatalf("YAML const: %v", err)
	}

	v, err := mrb.Funcall(yamlMod, "safe_load", mrb.StrNew("a: 1\nb:\n  - hello\n  - true\n"))
	if err != nil {
		t.Fatalf("YAML.safe_load: %v", err)
	}
	aVal := mrb.HashGet(v, mrb.StrNew("a"))
	if aVal.Int() != 1 {
		t.Fatalf("v['a'] = %v, want 1", aVal)
	}
	bVal := mrb.HashGet(v, mrb.StrNew("b"))
	if bVal.Len() != 2 || mrb.AryEntry(bVal, 0).String() != "hello" || !mrb.AryEntry(bVal, 1).Bool() {
		t.Fatalf("v['b'] = %v", bVal)
	}

	dumped, err := mrb.Funcall(yamlMod, "dump", v)
	if err != nil || !strings.Contains(dumped.String(), "hello") {
		t.Fatalf("YAML.dump = %v, %v", dumped, err)
	}
}
