package pure

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestEvalGeneratorsSeeStableInstanceMethods(t *testing.T) {
	for range 2 {
		mrb := Open()
		t.Cleanup(mrb.Close)
		mod := mrb.DefineModule("EvalMethodOrder")
		for _, name := range []string{"zulu", "beta", "alpha"} {
			mod.DefineMethodV(name, func(*MrbState, Value) Value { return nilValue }, ArgsNone())
		}
		for range 16 {
			value, err := mrb.Funcall(mod.Value(), "public_instance_methods", falseValue)
			if err != nil {
				t.Fatal(err)
			}
			methods := RArraySlice(value)
			if len(methods) != 3 || mrb.Name(methods[0].Sym()) != "alpha" ||
				mrb.Name(methods[1].Sym()) != "beta" || mrb.Name(methods[2].Sym()) != "zulu" {
				t.Fatalf("public_instance_methods(false) = %v", methods)
			}
		}
	}
}

func TestReadEvalCache(t *testing.T) {
	orubyc := filepath.Join("..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	const script = `def assigned; x = 10; eval("x += 5"); x; end; assigned`
	run := func(compiler EvalCompiler) {
		t.Helper()
		mrb := Open()
		defer mrb.Close()
		mrb.SetEvalCompiler(compiler)
		got, err := mrb.EvalString(script, "cached.rb", 1, mrb.TopSelf(), nil)
		if err != nil || got.Int() != 15 {
			t.Fatalf("scoped eval = %v, %v, want 15", got, err)
		}
	}
	sub := NewSubprocessEvalCompiler(orubyc)
	run(sub)
	var buffer bytes.Buffer
	if err := sub.WriteCache(&buffer); err != nil {
		t.Fatal(err)
	}
	if err := sub.Close(); err != nil {
		t.Fatal(err)
	}
	cache, err := ReadEvalCache(&buffer)
	if err != nil {
		t.Fatal(err)
	}
	run(cache)
	if _, err := cache.Compile(script, "cached.rb", 2); err == nil {
		t.Fatal("expected a cache miss at a different line")
	}
	if _, err := cache.CompileWithLocals(script, "cached.rb", 1, [][]string{{"other"}}); err == nil {
		t.Fatal("expected a cache miss with different lexical locals")
	}
}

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

// TestEvalThroughSendEscapesBlock: eval reached through __send__ reads an
// &b the static analysis (blockParamSafe) took for handed on, and stores it
// where no return escapes it. eval escapes the caller's env and the blocks
// in it (evalFromRubyCaller); without that the Proc kept first is a recycled
// one (a missed escape under -tags pure_lazycheck).
func TestEvalThroughSendEscapesBlock(t *testing.T) {
	orubyc := filepath.Join("..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	v, err := mrb.EvalString(`
		def m2(&b)
			__send__(:eval, "$kept = b")
			nil
		end
		def mk(v)
			m2 { v }
			nil
		end
		mk(41)
		p1 = $kept
		mk(7)
		p2 = $kept
		[p1.call, p2.call].inspect
	`, "send_eval.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := mrb.String(v); got != "[41, 7]" {
		t.Fatalf("got %s, want [41, 7]", got)
	}
}

func TestEvalReadsAndWritesCallerLocals(t *testing.T) {
	orubyc := filepath.Join("..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	v, err := mrb.EvalString(`
		def outer
		  x = 40
		  [1].each { |n| eval("x += n") }
		  p = eval("-> { x }")
		  x += 1
		  p
		end
		outer.call
	`, "eval_locals.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if v.Int() != 42 {
		t.Fatalf("got %v, want 42", v)
	}
}

// TestClassEvalSeesCallerLocals: class_eval and instance_eval of a string
// read and update the calling method's locals, define into the target class,
// and run Faraday's memoized pattern, as MRI 4.1: [6, 10, 11, 8, 7, 3].
func TestClassEvalSeesCallerLocals(t *testing.T) {
	orubyc := filepath.Join("..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	v, err := mrb.EvalString(`def m(key) = Class.new.class_eval("key + 1")
def n(key) = Object.new.instance_eval("key * 2")
def o(v); Class.new.class_eval("v = v + 10"); v; end
class Opts < Struct
  def self.memoized(key)
    class_eval <<-RUBY, __FILE__, __LINE__ + 1
      remove_method(key) if method_defined?(key, false)
      def #{key}() self[:#{key}] * 2; end
    RUBY
  end
end
P = Opts.new(:a)
P.memoized(:a)
c = Class.new
c.class_eval("def x = 7; K = 3")
[m(5), n(5), o(1), P.new(4).a, c.new.x, c::K].inspect
`, "ce.rb", 1, mrb.TopSelf(), nil)
	if err != nil || mrb.String(v) != "[6, 10, 11, 8, 7, 3]" {
		t.Fatalf("got %v, %v", mrb.String(v), err)
	}
}

// The eval recorder takes a class_eval string evaluated in a frame with
// locals only when the string does not depend on that frame; a compiled
// entry for it is used only from a frame with the same local names.
func TestEvalRecorderSkipsCallerLocals(t *testing.T) {
	orubyc := filepath.Join("..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	var got, scopes []string
	EvalRecorderLocals = func(src, file string, line int, scope string) {
		if file == "r.rb" {
			got, scopes = append(got, src), append(scopes, scope)
		}
	}
	defer func() { EvalRecorderLocals = nil }()
	_, err := mrb.EvalString(`def gen(klass, key)
  klass.class_eval("def #{key} = 1", "r.rb", 1)
  klass.class_eval("def b = key", "r.rb", 2)
  klass.class_eval("[1].map { |x| x.to_s + key.to_s }", "r.rb", 3)
  klass.class_eval("[1].map { |x| x + 1 }", "r.rb", 4)
  klass.class_eval("binding", "r.rb", 5)
  klass.class_eval("key = 3", "r.rb", 6)
  klass.class_eval("send(:binding)", "r.rb", 7)
  klass.class_eval("block_given?", "r.rb", 8)
  klass.class_eval("$~", "r.rb", 9)
  klass.class_eval("[2].map { |x| x * 3 }", "r.rb", 10)
end
gen(Class.new, :a)
`, "rec.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// "def b = key" calls a method key: a def body has no outer locals
	want := []string{"def a = 1", "def b = key", "[1].map { |x| x + 1 }", "[2].map { |x| x * 3 }"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("recorded %q, want %q", got, want)
	}
	EvalRecorderLocals = nil
	// a compiled entry for line 10, keyed with gen's locals
	marker := mrb.Intern("compiled")
	mrb.AotSetCompiledEvals(map[uint64]AotFunc{
		AotEvalKeyScoped("[2].map { |x| x * 3 }", "r.rb", 10, scopes[3]): func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, up *AotEnv) (Value, error) {
			return SymbolValue(marker), nil
		},
	})
	v, err := mrb.EvalString(`def same(klass, key) = klass.class_eval("[2].map { |x| x * 3 }", "r.rb", 10)
def other(klass, x2) = klass.class_eval("[2].map { |x| x * 3 }", "r.rb", 10)
[same(Class.new, 1), other(Class.new, 1)].inspect
`, "rec2.rb", 1, mrb.TopSelf(), nil)
	if err != nil || mrb.String(v) != "[:compiled, [6]]" {
		t.Fatalf("got %v, %v", mrb.String(v), err)
	}
}
