package pure

import (
	"bytes"
	"testing"
)

// benchProgram compiles src once and runs it b.N times in one state.
func benchProgram(b *testing.B, src string) {
	t := &testing.T{}
	bin := compile(t, src, false)
	if t.Failed() {
		b.Skip("mrbc not available")
	}
	mrb := Open()
	defer mrb.Close()
	var out bytes.Buffer
	mrb.Stdout = &out
	lb, err := ReadIrep(mrb.SymbolTable, bin)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := mrb.RunIrep(lb.Irep); err != nil {
			b.Fatal(err)
		}
	}
}

// benchPrograms are the benchmark programs, shared with the AOT benchmark
// (aot_test.go).
var benchPrograms = []struct{ name, src string }{
	// Recursive self-calls: one call site, one receiver class.
	{"Fib25", `def fib(n) = n < 2 ? n : fib(n-1) + fib(n-2); fib(25)`},
	// Calls that resolve far up the ancestry (a module included into a base
	// class, three subclasses down) and calls into Kernel/Object.
	{"DeepDispatch", `
module Helpers; def helper(x) = x + 1; end
class Base; include Helpers; end
class A < Base; end
class B < A; end
class C < B
  def run(n)
    i = 0
    s = 0
    while i < n
      s = helper(s)
      s += 1 if nil?
      i += 1
    end
    s
  end
end
C.new.run(100_000)
`},
	// Objects: allocation, instance variables, attr_reader, a user operator.
	{"Objects", `
class Point
  attr_reader :x, :y
  def initialize(x, y)
    @x = x
    @y = y
  end
  def +(o) = Point.new(@x + o.x, @y + o.y)
  def dist2 = @x * @x + @y * @y
end
acc = Point.new(0, 0)
step = Point.new(1, 2)
i = 0
while i < 20_000
  acc = acc + step
  i += 1
end
acc.dist2
`},
	// An options Hash per call: built from a literal, read by Symbol.
	{"HashSymbols", `
def opts(o) = o[:a] + o[:b] + (o[:c] || 0)
i = 0
s = 0
while i < 20_000
  s += opts({a: i, b: 1, c: 2})
  i += 1
end
s
`},
	// Counting words: String keys, a default value.
	{"HashStrings", `
words = %w[apple banana cherry apple date elderberry fig grape apple banana kiwi lemon]
c = Hash.new(0)
i = 0
while i < 20_000
  c[words[i % 12]] += 1
  i += 1
end
c["apple"]
`},
	// Blocks yielded from Go methods (Array#each, Integer#times).
	{"Blocks", `
a = Array.new(1000) { |i| i }
s = 0
20.times { a.each { |x| s += x } }
s
`},
}

func benchNamed(b *testing.B, name string) {
	for _, p := range benchPrograms {
		if p.name == name {
			benchProgram(b, p.src)
			return
		}
	}
	b.Fatalf("no benchmark program %s", name)
}

func BenchmarkFib25(b *testing.B)        { benchNamed(b, "Fib25") }
func BenchmarkDeepDispatch(b *testing.B) { benchNamed(b, "DeepDispatch") }
func BenchmarkObjects(b *testing.B)      { benchNamed(b, "Objects") }
func BenchmarkBlocks(b *testing.B)       { benchNamed(b, "Blocks") }
func BenchmarkHashSymbols(b *testing.B)  { benchNamed(b, "HashSymbols") }
func BenchmarkHashStrings(b *testing.B)  { benchNamed(b, "HashStrings") }
