package pure

import "testing"

// aotHelperTests are programs with the helper calls oruby's source rewrite
// (prism.go) makes, which compiled code calls directly. MRI has no such
// helpers: they are not in runTests.
var aotHelperTests = []struct{ name, src, want string }{
	{"helper-literal-freeze", `
def lit = ::Kernel.__oruby_literal_freeze("lit") { |s| s.freeze }
def dyn(x) = ::Kernel.__oruby_literal_freeze("a#{x}b") { |s| s.freeze }
def in_block = [1, 2].map { |i| ::Kernel.__oruby_literal_freeze("in") { |s| s.freeze } + i.to_s }
def pick(c) = ::Kernel.__oruby_literal_freeze(c ? "yes" : "no") { |s| s.freeze }
3.times { p [lit, lit.frozen?] if _1 == 2 }
p dyn(1), dyn(2), dyn(3).frozen?, in_block, pick(true), pick(false), pick(nil).frozen?
begin; lit << "x"; rescue => e; p e.class; end
class String
  def freeze = "redefined #{self}"
end
p lit, dyn(4), in_block, pick(true)
class String
  def freeze = raise(ArgumentError, "no")
end
def rescued = ::Kernel.__oruby_literal_freeze("r") { |s| s.freeze } rescue $!.message
p rescued
`, `["lit", true]
"a1b"
"a2b"
true
["in1", "in2"]
"yes"
"no"
true
FrozenError
"redefined lit"
"redefined a4b"
["redefined in1", "redefined in2"]
"redefined yes"
"no"
`},
	{"helper-relit", `
$n = 0
def big = (::Kernel.__oruby_relit(103159589209378404) || ::Kernel.__oruby_relit_set(103159589209378404, ($n += 1; [$n].freeze)))
def small = (::Kernel.__oruby_relit(77) || ::Kernel.__oruby_relit_set(77, ($n += 1; "s#{$n}")))
def small2 = ::Kernel.__oruby_relit(77)
def never = [::Kernel.__oruby_relit(78), ::Kernel.__oruby_relit(1 << 40)]
a = big
GC.start
20000.times { "x" + "y" }
p a, big, big.equal?(a), small, small, small2, never, $n
`, `[1]
[1]
true
"s2"
"s2"
"s2"
[nil, nil]
2
`},
	{"helper-ary-of", `
class Ary; def to_ary = [7, 8]; end
class NilAry; def to_ary = nil; end
class BadAry; def to_ary = 5; end
def two(v)
  a, b = ::Kernel.__oruby_ary_of(v)
  c, *d = ::Kernel.__oruby_masgn_ary((v))
  [a, b, c, d]
end
p two([1, 2, 3]), two(4), two(nil), two(Ary.new), two([[1, 2], 3])
p two(NilAry.new).map(&:class)
begin; two(BadAry.new); rescue TypeError => e; puts e.message; end
def nested(v) = ::Kernel.__oruby_ary_of(::Kernel.__oruby_ary_of(v)[0])
p nested([[1, 2]]), nested([3]), nested(9)
`, `[1, 2, 1, [2, 3]]
[4, nil, 4, []]
[nil, nil, nil, []]
[7, 8, 7, [8]]
[[1, 2], 3, [1, 2], [3]]
[NilAry, NilClass, NilAry, Array]
can't convert BadAry into Array (BadAry#to_ary gives Integer)
[1, 2]
[3]
[9]
`},
	{"helper-kwsplat", `
class H; def to_hash = {z: 1}; end
class BadH; def to_hash = 1; end
def h(v) = ::Kernel.__oruby_kwsplat(v)
p h({a: 1}), h(nil), h(H.new)
[3, BadH.new].each { |v| begin; h(v); rescue TypeError => e; puts e.message; end }
`, `{a: 1}
{}
{z: 1}
no implicit conversion of Integer into Hash
can't convert BadH into Hash
`},
	{"helper-defined-ivar", `
class D
  def initialize = @a = nil
  def a = __defined_ivar?(:@a)
  def b = __defined_ivar?(:@b) ? 1 : 2
  def c = [1].map { __defined_ivar?(:@a) }
end
d = D.new
p d.a, d.b, d.c
`, `"instance-variable"
2
["instance-variable"]
`},
}

// The interpreter's answers, that the compiled programs must give too
// (TestAOTPrograms).
func TestHelperPrograms(t *testing.T) {
	for _, tc := range aotHelperTests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := run(t, tc.src)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}
