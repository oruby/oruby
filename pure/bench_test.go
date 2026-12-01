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

// Recursive self-calls: one call site, one receiver class.
func BenchmarkFib25(b *testing.B) {
	benchProgram(b, `def fib(n) = n < 2 ? n : fib(n-1) + fib(n-2); fib(25)`)
}

// Calls that resolve far up the ancestry (a module included into a base
// class, three subclasses down) and calls into Kernel/Object.
func BenchmarkDeepDispatch(b *testing.B) {
	benchProgram(b, `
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
`)
}

// Objects: allocation, instance variables, attr_reader, a user operator.
func BenchmarkObjects(b *testing.B) {
	benchProgram(b, `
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
`)
}

// Blocks yielded from Go methods (Array#each, Integer#times).
func BenchmarkBlocks(b *testing.B) {
	benchProgram(b, `
a = Array.new(1000) { |i| i }
s = 0
20.times { a.each { |x| s += x } }
s
`)
}
