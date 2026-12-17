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

	// Compile methods covering builtins, optional args, kwargs, **kdict, yield/block forwarding, rescue, and super.
	src := `
module SpecTestMod
  class Base
    def greet(x)
      "hi " + x.to_s
    end
  end

  class Checker < Base
    def check(h, s)
      return 0 if s.empty?
      h[:k] + 1
    end

    def opt_set(a, b = 10)
      @x = a + b
      [@x, "ok", { k: @x }].length
    end

    def with_kw(a, factor: 2, **rest)
      a * factor + rest.size
    end

    def with_yield(x)
      yield(x + 1)
    end

    def with_blk(h, k, &b)
      h.fetch(k, &b)
    end

    def safe_call(a)
      a.missing_method
    rescue NoMethodError
      -1
    end

    def greet(x)
      super(x) + "!"
    end

    def fwd(*args, **kw, &b)
      return :no_block unless block_given?
      with_blk(*args, &b)
    end

    def double_all(arr)
      arr.map { |x| x * 2 }
    end

    def add_all(arr, delta)
      arr.map { |x| x + delta }
    end
  end
end
c = SpecTestMod::Checker.new
3.times { c.check({ k: 41 }, "x") }
3.times { c.opt_set(5) }
3.times { c.with_kw(3, factor: 4, extra: 1) }
3.times { c.with_yield(5) { |v| v * 2 } }
3.times { c.with_blk({ a: 1 }, :b) { 9 } }
3.times { c.safe_call(1) }
3.times { c.greet("world") }
3.times { c.fwd({ a: 1 }, :b) { 9 } }
3.times { c.double_all([1, 2, 3]) }
3.times { c.add_all([1, 2, 3], 10) }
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
	tf := mrb.CollectAllTypeFeedback()

	m, _ := mrb.FindMethod(cls, mrb.Intern("check"))
	captured := pure.DumpIrep(mrb, m.Proc.Irep(), pure.DumpDebugInfo, "")
	code, minA, maxA, acceptsKw, acceptsBlk, ok, err := CompileSpecializedSnapshot("spec_pkg", "SpecTestMod::Checker", "check", false, mrb, captured, tf.Methods["SpecTestMod::Checker#check"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok || minA != 2 || maxA != 2 || acceptsKw || !acceptsBlk {
		t.Fatalf("expected check ok=true arity=2..2, got ok=%v arity=%d..%d kw=%v blk=%v", ok, minA, maxA, acceptsKw, acceptsBlk)
	}
	if !strings.Contains(code, "pure.SpecHashGet") || !strings.Contains(code, "pure.SpecStrEmpty") || !strings.Contains(code, "pure.SpecIntArith") {
		t.Fatalf("expected specialized helpers in generated code:\n%s", code)
	}

	m2, _ := mrb.FindMethod(cls, mrb.Intern("opt_set"))
	captured2 := pure.DumpIrep(mrb, m2.Proc.Irep(), pure.DumpDebugInfo, "")
	code2, minA2, maxA2, _, _, ok2, err := CompileSpecializedSnapshot("spec_pkg2", "SpecTestMod::Checker", "opt_set", false, mrb, captured2, tf.Methods["SpecTestMod::Checker#opt_set"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok2 || minA2 != 1 || maxA2 != 2 {
		t.Fatalf("expected opt_set ok=true arity=1..2, got ok=%v arity=%d..%d", ok2, minA2, maxA2)
	}
	if !strings.Contains(code2, "pure.SpecSetIV") || !strings.Contains(code2, "pure.SpecString") || !strings.Contains(code2, "pure.SpecArray") || !strings.Contains(code2, "pure.SpecHash") {
		t.Fatalf("expected optional/literal/iv helpers in opt_set:\n%s", code2)
	}

	m3, _ := mrb.FindMethod(cls, mrb.Intern("with_kw"))
	captured3 := pure.DumpIrep(mrb, m3.Proc.Irep(), pure.DumpDebugInfo, "")
	code3, minA3, maxA3, kw3, _, ok3, err := CompileSpecializedSnapshot("spec_pkg3", "SpecTestMod::Checker", "with_kw", false, mrb, captured3, tf.Methods["SpecTestMod::Checker#with_kw"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok3 || minA3 != 1 || maxA3 != 1 || !kw3 {
		t.Fatalf("expected with_kw ok=true arity=1..1 kw=true, got ok=%v arity=%d..%d kw=%v", ok3, minA3, maxA3, kw3)
	}
	if !strings.Contains(code3, "pure.SpecCloneKw") || !strings.Contains(code3, "pure.SpecKwTake") || !strings.Contains(code3, "pure.SpecKwHas") {
		t.Fatalf("expected kw helpers in with_kw:\n%s", code3)
	}

	m4, _ := mrb.FindMethod(cls, mrb.Intern("with_yield"))
	captured4 := pure.DumpIrep(mrb, m4.Proc.Irep(), pure.DumpDebugInfo, "")
	code4, minA4, maxA4, _, blk4, ok4, err := CompileSpecializedSnapshot("spec_pkg4", "SpecTestMod::Checker", "with_yield", false, mrb, captured4, tf.Methods["SpecTestMod::Checker#with_yield"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok4 || minA4 != 1 || maxA4 != 1 || !blk4 {
		t.Fatalf("expected with_yield ok=true arity=1..1 blk=true, got ok=%v arity=%d..%d blk=%v", ok4, minA4, maxA4, blk4)
	}
	if !strings.Contains(code4, "pure.SpecBlkPush") || !strings.Contains(code4, "pure.SpecBlkCall") {
		t.Fatalf("expected block helpers in with_yield:\n%s", code4)
	}

	m5, _ := mrb.FindMethod(cls, mrb.Intern("with_blk"))
	captured5 := pure.DumpIrep(mrb, m5.Proc.Irep(), pure.DumpDebugInfo, "")
	code5, minA5, maxA5, _, blk5, ok5, err := CompileSpecializedSnapshot("spec_pkg5", "SpecTestMod::Checker", "with_blk", false, mrb, captured5, tf.Methods["SpecTestMod::Checker#with_blk"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok5 || minA5 != 2 || maxA5 != 2 || !blk5 {
		t.Fatalf("expected with_blk ok=true arity=2..2 blk=true, got ok=%v arity=%d..%d blk=%v", ok5, minA5, maxA5, blk5)
	}
	if !strings.Contains(code5, "r[3] = pure.SpecBlkPush(blk)") {
		t.Fatalf("expected r[3] = pure.SpecBlkPush(blk) in with_blk:\n%s", code5)
	}

	m6, _ := mrb.FindMethod(cls, mrb.Intern("safe_call"))
	captured6 := pure.DumpIrep(mrb, m6.Proc.Irep(), pure.DumpDebugInfo, "")
	code6, minA6, maxA6, _, _, ok6, err := CompileSpecializedSnapshot("spec_pkg6", "SpecTestMod::Checker", "safe_call", false, mrb, captured6, tf.Methods["SpecTestMod::Checker#safe_call"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok6 || minA6 != 1 || maxA6 != 1 {
		img6, _ := pure.ReadIrep(mrb, captured6)
		for pc := 0; img6 != nil && pc < len(img6.Irep.Iseq); {
			in := pure.Decode(img6.Irep.Iseq, pc)
			t.Logf("pc=%d op=%v A=%d B=%d C=%d", pc, in.Op, in.A, in.B, in.C)
			pc = in.Next
		}
		if img6 != nil {
			t.Logf("catch=%+v", img6.Irep.Catch)
		}
		t.Fatalf("expected safe_call ok=true arity=1..1, got ok=%v arity=%d..%d", ok6, minA6, maxA6)
	}
	if !strings.Contains(code6, "pure.SpecPopExc") || !strings.Contains(code6, "pure.SpecRescueMatch") {
		t.Fatalf("expected rescue helpers in safe_call:\n%s", code6)
	}

	m7, _ := mrb.FindMethod(cls, mrb.Intern("greet"))
	captured7 := pure.DumpIrep(mrb, m7.Proc.Irep(), pure.DumpDebugInfo, "")
	code7, minA7, maxA7, _, _, ok7, err := CompileSpecializedSnapshot("spec_pkg7", "SpecTestMod::Checker", "greet", false, mrb, captured7, tf.Methods["SpecTestMod::Checker#greet"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok7 || minA7 != 1 || maxA7 != 1 {
		t.Fatalf("expected greet ok=true arity=1..1, got ok=%v arity=%d..%d", ok7, minA7, maxA7)
	}
	if !strings.Contains(code7, "pure.SpecSuper") {
		t.Fatalf("expected SpecSuper in greet:\n%s", code7)
	}

	m8, _ := mrb.FindMethod(cls, mrb.Intern("fwd"))
	captured8 := pure.DumpIrep(mrb, m8.Proc.Irep(), pure.DumpDebugInfo, "")
	code8, minA8, maxA8, kw8, blk8, ok8, err := CompileSpecializedSnapshot("spec_pkg8", "SpecTestMod::Checker", "fwd", false, mrb, captured8, tf.Methods["SpecTestMod::Checker#fwd"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok8 || minA8 != 0 || maxA8 != 14 || !kw8 || !blk8 {
		img8, _ := pure.ReadIrep(mrb, captured8)
		for pc := 0; img8 != nil && pc < len(img8.Irep.Iseq); {
			in := pure.Decode(img8.Irep.Iseq, pc)
			t.Logf("pc=%d op=%v A=%d B=%d C=%d", pc, in.Op, in.A, in.B, in.C)
			pc = in.Next
		}
		t.Fatalf("expected fwd ok=true arity=0..14 kw=true blk=true, got ok=%v arity=%d..%d kw=%v blk=%v", ok8, minA8, maxA8, kw8, blk8)
	}
	if !strings.Contains(code8, "pure.SpecSendSplat") || !strings.Contains(code8, "pure.SpecArray") || !strings.Contains(code8, "pure.BoolValue(blk != nil)") {
		t.Fatalf("expected SpecSendSplat, SpecArray, and block_given? inline in fwd:\n%s", code8)
	}

	m9, _ := mrb.FindMethod(cls, mrb.Intern("double_all"))
	captured9 := pure.DumpIrep(mrb, m9.Proc.Irep(), pure.DumpDebugInfo, "")
	code9, minA9, maxA9, _, _, ok9, err := CompileSpecializedSnapshot("spec_pkg9", "SpecTestMod::Checker", "double_all", false, mrb, captured9, tf.Methods["SpecTestMod::Checker#double_all"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok9 || minA9 != 1 || maxA9 != 1 {
		t.Fatalf("expected double_all ok=true arity=1..1, got ok=%v arity=%d..%d", ok9, minA9, maxA9)
	}
	if !strings.Contains(code9, "pure.SpecMakeBlock") {
		t.Fatalf("expected SpecMakeBlock in double_all:\n%s", code9)
	}

	m10, _ := mrb.FindMethod(cls, mrb.Intern("add_all"))
	captured10 := pure.DumpIrep(mrb, m10.Proc.Irep(), pure.DumpDebugInfo, "")
	code10, minA10, maxA10, _, _, ok10, err := CompileSpecializedSnapshot("spec_pkg10", "SpecTestMod::Checker", "add_all", false, mrb, captured10, tf.Methods["SpecTestMod::Checker#add_all"])
	if err != nil {
		t.Fatal(err)
	}
	if !ok10 || minA10 != 2 || maxA10 != 2 {
		t.Fatalf("expected add_all ok=true arity=2..2, got ok=%v arity=%d..%d", ok10, minA10, maxA10)
	}
	if !strings.Contains(code10, "pure.SpecMakeBlockEnv") {
		t.Fatalf("expected SpecMakeBlockEnv in add_all:\n%s", code10)
	}
}

func TestCompileSpecializedSnapshotMutableBlocks(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	src := `
module SpecMutMod
  class Counter
    def sum_with_each(arr)
      total = 0
      arr.each { |x| total += x }
      total
    end

    def late_write(arr)
      offset = 1
      fn = ->(x) { x + offset }
      offset = 10
      arr.map(&fn)
    end

    def make_adder(start)
      acc = start
      ->(d) { acc += d }
    end
  end
end
`
	cmrb := oruby.MrbOpen()
	defer cmrb.Close()
	r := NewDependencyResolver(cmrb, nil)
	irep, err := r.compileSource(src, "spec_mut.rb", 1)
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
	cls := mrb.ClassGetUnder(mrb.ClassGet("SpecMutMod"), "Counter")
	for _, tc := range []struct {
		name string
		minA int
		maxA int
	}{
		{"sum_with_each", 1, 1},
		{"late_write", 1, 1},
		{"make_adder", 1, 1},
	} {
		m, _ := mrb.FindMethod(cls, mrb.Intern(tc.name))
		captured := pure.DumpIrep(mrb, m.Proc.Irep(), pure.DumpDebugInfo, "")
		code, minA, maxA, _, _, ok, err := CompileSpecializedSnapshot("spec_mut_"+tc.name, "SpecMutMod::Counter", tc.name, false, mrb, captured, pure.MethodTypeFeedback{})
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !ok || minA != tc.minA || maxA != tc.maxA {
			t.Fatalf("%s: ok=%v arity=%d..%d, want true %d..%d", tc.name, ok, minA, maxA, tc.minA, tc.maxA)
		}
		if !strings.Contains(code, "pure.SpecMakeSharedBlock") {
			t.Fatalf("%s: expected SpecMakeSharedBlock in:\n%s", tc.name, code)
		}
	}
}

func TestCompileSpecializedSnapshotExpandedOpcodes(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	src := `
module SpecExpMod
  class Holder
    @@count = 1
    def wide_and_dirty(a, b, c, d, e, f = 1)
      @last = a + b + c + d + e + f
      @@count = @@count + 1
      SpecExpMod::Holder.name.size + 1
    end
  end
end
`
	cmrb := oruby.MrbOpen()
	defer cmrb.Close()
	r := NewDependencyResolver(cmrb, nil)
	irep, err := r.compileSource(src, "spec_exp.rb", 1)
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
	cls := mrb.ClassGetUnder(mrb.ClassGet("SpecExpMod"), "Holder")
	m, _ := mrb.FindMethod(cls, mrb.Intern("wide_and_dirty"))
	captured := pure.DumpIrep(mrb, m.Proc.Irep(), pure.DumpDebugInfo, "")
	code, minA, maxA, _, _, ok, err := CompileSpecializedSnapshot("spec_exp", "SpecExpMod::Holder", "wide_and_dirty", false, mrb, captured, pure.MethodTypeFeedback{})
	if err != nil {
		t.Fatal(err)
	}
	if !ok || minA != 5 || maxA != 6 {
		t.Fatalf("ok=%v arity=%d..%d, want true 5..6", ok, minA, maxA)
	}
	if !strings.Contains(code, "pure.SpecGetCV") || !strings.Contains(code, "pure.SpecSetCV") || !strings.Contains(code, "pure.SpecGetMCnstOrRaise") {
		t.Fatalf("expected SpecGetCV/SpecSetCV/SpecGetMCnstOrRaise in:\n%s", code)
	}
}
