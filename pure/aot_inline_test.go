package pure

import (
	"math/big"
	"os/exec"
	"strings"
	"testing"
)

// aotInlineTest exercises what compiled code does without a call
// (aot_inline.go, AotAttr0IC, Proc#call) and every way out of it.
var aotInlineTest = struct{ name, src, want string }{"aot-inline", `
MAX = 4611686018427387903
class Site
  attr_accessor :v, :w
  attr_reader :r
  def initialize(v); @v = v; @r = v; end
  def bump; @v += 1; end
  def drop; @v -= 1; end
  def put(x); @v = x; end
  def late; @late; end
  def late!(x); @late = x; end
end
def add(a, b) = a + b
def sub(a, b) = a - b
def mul(a, b) = a * b
def cmp(a, b) = [a < b, a <= b, a > b, a >= b, a == b, a != b]
def try; yield; rescue => e; "#{e.class}: #{e.message}"; end
def read(o) = o.v
def reader(o) = o.r
def write(o, x); o.v = x; end

# Integer limits of the tagged value, and of int64
[MAX, -MAX - 1, MAX + 1, 9223372036854775807, -9223372036854775808, 0, 1, -1, 3037000500, -3037000500].each do |a|
  [1, -1, 2, MAX, -MAX - 1, 3037000500].each { |b| p [a, b, add(a, b), sub(a, b), mul(a, b), cmp(a, b)] }
end
s = Site.new(MAX); s.bump; p s.v; s.drop; p s.v
s = Site.new(-MAX - 1); s.drop; p s.v; s.bump; p s.v

# other operands at the same places
p add(1, 2.5), add(1.5, 2), add("a", "b"), add([1], [2]), sub(1.5, 0.5), mul(1e200, 1e200), mul("ab", 2), mul(0.0, -1.0)
p sub(Float::INFINITY, Float::INFINITY).nan?, add(1e-310, 1e-310), cmp(1, 1.0), cmp(2.5, 2)
p try { add(1, nil) }, try { add(nil, 1) }, try { sub(1, "a") }, try { cmp(1, nil) }

# variables: unset, set later, heap and immediate values, removed, frozen
o = Site.new(1); p o.late; o.late!(5); p o.late; o.late!("str"); p o.late; o.late!(nil); p o.late
3.times { |i| o.put(i); p o.v; o.put("h#{i}"); p o.v }
o.remove_instance_variable(:@v); p o.v; o.put(7); p o.v
o.freeze
p try { o.put(8) }.split("#<")[0], try { o.bump }.split("#<")[0], try { write(o, 9) }.split("#<")[0], o.v

# more variables than an object holds inside
class Many
  attr_accessor :a, :b, :c, :d, :e, :f
  def initialize; @a, @b, @c, @d, @e, @f = 1, 2, 3, 4, 5, 6; end
  def sum = @a + @b + @c + @d + @e + @f
  def inc; @f += 1; @a += 1; self; end
end
m = Many.new; 3.times { m.f += 10; m.a += 1; m.inc }; p m.sum, m.f, m.a, m.e

# the same site: other class, singleton, subclass, redefined, private
class Sub2 < Site; end
class Odd; def v = :odd; def v=(x); (@log ||= []) << x; end; def log = @log; end
objs = [Site.new(1), Sub2.new(2), Odd.new, Site.new(3)]
2.times { p objs.map { |x| read(x) }; objs.each { |x| write(x, 4) } }
p objs[2].log, write(objs[2], 6)
one = Site.new(1); 2.times { p read(one) }
def one.v = :single
p read(one), read(Site.new(2))
class Site; def v = "new #{@v}"; def v=(x); @v = [x]; end; end
t = Site.new(3); p read(t); write(t, 5); p read(t)
u = Site.new(1); 2.times { p reader(u) }
class Site; private :r; end
p try { reader(u) }.split(" for ")[0].split(" of ")[0]

# self that is no plain object
class Err < StandardError; def set(x); @x = x; self; end; def x = @x; end
class Ary < Array; def set(x); @x = x; self; end; def x = @x; end
p Err.new.set(1).x, Ary.new.set("s").x
class Ary; def self.cset(x); @c = x; end; def self.c = @c; end
Ary.cset(3); p Ary.c
class Integer; def ivx = @ivx; end
p 5.ivx

# lambdas and procs called
def early; [1, 2].each { |x| pr = proc { return x }; pr.call; }; :no; end
p early
l = ->(x) { return x * 2 if x > 1; x }
p l.call(1), l.(2), l[3], l.yield(4), l === 5
p try { l.call }, try { l.call(1, 2) }
p proc { |a, b| [a, b] }.call([1, 2]), proc { |a, b| [a, b] }.call(1), ->(a, k: 1) { [a, k] }.call({ k: 2 }), ->(*a, **k) { [a, k] }.call(1, k: 3)
p lambda { break 7 }.call, try { proc { next 8 }.call }
p [1, 2].each { |x| l2 = -> { break 5 }; l2.call; }
p Site.new(1).instance_exec(2, &->(x) { x + 1 }), :upcase.to_proc.call("a"), 5.method(:+).to_proc.call(6)
f = ->(n) { n < 2 ? n : f.call(n - 1) + f.(n - 2) }; p f.call(15)
p try { -> { raise "in" }.call }
def orphan = proc { return 1 }
p try { orphan.call }

# Integers of 63 and 64 bits out of typed Hash and Array code
def tally(x)
  h = { a: x, b: 0 }
  3.times { |i| h[:a] += i; h[:b] -= 1 }
  h
end
def list(x)
  a = []
  3.times { |i| a << x + i }
  a
end
p tally(MAX), tally(-MAX - 1), tally(9223372036854775807), list(MAX), list(9223372036854775806)

# indexes and %
def at(a, i) = a[i]
def zero(a) = a[0]
def mod(a, b) = a % b
arys = [[], [1], [1, 2, 3, 4], [1, 2, 3, 4, 5, 6], (0..20).to_a]
p arys.map { |a| [0, 3, 4, 5, -1, -7, 25].map { |i| at(a, i) } << zero(a) }
p at([1, 2, 3], 1.5), at([1, 2, 3], 0..1), at({ 1 => 2 }, 1), at({ a: 1 }, :a), at({ "b" => 3 }, "b"), at("abc", 1), at({}, 0), at(5, 0)
p at(Hash.new { |h, k| k * 2 }, 4), try { at(Hash.new { |h, k| raise "no #{k}" }, 1) }, try { at([1], "x") }, try { at(nil, 1) }
class MyAry < Array; def [](i) = "my #{i}"; end
p at(MyAry.new([1]), 0), zero(MyAry.new([1])), at([7], 0)
[[7, 3], [-7, 3], [7, -3], [-7, -3], [0, 5], [MAX, 7], [-MAX - 1, 7], [7.5, 2], [-7, 2.5], ["%d!", 4]].each { |x, y| p mod(x, y) }
p try { mod(1, 0) }

# a method too big for its fast paths in the open
class Big
  attr_accessor :a, :b, :c, :d, :e, :f
  def initialize; @a, @b, @c, @d, @e, @f = 1, 2.5, 3, MAX, [4, 5], 6; end
end
def big(o, k)
  x = 0
  x += o.a * 1 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 2 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 3 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 4 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 5 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 6 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 7 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 8 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 9 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 10 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 11 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 12 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 13 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 14 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 15 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 16 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 17 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 18 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 19 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 20 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 21 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 22 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 23 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 24 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 25 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 26 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 27 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 28 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  x += o.a * 29 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[1] + o.f % 5
  x += o.a * 30 - o.c; o.a = o.a + 1; x = x + o.b - k; o.d += 1; o.f = o.e[0] + o.f % 5
  [x, o.a, o.d, o.f]
end
p big(Big.new, 1), big(Big.new, 0.5), try { big(Big.new, nil) }

# operators redefined last: every site has run
def hot(a, b) = [a + b, a - b, a * b, a < b, a + 1, a - 1]
def hotf(a, b) = [a + b, a - b, a * b, a / b, a < b]
2.times { p hot(6, 3), hotf(6.0, 3.0) }
class Integer; alias old_plus +; def +(o) = "plus"; end
p hot(6, 3)
class Integer; alias + old_plus; end
p hot(6, 3)
class Float; alias old_mul *; def *(o) = "times"; end
p hotf(6.0, 3.0)
# [] redefined, by definition and by prepending
def one(a) = a[0]
2.times { p one([1]), one({ 0 => 2 }) }
class Hash; alias old_aref []; def [](k) = "hash #{k}"; end
p one({ 0 => 2 }), one([1])
class Hash; alias [] old_aref; end
module Pre; def [](i) = "pre #{i}"; end
class Array; prepend Pre; end
p one([1]), at([1, 2], 1)
`, `[4611686018427387903, 1, 4611686018427387904, 4611686018427387902, 4611686018427387903, [false, false, true, true, false, true]]
[4611686018427387903, -1, 4611686018427387902, 4611686018427387904, -4611686018427387903, [false, false, true, true, false, true]]
[4611686018427387903, 2, 4611686018427387905, 4611686018427387901, 9223372036854775806, [false, false, true, true, false, true]]
[4611686018427387903, 4611686018427387903, 9223372036854775806, 0, 21267647932558653957237540927630737409, [false, true, false, true, true, false]]
[4611686018427387903, -4611686018427387904, -1, 9223372036854775807, -21267647932558653961849226946058125312, [false, false, true, true, false, true]]
[4611686018427387903, 3037000500, 4611686021464388403, 4611686015390387403, 14005692743806986275104951500, [false, false, true, true, false, true]]
[-4611686018427387904, 1, -4611686018427387903, -4611686018427387905, -4611686018427387904, [true, true, false, false, false, true]]
[-4611686018427387904, -1, -4611686018427387905, -4611686018427387903, 4611686018427387904, [true, true, false, false, false, true]]
[-4611686018427387904, 2, -4611686018427387902, -4611686018427387906, -9223372036854775808, [true, true, false, false, false, true]]
[-4611686018427387904, 4611686018427387903, -1, -9223372036854775807, -21267647932558653961849226946058125312, [true, true, false, false, false, true]]
[-4611686018427387904, -4611686018427387904, -9223372036854775808, 0, 21267647932558653966460912964485513216, [false, true, false, true, true, false]]
[-4611686018427387904, 3037000500, -4611686015390387404, -4611686021464388404, -14005692743806986278141952000, [true, true, false, false, false, true]]
[4611686018427387904, 1, 4611686018427387905, 4611686018427387903, 4611686018427387904, [false, false, true, true, false, true]]
[4611686018427387904, -1, 4611686018427387903, 4611686018427387905, -4611686018427387904, [false, false, true, true, false, true]]
[4611686018427387904, 2, 4611686018427387906, 4611686018427387902, 9223372036854775808, [false, false, true, true, false, true]]
[4611686018427387904, 4611686018427387903, 9223372036854775807, 1, 21267647932558653961849226946058125312, [false, false, true, true, false, true]]
[4611686018427387904, -4611686018427387904, 0, 9223372036854775808, -21267647932558653966460912964485513216, [false, false, true, true, false, true]]
[4611686018427387904, 3037000500, 4611686021464388404, 4611686015390387404, 14005692743806986278141952000, [false, false, true, true, false, true]]
[9223372036854775807, 1, 9223372036854775808, 9223372036854775806, 9223372036854775807, [false, false, true, true, false, true]]
[9223372036854775807, -1, 9223372036854775806, 9223372036854775808, -9223372036854775807, [false, false, true, true, false, true]]
[9223372036854775807, 2, 9223372036854775809, 9223372036854775805, 18446744073709551614, [false, false, true, true, false, true]]
[9223372036854775807, 4611686018427387903, 13835058055282163710, 4611686018427387904, 42535295865117307919086767873688862721, [false, false, true, true, false, true]]
[9223372036854775807, -4611686018427387904, 4611686018427387903, 13835058055282163711, -42535295865117307928310139910543638528, [false, false, true, true, false, true]]
[9223372036854775807, 3037000500, 9223372039891776307, 9223372033817775307, 28011385487613972553246903500, [false, false, true, true, false, true]]
[-9223372036854775808, 1, -9223372036854775807, -9223372036854775809, -9223372036854775808, [true, true, false, false, false, true]]
[-9223372036854775808, -1, -9223372036854775809, -9223372036854775807, 9223372036854775808, [true, true, false, false, false, true]]
[-9223372036854775808, 2, -9223372036854775806, -9223372036854775810, -18446744073709551616, [true, true, false, false, false, true]]
[-9223372036854775808, 4611686018427387903, -4611686018427387905, -13835058055282163711, -42535295865117307923698453892116250624, [true, true, false, false, false, true]]
[-9223372036854775808, -4611686018427387904, -13835058055282163712, -4611686018427387904, 42535295865117307932921825928971026432, [true, true, false, false, false, true]]
[-9223372036854775808, 3037000500, -9223372033817775308, -9223372039891776308, -28011385487613972556283904000, [true, true, false, false, false, true]]
[0, 1, 1, -1, 0, [true, true, false, false, false, true]]
[0, -1, -1, 1, 0, [false, false, true, true, false, true]]
[0, 2, 2, -2, 0, [true, true, false, false, false, true]]
[0, 4611686018427387903, 4611686018427387903, -4611686018427387903, 0, [true, true, false, false, false, true]]
[0, -4611686018427387904, -4611686018427387904, 4611686018427387904, 0, [false, false, true, true, false, true]]
[0, 3037000500, 3037000500, -3037000500, 0, [true, true, false, false, false, true]]
[1, 1, 2, 0, 1, [false, true, false, true, true, false]]
[1, -1, 0, 2, -1, [false, false, true, true, false, true]]
[1, 2, 3, -1, 2, [true, true, false, false, false, true]]
[1, 4611686018427387903, 4611686018427387904, -4611686018427387902, 4611686018427387903, [true, true, false, false, false, true]]
[1, -4611686018427387904, -4611686018427387903, 4611686018427387905, -4611686018427387904, [false, false, true, true, false, true]]
[1, 3037000500, 3037000501, -3037000499, 3037000500, [true, true, false, false, false, true]]
[-1, 1, 0, -2, -1, [true, true, false, false, false, true]]
[-1, -1, -2, 0, 1, [false, true, false, true, true, false]]
[-1, 2, 1, -3, -2, [true, true, false, false, false, true]]
[-1, 4611686018427387903, 4611686018427387902, -4611686018427387904, -4611686018427387903, [true, true, false, false, false, true]]
[-1, -4611686018427387904, -4611686018427387905, 4611686018427387903, 4611686018427387904, [false, false, true, true, false, true]]
[-1, 3037000500, 3037000499, -3037000501, -3037000500, [true, true, false, false, false, true]]
[3037000500, 1, 3037000501, 3037000499, 3037000500, [false, false, true, true, false, true]]
[3037000500, -1, 3037000499, 3037000501, -3037000500, [false, false, true, true, false, true]]
[3037000500, 2, 3037000502, 3037000498, 6074001000, [false, false, true, true, false, true]]
[3037000500, 4611686018427387903, 4611686021464388403, -4611686015390387403, 14005692743806986275104951500, [true, true, false, false, false, true]]
[3037000500, -4611686018427387904, -4611686015390387404, 4611686021464388404, -14005692743806986278141952000, [false, false, true, true, false, true]]
[3037000500, 3037000500, 6074001000, 0, 9223372037000250000, [false, true, false, true, true, false]]
[-3037000500, 1, -3037000499, -3037000501, -3037000500, [true, true, false, false, false, true]]
[-3037000500, -1, -3037000501, -3037000499, 3037000500, [true, true, false, false, false, true]]
[-3037000500, 2, -3037000498, -3037000502, -6074001000, [true, true, false, false, false, true]]
[-3037000500, 4611686018427387903, 4611686015390387403, -4611686021464388403, -14005692743806986275104951500, [true, true, false, false, false, true]]
[-3037000500, -4611686018427387904, -4611686021464388404, 4611686015390387404, 14005692743806986278141952000, [false, false, true, true, false, true]]
[-3037000500, 3037000500, 0, -6074001000, -9223372037000250000, [true, true, false, false, false, true]]
4611686018427387904
4611686018427387903
-4611686018427387905
-4611686018427387904
3.5
3.5
"ab"
[1, 2]
1.0
Infinity
"abab"
-0.0
true
2.0e-310
[false, true, false, true, true, false]
[false, false, true, true, false, true]
"TypeError: nil can't be coerced into Integer"
"NoMethodError: undefined method '+' for nil"
"TypeError: String can't be coerced into Integer"
"ArgumentError: comparison of Integer with nil failed: coercion was not possible"
nil
5
"str"
nil
0
"h0"
1
"h1"
2
"h2"
nil
7
"FrozenError: can't modify frozen Site: "
"FrozenError: can't modify frozen Site: "
"FrozenError: can't modify frozen Site: "
7
60
39
7
5
[1, 2, :odd, 3]
[4, 4, :odd, 4]
[4, 4, 6]
6
1
1
:single
2
"new 3"
"new [5]"
1
1
"NoMethodError: private method 'r' called"
1
"s"
3
nil
1
1
4
6
8
10
"ArgumentError: wrong number of arguments (given 0, expected 1)"
"ArgumentError: wrong number of arguments (given 2, expected 1)"
[1, 2]
[1, nil]
[{k: 2}, 1]
[[1], {k: 3}]
7
8
[1, 2]
3
"A"
11
610
"RuntimeError: in"
"LocalJumpError: unexpected return"
{a: 4611686018427387906, b: -3}
{a: -4611686018427387901, b: -3}
{a: 9223372036854775810, b: -3}
[4611686018427387903, 4611686018427387904, 4611686018427387905]
[9223372036854775806, 9223372036854775807, 9223372036854775808]
[[nil, nil, nil, nil, nil, nil, nil, nil], [1, nil, nil, nil, 1, nil, nil, 1], [1, 4, nil, nil, 4, nil, nil, 1], [1, 4, 5, 6, 6, nil, nil, 1], [0, 3, 4, 5, 20, 14, nil, 0]]
2
[1, 2]
2
1
3
"b"
nil
1
8
"RuntimeError: no 1"
"TypeError: no implicit conversion of String into Integer"
"NoMethodError: undefined method '[]' for nil"
"my 0"
"my 0"
7
1
2
-2
-1
0
3
3
1.5
0.5
"4!"
"ZeroDivisionError: divided by 0"
[9410.0, 31, 4611686018427387933, 6]
[9425.0, 31, 4611686018427387933, 6]
"TypeError: nil can't be coerced into Float"
[9, 3, 18, false, 7, 5]
[9.0, 3.0, 18.0, 2.0, false]
[9, 3, 18, false, 7, 5]
[9.0, 3.0, 18.0, 2.0, false]
["plus", 3, 18, false, "plus", 5]
[9, 3, 18, false, 7, 5]
[9.0, 3.0, "times", 2.0, false]
1
2
1
2
"hash 0"
1
"pre 0"
"pre 1"
`}

func init() { runTests = append(runTests, aotInlineTest) }

func TestAotFix(t *testing.T) {
	edge := []int64{0, 1, -1, 2, -2, 3, 1 << 31, -1 << 31, 3037000499, 3037000500, -3037000500, fixnumMax, fixnumMax - 1, fixnumMin, fixnumMin + 1}
	ops := []struct {
		name string
		fix  func(a, b Value) (Value, bool)
		big  func(z, a, b *big.Int) *big.Int
	}{
		{"+", AotAddFix, (*big.Int).Add}, {"-", AotSubFix, (*big.Int).Sub}, {"*", AotMulFix, (*big.Int).Mul},
		{"%", AotModFix, func(z, a, b *big.Int) *big.Int { return z.Mod(a, b) }},
	}
	for _, op := range ops {
		for _, a := range edge {
			for _, b := range edge {
				if op.name == "%" && b <= 0 {
					continue
				}
				want := op.big(new(big.Int), big.NewInt(a), big.NewInt(b))
				got, ok := op.fix(IntValue(a), IntValue(b))
				if fits := want.IsInt64() && fitsFixnum(want.Int64()); ok != fits || ok && got != IntValue(want.Int64()) {
					t.Errorf("%d %s %d = %d, %v; want %s", a, op.name, b, got.Int(), ok, want)
				}
			}
			for _, v := range []Value{nilValue, trueValue, FloatValue(1.5), SymbolValue(3)} {
				if _, ok := op.fix(IntValue(a), v); ok {
					t.Errorf("%d %s %#x taken for Integers", a, op.name, uint64(v))
				}
				if _, ok := op.fix(v, IntValue(a)); ok {
					t.Errorf("%#x %s %d taken for Integers", uint64(v), op.name, a)
				}
			}
		}
	}
}

// TestAotInlinable keeps the functions compiled code relies on being inlined
// within Go's inlining budget.
func TestAotInlinable(t *testing.T) {
	if testing.Short() {
		t.Skip("-short: runs the Go compiler")
	}
	out, err := exec.Command("go", "build", "-tags", "oruby_pure", "-gcflags=-m", ".").CombinedOutput()
	if err != nil {
		t.Skipf("go build: %v", err)
	}
	for _, fn := range []string{"AotAddFix", "AotSubFix", "AotMulFix", "(*RObject).AotIV", "(*RObject).AotIVPut",
		"(*MrbState).AotSelfObj", "AotModFix", "(*RObject).AotAttr", "(*MrbState).AotAry", "(*RArray).At", "(*MrbState).AotIntValue", "(*MrbState).aotHit"} {
		if !strings.Contains(string(out), "can inline "+fn+"\n") {
			t.Errorf("Go does not inline %s any more", fn)
		}
	}
}

// aotCopyHookTest is dup and clone finding their hooks behind the method
// cache as the hooks come and go, calls on a new object of a wide class, and
// Symbol#name's one String.
var aotCopyHookTest = struct{ name, src, want string }{"aot-copy-hook", `
class Copied
  attr_accessor :v, :log
  def initialize; @v = 1; end
end
def copies(o, n)
  a = nil
  n.times { a = [o.dup, o.clone] }
  a.map { |x| x.log }
end
o = Copied.new
p copies(o, 3)
class Copied
  def initialize_copy(other); @log = [:copy, other.v]; end
end
p copies(o, 3)
class Copied
  def initialize_clone(other, **kw); super; @log += [:clone]; end
  def initialize_dup(other); super; @log += [:dup]; end
end
p copies(o, 3)
class Copied
  remove_method :initialize_copy
  def log = @log
  def initialize_dup(other); super; @log = [:dup]; end
  def initialize_clone(other, **kw); super; @log = [:clone]; end
end
p copies(o, 3)
class Clears; attr_reader :clear; end # makes clear a possible attribute
class WideNew # a new one has no variables yet, but room for its class's
  def initialize
    clear
    @a = @b = @c = @d = @e = @f = 1
  end
  def clear; @g = 2; end
  def sum = @a + @f + @g
end
p 5.times.map { WideNew.new.sum }
p :name.name.equal?(:name.name), :name.name.frozen?, :"a b".name, :"".name
s = "made#{1 + 1}".to_sym
p s.name, s.name.equal?(s.name), s.to_s
`, `[nil, nil]
[[:copy, 1], [:copy, 1]]
[[:copy, 1, :dup], [:copy, 1, :clone]]
[[:dup], [:clone]]
[4, 4, 4, 4, 4]
true
true
"a b"
""
"made2"
true
"made2"
`}

func init() { runTests = append(runTests, aotCopyHookTest) }

// TestAotCallGoName: a Go method called without a frame knows the name it was
// called by (File#size asks its File::Stat for that).
func TestAotCallGoName(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()
	cls := mrb.ClassOf(mrb.TopSelf())
	name := func(mrb *MrbState, self Value) Value { return SymbolValue(mrb.GetMID()) }
	self := mrb.TopSelf()
	for i, mid := range []MrbSym{mrb.Intern("name_a"), mrb.Intern("name_b"), mrb.Intern("name_c")} {
		mrb.DefineMethodRaw(cls, mid, Method{Func: name, Aspec: ArgsReq(uint32(i))})
		var ic AotIC
		var v Value
		var err error
		switch i {
		case 0:
			v, err = mrb.AotCall0IC(self, self, mid, true, &ic)
		case 1:
			v, err = mrb.AotCall1IC(self, self, mid, IntValue(1), true, &ic)
		case 2:
			v, err = mrb.AotCall2IC(self, self, mid, IntValue(1), IntValue(2), true, &ic)
		}
		if err != nil || v != SymbolValue(mid) {
			t.Errorf("%s: called as %s, %v", mrb.Name(mid), mrb.Name(v.Sym()), err)
		}
	}
}

// aotAfterRescueTest does without calls, in a rescue, what else is one: the
// rescued error must not be taken for theirs.
var aotAfterRescueTest = struct{ name, src, want string }{"aot-after-rescue", `
class Holder
  attr_reader :list, :name
  def initialize; @list = [1, 2, 3]; @name = "n"; end
  def attr_after(o)
    raise "x"
  rescue => e
    i = 0
    while i < 2
      n = o.name
      i += 1
    end
    n
  end
  def attr_ensure(o)
    r = nil
    begin
      raise "x"
    rescue => e
      while r.nil?
        r = o.name
      end
      raise e
    end
  end
  def each_after
    raise "x"
  rescue
    s = 0
    @list.each { |x| s += x }
    s
  end
  def map_after
    raise "x"
  rescue
    @list.map { |x| x * 2 }
  end
  def select_after
    raise "x"
  rescue
    @list.select { |x| x > 1 }
  end
  def times_after
    raise "x"
  rescue
    s = 0
    3.times { |x| s += x }
    s
  end
  def inject_after
    raise "x"
  rescue
    @list.inject(0) { |a, x| a + x }
  end
  def ensured
    out = []
    begin
      begin
        raise "x"
      ensure
        @list.each { |x| out << x }
      end
    rescue => e
      out << e.message
    end
    out
  end
  def retried(n = 0)
    raise "x" if (n += 1) < 3
    @list.map { |x| x + n }
  rescue
    @list.each { |x| x }
    retry
  end
end
h = Holder.new
3.times do
  p h.attr_after(h), (h.attr_ensure(h) rescue $!.message)
  p h.each_after, h.map_after, h.select_after, h.times_after, h.inject_after, h.ensured
end
`, `"n"
"x"
6
[2, 4, 6]
[2, 3]
3
6
[1, 2, 3, "x"]
"n"
"x"
6
[2, 4, 6]
[2, 3]
3
6
[1, 2, 3, "x"]
"n"
"x"
6
[2, 4, 6]
[2, 3]
3
6
[1, 2, 3, "x"]
`}

func init() { runTests = append(runTests, aotAfterRescueTest) }

// aotFiberReturnTest returns from a method in a block while a lambda of
// another fiber or thread is paused at the same depth.
var aotFiberReturnTest = struct{ name, src, want string }{"aot-fiber-return", `
class Walk
  def each_one(list) = list.each { |x| yield x }
  def find(list, n)
    each_one(list) { |x| return x if x == n }
    nil
  end
  def step(n) = n > 0 ? step(n - 1) + 1 : 0
end
w = Walk.new
paused = Fiber.new do
  w.step(50) # its frames are younger than the caller's
  l = ->(a) { b = Fiber.yield(a); w.each_one([b]) { |x| next x }; [:lambda, b] }
  l.call(1)
end
p paused.resume
p w.find([1, 2, 3], 2)
p w.find([1, 2, 3], 9)
e = Enumerator.new { |y| y << w.find([4, 5], 5); y << w.find([4, 5], 4) }
p e.next, w.find([1, 2, 3], 3), e.next
p paused.resume(7)
q1, q2 = Queue.new, Queue.new
t = Thread.new { w.step(50); ->(x) { q1 << x; [:thread, q2.pop] }.call(1) }
q1.pop
p w.find([1, 2, 3], 2)
q2 << 5
p t.value
# both sides in fibers, and both in threads: the same depth
other = Fiber.new do
  w.step(80)
  l = ->(a) { Fiber.yield(a); [:other, a] }
  l.call(3)
end
other.resume
p Fiber.new { [w.find([1, 2, 3], 2), w.find([1], 9)] }.resume
p other.resume
t = Thread.new { w.step(80); ->(x) { q1 << x; [:thread, q2.pop] }.call(1) }
q1.pop
p Thread.new { [w.find([1, 2, 3], 2), w.find([1], 9)] }.value
q2 << 6
p t.value
`, `1
2
nil
5
3
4
[:lambda, 7]
2
[:thread, 5]
[2, nil]
[:other, 3]
[2, nil]
[:thread, 6]
`}

func init() { runTests = append(runTests, aotFiberReturnTest) }
