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

	// Compile a small method with Hash#[] and String#empty?, plus optional args & general send, and warm it up.
	src := `
module SpecTestMod
  class Checker
    def check(h, s)
      return 0 if s.empty?
      h[:k] + 1
    end

    def opt_set(a, b = 10)
      @x = a + b
      [@x, "ok", { k: @x }].length
    end
  end
end
c = SpecTestMod::Checker.new
3.times { c.check({ k: 41 }, "x") }
3.times { c.opt_set(5) }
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
	if _, err := mrb.LoadIrepBytes(buf.Bytes()); err != nil {
		t.Fatal(err)
	}

	cls := mrb.ClassGetUnder(mrb.ClassGet("SpecTestMod"), "Checker")
	m, _ := mrb.FindMethod(cls, mrb.Intern("check"))
	captured := pure.DumpIrep(mrb, m.Proc.Irep(), pure.DumpDebugInfo, "")
	tf := mrb.CollectAllTypeFeedback()
	fb := tf.Methods["SpecTestMod::Checker#check"]

	code, minA, maxA, ok, err := CompileSpecializedSnapshot("spec_pkg", "SpecTestMod::Checker", mrb, captured, fb)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || minA != 2 || maxA != 2 {
		t.Fatalf("expected spec compilation ok=true arity=2..2, got ok=%v arity=%d..%d", ok, minA, maxA)
	}
	if !strings.Contains(code, "pure.SpecHashGet") || !strings.Contains(code, "pure.SpecStrEmpty") || !strings.Contains(code, "pure.SpecIntArith") {
		t.Fatalf("expected specialized helpers in generated code:\n%s", code)
	}

	m2, _ := mrb.FindMethod(cls, mrb.Intern("opt_set"))
	captured2 := pure.DumpIrep(mrb, m2.Proc.Irep(), pure.DumpDebugInfo, "")
	fb2 := tf.Methods["SpecTestMod::Checker#opt_set"]
	code2, minA2, maxA2, ok2, err := CompileSpecializedSnapshot("spec_pkg2", "SpecTestMod::Checker", mrb, captured2, fb2)
	if err != nil {
		t.Fatal(err)
	}
	if !ok2 || minA2 != 1 || maxA2 != 2 {
		img2, _ := pure.ReadIrep(mrb, captured2)
		for pc := 0; img2 != nil && pc < len(img2.Irep.Iseq); {
			in := pure.Decode(img2.Irep.Iseq, pc)
			t.Logf("pc=%d op=%v A=%d B=%d C=%d", pc, in.Op, in.A, in.B, in.C)
			pc = in.Next
		}
		t.Fatalf("expected opt_set ok=true arity=1..2, got ok=%v arity=%d..%d", ok2, minA2, maxA2)
	}
	if !strings.Contains(code2, "pure.SpecSetIV") || !strings.Contains(code2, "pure.SpecString") || !strings.Contains(code2, "pure.SpecArray") || !strings.Contains(code2, "pure.SpecHash") {
		t.Fatalf("expected optional/literal/iv helpers in opt_set:\n%s", code2)
	}
}
