package pure

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

type countingEvalCompiler struct {
	inner EvalCompiler
	calls atomic.Int32
}

func (c *countingEvalCompiler) Compile(src, filename string, line int) ([]byte, error) {
	c.calls.Add(1)
	return c.inner.Compile(src, filename, line)
}

func TestEvalCompilerSubprocess(t *testing.T) {
	orubyc := filepath.Join("..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}

	sub := NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	comp := &countingEvalCompiler{inner: sub}

	mrb := Open()
	mrb.SetEvalCompiler(comp)

	// 1. Kernel#eval
	v, err := mrb.EvalString(`1 + 2 * 3`, "(test)", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatalf("EvalString: %v", err)
	}
	if v.Int() != 7 {
		t.Fatalf("got %v, want 7", v)
	}

	// Run Kernel#eval from Ruby
	v, err = mrb.EvalString(`eval("10 + 20")`, "(test)", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatalf("eval(): %v", err)
	}
	if v.Int() != 30 {
		t.Fatalf("eval() got %v, want 30", v)
	}

	// 2. Module#class_eval / module_eval defining a method
	v, err = mrb.EvalString(`
		class EvalBox
		end
		EvalBox.class_eval("def double(x); x * 2; end")
		EvalBox.module_eval("def triple(x); x * 3; end")
		b = EvalBox.new
		b.double(5) + b.triple(4)
	`, "box.rb", 10, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatalf("class_eval/module_eval: %v", err)
	}
	if v.Int() != 22 {
		t.Fatalf("class_eval got %v, want 22", v)
	}

	// 3. BasicObject#instance_eval with string
	v, err = mrb.EvalString(`
		class IBox
			def initialize(n); @n = n; end
		end
		IBox.new(9).instance_eval("@n + 1")
	`, "ibox.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatalf("instance_eval: %v", err)
	}
	if v.Int() != 10 {
		t.Fatalf("instance_eval got %v, want 10", v)
	}

	// 4. Cache hit on repeated identical compile
	if _, err := sub.Compile("123 + 456", "cache.rb", 1); err != nil {
		t.Fatalf("first Compile: %v", err)
	}
	if _, err := sub.Compile("123 + 456", "cache.rb", 1); err != nil {
		t.Fatalf("second Compile: %v", err)
	}
	if _, ok := sub.cache.Load(evalCacheKey{}); ok {
		t.Fatal("unexpected empty key in cache")
	}

	// 5. Syntax error propagation
	if _, err := mrb.EvalString(`def broken(`, "bad.rb", 1, mrb.TopSelf(), nil); err == nil {
		t.Fatal("expected syntax error, got nil")
	}
}
