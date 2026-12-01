package pure

import (
	"bytes"
	"testing"
)

// The fast path must engage for plain positional calls (else it silently
// costs nothing and gains nothing), and stay off where the generic path
// has work to do.
func TestInvokersEngage(t *testing.T) {
	bin := compile(t, `
class P
  attr_accessor :w               # attr invokers: no frame
  def add(a, b) = a + b          # bytecode, required args: ENTER skipped
  def opt(a, b = 2) = a + b      # bytecode, optional: ENTER runs
  def secret = 1
  private :secret
end
o = P.new
s = 0
3.times do
  s += o.add(1, 2)               # fast: invokeIrep, skipEnter
  s += o.opt(1)                  # fast: invokeIrep
  s += [1, 2].size               # fast: invokeGo
  q = P.new                      # Class#new: invokeNew
  q.w = 4                        # attr_writer
  s += q.w                       # attr_reader
  s += o.add(*[1, 2])            # splat: generic
  begin; o.secret; rescue NoMethodError; s += 100; end   # private: generic, raises
  begin; [].size(1); rescue ArgumentError; s += 1000; end # arity: generic, raises
end
p s
`, false)
	mrb := Open()
	defer mrb.Close()
	var out bytes.Buffer
	mrb.Stdout = &out
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.RunIrep(lb.Irep); err != nil {
		t.Fatal(err)
	}
	if out.String() != "3345\n" { // MRI 4.1 prints 3345
		t.Fatalf("output %q", out.String())
	}
	got := map[string]int{}
	var walk func(ir *Irep)
	walk = func(ir *Irep) {
		if ir.code != nil {
			for i, in := range ir.code.insns {
				if !isSendOp(in.op) || in.x < 0 {
					continue
				}
				cc := &ir.code.sites[in.x]
				if !cc.picked {
					continue
				}
				name := mrb.Name(cc.mid)
				switch {
				case cc.invoke == nil:
					got[name+":generic"]++
				case cc.m.special == methodClassNew:
					got[name+":new"]++
				case cc.m.special == methodAttrReader || cc.m.special == methodAttrWriter:
					got[name+":attr"]++
				case cc.skipEnter:
					got[name+":irep-skip-enter"]++
				case cc.m.Func != nil:
					got[name+":go"]++
				default:
					got[name+":irep"]++
				}
				_ = i
			}
		}
		for _, c := range ir.Reps {
			walk(c)
		}
	}
	walk(lb.Irep)
	for _, want := range []string{"add:irep-skip-enter", "opt:irep", "size:go", "add:generic", "secret:generic", "new:new", "w:attr", "w=:attr"} {
		if got[want] == 0 {
			t.Errorf("no %s site; sites: %v", want, got)
		}
	}
}

// Decoding must fuse a comparison with the jump after it.
func TestCompareJumpFused(t *testing.T) {
	bin := compile(t, "def f(n) = n < 2 ? n : 0\ni = 0\ni += 1 while i < 3\nf(1)", false)
	mrb := Open()
	defer mrb.Close()
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.RunIrep(lb.Irep); err != nil {
		t.Fatal(err)
	}
	fused, heads := 0, 0
	var walk func(ir *Irep)
	walk = func(ir *Irep) {
		if ir.code != nil {
			for _, in := range ir.code.insns {
				if in.op == opCmpJmpIf || in.op == opCmpJmpNot {
					fused++
				}
				if in.op == opMoveCmpImm {
					heads++
				}
			}
		}
		for _, c := range ir.Reps {
			walk(c)
		}
	}
	walk(lb.Irep)
	if fused < 2 {
		t.Fatalf("fused %d compare+jump pairs, want 2 (the while and the ternary)", fused)
	}
	if heads < 1 {
		t.Fatalf("no MOVE+LOADI+compare+jump head for `n < 2`")
	}
}
