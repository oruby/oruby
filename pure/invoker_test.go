package pure

import (
	"bytes"
	"strings"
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
		if cd := mrb.irepCode(ir); cd != nil {
			for i, in := range cd.insns {
				op, x := in.op(), in.x()
				if op == opWide {
					w := &cd.sc.wide[in.wideIdx()]
					op, x = w.op, w.x
				}
				if !isSendOp(op) || x < 0 {
					continue
				}
				cc := &cd.sites[x]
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

func TestMoveSendPreservesDispatch(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	const method = "__move_send_probe"
	returning := func(n int64) MrbFuncV {
		return func(*MrbState, Value) Value { return IntValue(n) }
	}
	mrb.DefineMethodV(mrb.ObjectClass(), method, returning(1), ArgsNone())
	mrb.DefineMethodV(mrb.integerClass, method, returning(2), ArgsNone())
	irep := func(cond Opcode) *Irep {
		return &Irep{Nlocals: 1, Nregs: 5, Syms: []MrbSym{mrb.Intern(method)}, Iseq: []byte{
			byte(OpLOADI_5), 2,
			byte(cond), 3,
			byte(OpJMPIF), 3, 0, 3,
			byte(OpMOVE), 2, 0,
			byte(OpSEND0), 2, 0,
			byte(OpRETURN), 2,
		}}
	}
	run := func(ir *Irep, want int64) {
		t.Helper()
		if decoded := ir.decoded(mrb).insns[3].op(); decoded != opMoveSend0 {
			t.Fatalf("decoded %v, want opMoveSend0", decoded)
		}
		v, err := mrb.RunIrep(ir)
		if err != nil || !v.IsInt() || v.Int() != want {
			t.Fatalf("RunIrep = %v, %v, want %d", v, err, want)
		}
	}
	normal := irep(OpLOADFALSE)
	run(normal, 1)
	run(normal, 1)
	mrb.DefineMethodV(mrb.ObjectClass(), method, returning(3), ArgsNone())
	run(normal, 3)
	run(irep(OpLOADTRUE), 2)
	mrb.DefineMethodV(mrb.ObjectClass(), method, func(m *MrbState, _ Value) Value {
		return m.Raise(m.runtimeError, "move/send error")
	}, ArgsNone())
	if _, err := mrb.RunIrep(normal); err == nil {
		t.Fatal("fused send lost the callee exception")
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
		if cd := mrb.irepCode(ir); cd != nil {
			for _, in := range cd.insns {
				if in.op() == opCmpJmpIf || in.op() == opCmpJmpNot {
					fused++
				}
				if in.op() == opMoveCmpImm {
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

func TestPolymorphicInlineCache(t *testing.T) {
	bin := compile(t, `
class A; def val(x) = x + 1; end
class B; def val(x) = x + 2; end
class C; def val(x) = x + 3; end
class D; def val(x) = x + 4; end

def call_poly(arr)
  s = 0
  i = 0
  while i < arr.size
    s += arr[i].val(10)
    i += 1
  end
  s
end

objs = [A.new, B.new, C.new, D.new]
r1 = call_poly(objs)
class C; def val(x) = x + 30; end
r2 = call_poly(objs)
[r1, r2]
`, false)
	mrb := Open()
	defer mrb.Close()
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		t.Fatal(err)
	}
	v, err := mrb.RunIrep(lb.Irep)
	if err != nil {
		t.Fatal(err)
	}
	got := mrb.inspectString(v)
	if got != "[50, 77]" {
		t.Fatalf("got %s, want [50, 77]", got)
	}
	// Verify call_poly's .val site populated a 4-way PIC (primary + 3 secondary).
	var picLen uint8
	for _, rep := range lb.Irep.Reps {
		if cd := mrb.irepCode(rep); cd != nil {
			for _, s := range cd.sites {
				if mrb.Name(s.mid) == "val" && s.ext != nil {
					picLen = s.ext.picLen
				}
			}
		}
	}
	if picLen != 3 {
		t.Fatalf("picLen = %d, want 3", picLen)
	}
}

func TestBlockSendCache(t *testing.T) {
	bin := compile(t, `
class BHost
  def twice(x)
    yield(x) + yield(x + 1)
  end
  def call_priv(x)
    priv(x) { |v| v * 2 }
  end
  private
  def priv(x) = yield(x) + 1
end

h = BHost.new
a = 0
3.times { a += h.twice(5) { |n| n + 1 } }
b = h.call_priv(4)
c = [1, 2, 3].map(&:to_s)
[a, b, c]
`, false)
	mrb := Open()
	defer mrb.Close()
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		t.Fatal(err)
	}
	v, err := mrb.RunIrep(lb.Irep)
	if err != nil {
		t.Fatal(err)
	}
	got := mrb.inspectString(v)
	if got != "[39, 9, [\"1\", \"2\", \"3\"]]" {
		t.Fatalf("got %s, want [39, 9, [\"1\", \"2\", \"3\"]]", got)
	}
	var sawIrepBlk, sawGoBlk bool
	var walk func(ir *Irep)
	walk = func(ir *Irep) {
		if cd := mrb.irepCode(ir); cd != nil {
			for _, s := range cd.sites {
				switch mrb.Name(s.mid) {
				case "twice":
					if s.invoke != nil {
						sawIrepBlk = true
					}
				case "times":
					if s.invoke != nil {
						sawGoBlk = true
					}
				}
			}
		}
		for _, c := range ir.Reps {
			walk(c)
		}
	}
	walk(lb.Irep)
	if !sawIrepBlk || !sawGoBlk {
		t.Fatalf("expected cached block invokers (irep=%v, go=%v)", sawIrepBlk, sawGoBlk)
	}
}

// A splatted call (opSplatSend) lays the elements out as positional
// arguments only within the caller's registers: a frameless Go method that
// calls back into Ruby pushes that frame right above them, and must still
// read the arguments it was given.
func TestSplatSendArgsSurviveCallback(t *testing.T) {
	bin := compile(t, `
class T
  def initialize(s) = @s = s
  def to_s
    a, b, c, d = 1, 2, 3, 4
    [a, b, c, d].sum.to_s + @s
  end
end
def f(a) = cb_join(*a)
def g(a) = Object.cb_join(*a)
3.times { p f([T.new("a"), T.new("b"), T.new("c"), T.new("d")]) }
3.times { p g([T.new("x"), T.new("y")]) }
p f([])
`, false)
	mrb := Open()
	defer mrb.Close()
	var out bytes.Buffer
	mrb.Stdout = &out
	join := func(m *MrbState, _ Value) Value {
		var s []byte
		for _, a := range m.GetArgs() {
			v, err := m.Funcall(a, "to_s")
			if err != nil {
				return m.RaiseError(err)
			}
			s = append(append(s, v.Bytes()...), ',')
		}
		return m.StrNewBytes(s)
	}
	mrb.DefineMethodV(mrb.ObjectClass(), "cb_join", join, ArgsAny())
	mrb.DefineClassMethodV(mrb.ObjectClass(), "cb_join", join, ArgsAny())
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mrb.RunIrep(lb.Irep); err != nil {
		t.Fatal(err)
	}
	if want := strings.Repeat("\"10a,10b,10c,10d,\"\n", 3) + strings.Repeat("\"10x,10y,\"\n", 3) + "\"\"\n"; out.String() != want {
		t.Fatalf("output %q, want %q", out.String(), want)
	}
}
