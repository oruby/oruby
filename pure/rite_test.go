package pure

import (
	"bytes"
	"strings"
	"testing"
)

const sample = `
def fib(n)
  n < 2 ? n : fib(n-1) + fib(n-2)
end
class Foo
  def initialize(x, y = 2, *r, k: 1, **kw, &b); @x = x + y; end
  def each; yield @x; yield 2.5; end
end
a = [1, "s\n\0", :sym, 1.5, 10**20, 123456789012, -70000, 1e100]
Foo.new(1).each { |v| a << v }
begin
  raise "x"
rescue => e
  a << e.message
ensure
  a << :ens
end
h = {a: 1, "b" => [2, 3], 4 => nil}
x = 100_000_000_000_000_000_000_000
puts fib(20), a.inspect, h, x
`

func TestLoadDumpRoundTrip(t *testing.T) {
	for _, debug := range []bool{false, true} {
		bin := compile(t, sample, debug)
		st := newSymbolTable()
		lb, err := ReadIrep(st, bin)
		if err != nil {
			t.Fatalf("debug=%v: %v", debug, err)
		}
		flags := 0
		if debug {
			flags = DumpDebugInfo
		}
		out := DumpIrep(st, lb.Irep, flags, lb.Header.CompilerName+lb.Header.CompilerVersion)
		if !bytes.Equal(out, bin) {
			for i := range min(len(out), len(bin)) {
				if out[i] != bin[i] {
					t.Fatalf("debug=%v: dump differs at byte %d of %d/%d", debug, i, len(out), len(bin))
				}
			}
			t.Fatalf("debug=%v: dump size %d, mrbc %d", debug, len(out), len(bin))
		}
	}
}

func TestDecodeAndLines(t *testing.T) {
	bin := compile(t, sample, true)
	st := newSymbolTable()
	lb, err := ReadIrep(st, bin)
	if err != nil {
		t.Fatal(err)
	}
	var walk func(ir *Irep)
	n := 0
	walk = func(ir *Irep) {
		for pc := 0; pc < len(ir.Iseq); {
			in := Decode(ir.Iseq, pc)
			if in.Invalid {
				t.Fatalf("invalid instruction at %d: %v", pc, in.Op)
			}
			if ir.Line(pc) <= 0 {
				t.Errorf("no line for pc %d", pc)
			}
			pc = in.Next
			n++
		}
		for _, c := range ir.Reps {
			walk(c)
		}
	}
	walk(lb.Irep)
	if n < 50 {
		t.Fatalf("decoded only %d instructions", n)
	}
	var sb strings.Builder
	CodeDump(&sb, st, lb.Irep)
	if !strings.Contains(sb.String(), "SSEND") || !strings.Contains(sb.String(), ":fib") {
		t.Errorf("codedump:\n%s", sb.String())
	}
}
