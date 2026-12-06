package compiler

import (
	"bytes"
	"strings"
	"testing"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/pure"
)

func TestCompileSpecializedSnapshot(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	// Compile a small method with Hash#[] and String#empty? and warm it up.
	src := `
module SpecTestMod
  class Checker
    def check(h, s)
      return 0 if s.empty?
      h[:k] + 1
    end
  end
end
c = SpecTestMod::Checker.new
3.times { c.check({ k: 41 }, "x") }
c
`
	cmrb := oruby.MrbOpen()
	defer cmrb.Close()
	r := NewDependencyResolver(cmrb, nil)
	irep, err := r.compileSource(src, "spec_test.rb", 1)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if _, err := cmrb.DumpIrep(irep, oruby.DumpDebugInfo, &buf); err != nil {
		t.Fatal(err)
	}
	v, err := mrb.LoadIrepBytes(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	_ = v

	cls := mrb.ClassGetUnder(mrb.ClassGet("SpecTestMod"), "Checker")
	m, _ := mrb.FindMethod(cls, mrb.Intern("check"))
	captured := pure.DumpIrep(mrb, m.Proc.Irep(), pure.DumpDebugInfo, "")
	tf := mrb.CollectAllTypeFeedback()
	fb := tf.Methods["SpecTestMod::Checker#check"]

	code, arity, ok, err := CompileSpecializedSnapshot("spec_pkg", "SpecTestMod::Checker", mrb, captured, fb)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || arity != 2 {
		t.Fatalf("expected spec compilation ok=true arity=2, got ok=%v arity=%d", ok, arity)
	}
	if !strings.Contains(code, "pure.SpecHashGet") || !strings.Contains(code, "pure.SpecStrEmpty") || !strings.Contains(code, "pure.SpecIntArith") {
		t.Fatalf("expected specialized helpers in generated code:\n%s", code)
	}
}
