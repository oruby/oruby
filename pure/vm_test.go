package pure

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var runTests = []struct{ name, src, want string }{
	// fused local arithmetic (code.go): MOVE+ADDI/SUBI, MOVE+ADD/SUB,
	// MOVE+MOVE+compare+jump, ADDILV/SUBILV+JMP, each on Integers, at the
	// overflow boundary, and with Float/String/Array operands (fallbacks)
	{"fused-arithmetic", `
def dec(n) = n - 1
def inc(n) = n + 1
def add(a, b) = a + b
def sub(a, b) = a - b
r = []
r << dec(5) << dec(1.5) << inc(9223372036854775807) << dec(-9223372036854775808)
r << add(1, 2) << add(1.5, 2) << add("a", "b") << add([1], [2]) << add(2**62, 2**62)
r << sub(5, 7) << sub(-2**63, 1)
i = 0
i += 1 while i < 5
f = 0.0
f += 1 while f < 2.5
j = 0
k = 10
j += 3 while j < k
m = 10
m -= 4 until m <= 0
x = 1.0
y = 2
r << i << f << j << m << (x < y ? 1 : 0) << (y < x ? 1 : 0)
p r
`, "[4, 0.5, 9223372036854775808, -9223372036854775809, 3, 3.5, \"ab\", [1, 2], 9223372036854775808, -2, -9223372036854775809, 5, 3.0, 12, -2, 1, 0]\n"},
	// Go methods called without a frame (args.go framelessCall): calling
	// back into Ruby and nesting, a raise, an arity error (framed path),
	// block_given? (needs a frame)
	{"frameless-go-calls", `
class K
  def to_s = "k#{[1, 2].size}"
  def ==(o) = true
end
r = []
2.times do
  r << [K.new, K.new].join("-")
  r << ([K.new] == [1])
end
h = Hash.new { |hh, k| hh[k] = k * 2 }
r << h[3] << h[3] << h.size
f = {a: 1}.freeze
r << (begin; f[:b] = 2; rescue FrozenError => e; e.class; end)
r << (begin; [].first(1, 2); rescue ArgumentError => e; e.message; end)
def bg = block_given?
r << bg << bg {} << bg
def bg3 = [1].map { block_given? }.first
r << bg3 {} << bg3
r << nil.nil? << 1.nil? << [1, 2, 3][1] << "ab".size << [].empty?
p r
`, "[\"k2-k2\", true, \"k2-k2\", true, 6, 6, 1, FrozenError, \"wrong number of arguments (given 2, expected 0..1)\", false, true, false, true, false, true, false, 2, 2, true]\n"},
	// a block's self is its creator's, not the yielding method's receiver
	// (OP_BLKCALL pushed in the loop takes self from the block's env)
	{"block-self", `
class Runner
  def run = yield(:arg)
  def twice = [yield, yield]
  def name = "runner"
end
class Owner
  def initialize = @n = "owner"
  def nm = "nm"
  def go = Runner.new.run { |a| [self.class, @n, nm, a] }
  def nested = Runner.new.twice { Runner.new.run { @n + "!" } }
end
p Owner.new.go, Owner.new.nested
`, "[Owner, \"owner\", \"nm\", :arg]\n[\"owner!\", \"owner!\"]\n"},
	// GETCONST caches (code.go constCache): a constant shadowed later by an
	// included module and by the class's own, a missing one defined later,
	// const_set, nested scopes
	{"constant-cache", `
X = :top
module M; X = :m; end
class C; def x = X; end
c = C.new
r = []
2.times { r << c.x }
class C; include M; end
2.times { r << c.x }
class C; X = :c; end
2.times { r << c.x }
def late = (LATE rescue :missing)
r << late
LATE = :here
r << late
Object.const_set(:DYN, 5)
def dyn = DYN
r << dyn
module Outer
  V = 1
  class In; def v = V; end
end
r << Outer::In.new.v
p r
`, "[:top, :top, :m, :m, :c, :c, :missing, :here, 5, 1]\n"},
	// instance variables through shapes and the GETIV/SETIV/attr caches:
	// two shapes through one site, unset variables, reflection, dup,
	// class-level variables, frozen objects
	{"instance-variables", `
class O
  attr_accessor :a, :b
  def initialize(first)
    if first == :a
      @a = 1
      @b = 2
    else
      @b = 20
      @a = 10
    end
  end
  def sum = @a + @b
  def c = @c
  def set_c(v) = @c = v
  class << self
    attr_accessor :count
  end
  @count = 0
end
r = []
xs = [O.new(:a), O.new(:b), O.new(:a), O.new(:b)]
xs.each { |o| r << o.sum << o.a << o.c }
xs.each_with_index { |o, i| o.set_c(i); o.a = o.a * 2 }
xs.each { |o| r << o.sum << o.c }
o = xs[1]
o.instance_variable_set(:@d, 4)
r << o.instance_variable_get(:@b) << o.instance_variables << o.inspect.start_with?("#<O:0x") << o.inspect.end_with?(" @b=20, @a=20, @c=1, @d=4>")
d = o.dup
d.a = 99
r << o.a << d.a << d.instance_variable_get(:@d)
O.count += 5
r << O.count
f = O.new(:a).freeze
r << (begin; f.a = 1; rescue FrozenError => e; e.class; end)
r << (begin; f.set_c(1); rescue FrozenError => e; e.class; end)
p r
`, "[3, 1, nil, 30, 10, nil, 3, 1, nil, 30, 10, nil, 4, 0, 40, 1, 4, 2, 40, 3, 20, [:@b, :@a, :@c, :@d], true, true, 20, 99, 4, 5, FrozenError, FrozenError]\n"},
	// Class#new run inline (invoker.go invokeNew): initialize's result is
	// dropped, super, optional args, raise, Go initializers (Object, String,
	// Exception subclasses), a block (generic path), a user self.new, arity
	// errors, and initialize redefined after the site cached it
	{"class-new", `
class A
  attr_reader :v
  def initialize(v) = (@v = v; :ignored)
end
class B < A
  def initialize(v, w = 1)
    super(v * 10)
    @w = w
  end
  def sum = v + @w
end
class Boom; def initialize = raise(ArgumentError, "boom"); end
class Blk; attr_reader :r; def initialize(&b) = @r = b.call; end
class Own; def self.new(*a) = :own; end
class MyErr < StandardError; end
class MyStr < String; end
r = []
3.times do |i|
  r << A.new(i).v << B.new(i).sum << B.new(i, 5).sum
end
r << A.new(1).class << Object.new.class << MyErr.new("m").message << MyStr.new("s") + "!"
r << (begin; Boom.new; rescue ArgumentError => e; e.message; end)
r << Blk.new { 42 }.r << Own.new(1)
r << (begin; A.new; rescue ArgumentError => e; e.message; end)
r << (begin; Object.new(1); rescue ArgumentError => e; e.class; end)
def mk(k) = k.new(7)
r << mk(A).v
class A; def initialize(v) = @v = -v; end
r << mk(A).v
p r
`, "[0, 1, 5, 1, 11, 15, 2, 21, 25, A, Object, \"m\", \"s!\", \"boom\", 42, :own, \"wrong number of arguments (given 0, expected 1)\", ArgumentError, 7, -7]\n"},
	// block parameters (vm_enter.go fast path): missing ones nil, extra
	// ones dropped, an Array spread over |a, b|, procs, lambdas, captures
	{"block-arguments", `
def y0 = yield
def y1 = yield(1)
def y3 = yield(1, 2, 3)
def ya = yield([7, 8])
r = []
r << y0 { |a, b| [a, b] }
r << y1 { |a, b| [a, b] }
r << y3 { |a| a } << y3 { |a, b| [a, b] }
r << ya { |a, b| [a, b] } << ya { |a| a }
pr = proc { |a, b| [a, b] }
r << pr.call(1) << pr.call(1, 2, 3) << pr.call([4, 5])
la = ->(a, b) { [a, b] }
r << (begin; la.call(1); rescue ArgumentError => e; e.message; end)
n = 10
add = proc { |x| n += x }
add.call(5)
r << n
r << [1, 2, 3].map { |x| y1 { |z| x * 10 + z } }
r << (begin; y1; rescue LocalJumpError => e; e.message; end)
p r
`, "[[nil, nil], [1, nil], 1, [1, 2], [7, 8], [7, 8], [1, nil], [1, 2], [4, 5], \"wrong number of arguments (given 1, expected 2)\", 15, [11, 21, 31], \"no block given (yield)\"]\n"},
	// runaway recursion through the inline send path must still hit the
	// frame limit and raise, not crash
	{"stack-level-too-deep", `def f(n) = f(n + 1)
begin; f(0); rescue SystemStackError => e; p e.class; end
def g = g
begin; g; rescue SystemStackError => e; p e.message; end
`, "SystemStackError\n\"stack level too deep\"\n"},
	// a local compared with a literal (code.go opMoveCmpImm): each LOADI
	// form, both jumps, and locals that are not Integers (Float, Bigint,
	// String, nil), which take the MOVE-only fallback
	{"compare-local-with-literal", `
r = []
[3, -2, 1.5, 300, 70000, -129, "s", nil, 2**64].each do |n|
  r << (n == 300 ? "e" : "f")
  next unless n.is_a?(Integer) || n.is_a?(Float)
  r << (n < 2 ? "a" : "b") << (n >= -1 ? "c" : "d")
  r << (n > 65536 ? "g" : "h") << (n <= -128 ? "i" : "j")
  r << "k" unless n < 0
end
p r
`, "[\"f\", \"b\", \"c\", \"h\", \"j\", \"k\", \"f\", \"a\", \"d\", \"h\", \"j\", \"f\", \"a\", \"c\", \"h\", \"j\", \"k\", \"e\", \"b\", \"c\", \"h\", \"j\", \"k\", \"f\", \"b\", \"c\", \"g\", \"j\", \"k\", \"f\", \"a\", \"d\", \"h\", \"i\", \"f\", \"f\", \"f\", \"b\", \"c\", \"g\", \"j\", \"k\"]\n"},
	// comparisons fused with the jump after them (code.go opCmpJmpIf/Not):
	// every operator, Integer/Float/NaN, if/unless/while/until, and user
	// classes whose operator is a method send
	{"compare-and-jump", `
class V
  attr_reader :n
  def initialize(n) = @n = n
  def <(o) = n < o.n ? :yes : nil
  def ==(o) = o.is_a?(V) && n == o.n
end
r = []
[[1, 2], [2, 1], [1.5, 1], [1, 1.0], [Float::NAN, 1]].each do |a, b|
  r << (a < b ? "lt" : "ge")
  r << "le" if a <= b
  r << "ne" unless a == b
  r << (a > b ? 1 : 0)
  r << (a >= b ? 1 : 0)
end
x, y = V.new(1), V.new(2)
r << (x < y ? "vlt" : "vge") << (y < x ? "vlt" : "vge")
r << "veq" if x == V.new(1)
r << "vne" unless x == y
i = 0
i += 1 while i < 5
j = 10
j -= 1 until j <= 7
r << i << j
p r
`, "[\"lt\", \"le\", \"ne\", 0, 0, \"ge\", \"ne\", 1, 1, \"ge\", \"ne\", 1, 1, \"ge\", \"le\", 0, 1, \"ge\", \"ne\", 0, 0, \"vlt\", \"vge\", \"veq\", \"vne\", 5, 7]\n"},
	// a Hash key's #hash recursing deep grows (and moves) the value stack
	// in the middle of OP_HASH: registers used afterwards must be the moved
	// ones (vm.go reentrantOps)
	{"stack-moves-inside-instruction", `
class K
  def initialize(d) = @d = d
  def hash = deep(@d)
  def deep(n) = n == 0 ? 1 : deep(n - 1)
  def eql?(o) = true
end
a = 1
b = 2
h = {K.new(500) => a + b, :z => [a, b]}
x = a + b + 10
y = "#{K.new(300).hash}-#{x}"
p h.size, h[:z], x, y
`, "2\n[1, 2]\n13\n\"1-13\"\n"},
	// call-site and per-class method caches must follow every change:
	// redefinition, override, include, a method added to an included
	// module, singleton methods, remove/undef, and super under an alias
	{"method-cache-invalidation", `
class Base; def who = "base"; end
class Kid < Base; end
def ask(o) = o.who
k = Kid.new
r = []
r << ask(k)
class Base; def who = "base2"; end
r << ask(k)
class Kid; def who = "kid"; end
r << ask(k)
module Loud; def shout = "loud"; end
class Base; def shout = "base-shout"; end
def sh(o) = o.shout
r << sh(k)
class Kid; include Loud; end
r << sh(k)
r << k.respond_to?(:extra)
module Loud; def extra = "late"; end
r << k.extra << k.respond_to?(:extra)
module Loud; def shout = "louder"; end
r << sh(k)
def k.who = "single"
r << ask(k) << ask(Kid.new)
class Kid; remove_method :who; end
r << ask(Kid.new)
class Kid; undef_method :who; end
r << (begin; ask(Kid.new); rescue NoMethodError; "undef"; end)
class P; def greet = "p"; end
class Q < P
  def greet = "q+" + super
  alias_method :hello, :greet
end
class P; def hello = "p-hello"; end
r << Q.new.greet << Q.new.hello
p r
t = "x".dup.freeze
begin; def t.x = 1; rescue => e; p e; end
`, "[\"base\", \"base2\", \"kid\", \"base-shout\", \"loud\", false, \"late\", true, \"louder\", \"single\", \"kid\", \"base2\", \"undef\", \"q+p\", \"q+p\"]\n#<FrozenError: can't modify frozen String: \"x\">\n"},
	// Process.clock_gettime (process.go), String#ljust/#rjust/#+@/#-@: what
	// the compiler's benchmark suite needs
	{"process-clock-and-string-padding", `
r = []
t1 = Process.clock_gettime(Process::CLOCK_MONOTONIC)
t2 = Process.clock_gettime(Process::CLOCK_MONOTONIC)
r << (t2 >= t1) << t1.class << Process.clock_gettime(Process::CLOCK_MONOTONIC, :nanosecond).class
r << (Process.clock_gettime(Process::CLOCK_REALTIME) > 1_700_000_000)
r << "ab".ljust(5) << "ab".rjust(5, "xy") << "ab".ljust(1) << "é".rjust(3, ".") << "ab".ljust(6, "123")
r << (begin; "a".ljust(3, ""); rescue ArgumentError => e; e.message; end)
s = "lit".freeze
r << (+s).frozen? << (+s).equal?(s) << (-s).equal?(s)
u = +"x"
r << (+u).equal?(u) << (-u).frozen? << (-u).equal?(u)
p r
`, "[true, Float, Integer, true, \"ab   \", \"xyxab\", \"ab\", \"..\u00e9\", \"ab1231\", \"zero width padding\", false, false, true, true, true, false]\n"},
	// calls the AOT compiler's code makes (aot_call.go), run compiled by
	// TestAOTPrograms: Class#new with 0-2 arguments and super in initialize,
	// a typed recursive method redefined (its alias still calls the new one),
	// private/protected checks, method_missing, define_method and
	// instance_eval blocks, lambda arity, keywords, block_given?, break
	{"aot-calls", `
r = []
class V
  attr_reader :a, :b
  def initialize(a = 0, b = 0)
    @a = a
    @b = b
  end
  def to_s = "V(#{@a},#{@b})"
end
r << V.new.to_s << V.new(1).to_s << V.new(1, 2).to_s
class W < V
  def initialize(x, y)
    super(x * 10, y * 10)
  end
end
r << W.new(1, 2).to_s << W.new(3, 4).b
class P2
  def initialize(x, y) = (@s = x + y)
  def s = @s
end
r << P2.new(2, 3).s << P2.new(4, 5).s
def f(n) = n == 0 ? 0 : 1 + f(n - 1)
r << f(5)
alias old_f f
Object.send(:define_method, :f) { |n| 100 }
r << old_f(5) << f(1)
class Vis
  def pub = priv + prot(self)
  def prot(o) = o.prot_i
  def call_self = self.priv
  protected def prot_i = 2
  private def priv = 1
end
v = Vis.new
r << v.pub << v.call_self
r << (begin; v.priv; rescue NoMethodError => e; e.message; end)
r << (begin; v.prot_i; rescue NoMethodError => e; e.message; end)
class Ghost
  def method_missing(name, *args) = "mm:#{name}:#{args.size}"
  def respond_to_missing?(n, p = false) = true
end
g = Ghost.new
r << g.anything << g.other(1, 2)
class Dm
  define_method(:dbl) { |x| x * 2 }
  [:up, :down].each { |n| define_method(n) { n } }
end
r << Dm.new.dbl(21) << Dm.new.up << Dm.new.down
o = Object.new
r << o.instance_eval { equal?(o) }
lam = ->(a, b) { a + b }
r << lam.call(1, 2) << (begin; lam.call(1); rescue ArgumentError => e; e.message; end)
def kw(a, b: 2, **rest) = [a, b, rest]
r << kw(1) << kw(1, b: 3) << kw(1, c: 4)
def blk_given = block_given?
r << blk_given << blk_given {}
r << [1, 2, 3].each { |x| break x * 10 if x == 2 }
r << V.new(7).a.then { |x| x + 1 }
p r
`, "[\"V(0,0)\", \"V(1,0)\", \"V(1,2)\", \"V(10,20)\", 40, 5, 9, 5, 101, 100, 3, 1, \"private method 'priv' called for an instance of Vis\", \"protected method 'prot_i' called for an instance of Vis\", \"mm:anything:0\", \"mm:other:2\", 42, :up, :down, true, 3, \"wrong number of arguments (given 1, expected 2)\", [1, 2, {}], [1, 3, {}], [1, 2, {c: 4}], false, true, 20, 8]\n"},
	// the IndexError of a store below the start of an Array, as MRI words
	// it; from Array#[]= and from compiled code (AotOpArySet)
	{"array-store-index-error", `
r = []
[[], [1, 2]].each do |a|
  begin; a[-5] = 1; rescue IndexError => e; r << e.message; end
end
def st(a, i) = (a[i] = 0)
begin; st([], -1); rescue IndexError => e; r << e.message; end
p r
`, "[\"index -5 too small for array; minimum: 0\", \"index -5 too small for array; minimum: -2\", \"index -1 too small for array; minimum: 0\"]\n"},
	// Arrays grown by pushes, splats and stores past the end (capacity
	// doubles: array.go aryPush/aryCat/aryExpand; compiled loops reserve:
	// AotAryReserve), interpreted and compiled; Array#first/#last with a
	// count; Array#<< appended directly by compiled code (methodAryPush)
	// except on a frozen Array, a subclass's or singleton's own <<, or once
	// Array#<< is redefined
	{"array-growth-first-last", `
r = []
a = []
1000.times { |i| a << i }
b = []
300.times { |i| b.push(i, -i) }
c = []
50.times { |i| c[i] = i * 2 }
c[60] = :gap
d = [*a.first(3), *b.last(2), 7]
e = [0]
40.times { e = [*e, e.size] }
r << a.size << a.inject(0) { |s, x| s + x } << a[999] << b.size << b[-1] << b[598]
r << c.size << c[55] << c[60] << c[49] << d << e.size << e.last
f = []
f << 1 << 2 << 3
g = f.dup
g << 4
r << f << g
p r
r2 = []
h = [1, 2, 3]
r2 << h.first(0) << h.first(5) << h.last(2) << h.last(9) << h.first << h.last << [].first << [].last(1)
r2 << (begin; h.first(-1); rescue ArgumentError => e; e.message; end)
p r2
r3 = []
fr = [1].freeze
r3 << (begin; fr << 2; rescue FrozenError => e; e.class; end)
class DblA < Array
  def <<(x) = super(x * 2)
end
da = DblA.new
3.times { |i| da << i }
r3 << da.to_a
sa = []
def sa.<<(x) = push(:s)
2.times { |i| sa << i }
r3 << sa
class Array
  alias old_push <<
  def <<(x) = old_push(x.is_a?(Integer) ? x + 100 : x)
end
na = []
3.times { |i| na << i }
r3 << na
p r3
`, "[1000, 499500, 999, 600, -299, 299, 61, nil, :gap, 98, [0, 1, 2, 299, -299, 7], 41, 40, [1, 2, 3], [1, 2, 3, 4]]\n[[], [1, 2, 3], [2, 3], [1, 2, 3], 1, 3, nil, [], \"negative array size\"]\n[FrozenError, [0, 2, 4], [:s, :s], [100, 101, 102]]\n"},
	// Hashes by key kind (hash.go): Symbol, Integer and String keys past
	// the scan size, deletion and re-adding, compaction, a String key copied unless
	// frozen, a Symbol Hash becoming mixed, keys with their own #hash and
	// #eql? (colliding), Array keys, defaults, dup (no #hash calls),
	// clear, keywords
	{"hash-kinds", `
r = []
# Symbol keys past the scan size, deletion keeps order, re-adding moves to the end
h = {}
20.times { |i| h[:"k#{i}"] = i }
h.delete(:k3)
h.delete(:k15)
h[:k3] = 33
r << h.size << h[:k3] << h[:k15] << h.key?(:k15) << h.keys.first(4) << h.keys.last(2) << h["k1"]
# String keys: an unfrozen key is copied, a frozen one kept; lookups by content
s = "abc"
g = {s => 1}
s << "d"
r << g["abc"] << g["abcd"] << g.keys.first.frozen?
f = "lit".freeze
g[f] = 2
r << g.keys.last.equal?(f)
12.times { |i| g["w#{i}"] = i }
g.delete("w4")
r << g.size << g["w11"] << g["w4"] << g[:w11] << g.keys[2, 3]
# a Symbol Hash given a String key becomes mixed; both still found, order kept
m = {a: 1, b: 2}
m["a"] = 3
m[1] = 4
m[1.0] = 5
m[nil] = 6
r << m[:a] << m["a"] << m[1] << m[1.0] << m[nil] << m.keys
10.times { |i| m[:"x#{i}"] = i }
m.delete(:b)
r << m.size << m[:x9] << m[:b] << m.keys.first(4)
# objects with their own #hash and #eql?, and colliding hashes
class P
  attr_reader :v
  def initialize(v) = (@v = v)
  def hash = 7
  def eql?(o) = o.is_a?(P) && o.v == v
end
ph = {}
ph[P.new(1)] = :one
ph[P.new(2)] = :two
ph[P.new(1)] = :uno
r << ph.size << ph[P.new(1)] << ph[P.new(2)] << ph[P.new(3)]
ph.delete(P.new(1))
r << ph.size << ph[P.new(1)] << ph[P.new(2)]
# Array keys, defaults
ah = {[1, 2] => :a}
r << ah[[1, 2]] << ah[[2, 1]]
dh = Hash.new(0)
"abracadabra".each_char { |c| dh[c] += 1 }
r << dh["a"] << dh["z"] << dh.size
ph2 = Hash.new { |hh, k| hh[k] = k * 2 }
r << ph2[:x.to_s] << ph2.size
# many deletions (compaction), then more inserts, order and lookups
c = {}
40.times { |i| c[i.to_s] = i }
30.times { |i| c.delete(i.to_s) }
r << c.size << c.keys.first(3) << c["35"] << c["5"]
c["new"] = 1
r << c.keys.last << c.size
# dup is independent; clear and reuse
d = c.dup
d.delete("39")
d["z"] = 0
r << c.size << d.size << c.key?("39") << d.key?("39")
c.clear
c[:fresh] = 1
r << c.size << c[:fresh] << c.keys
# keyword arguments through a Hash of many keys
def kw(**o) = o.keys.size
opts = {}
12.times { |i| opts[:"o#{i}"] = i }
r << kw(**opts) << kw(a: 1, b: 2)
# each and values after deletions
e = {}
10.times { |i| e[:"e#{i}"] = i }
[1, 5, 9].each { |i| e.delete(:"e#{i}") }
acc = []
e.each { |k, v| acc << v }
r << acc << e.values.size
p r
r2 = []
ih = {}
30.times { |i| ih[i * 3] = i }
ih.delete(9)
r2 << ih.size << ih[27] << ih[9] << ih[28] << ih.keys.first(4) << ih[-3]
ih[:sym] = 1
ih[2.0] = 2
r2 << ih[:sym] << ih[2.0] << ih[3] << ih[6.0] << ih.size
sm = {1 => :a, -1 => :b}
r2 << sm[1] << sm[-1] << sm[1.0] << sm[2]
bh = {2**70 => :big, 1 => :one}
r2 << bh[2**70] << bh[1] << bh[2**71]
p r2
r3 = []
s2 = {a: 1, b: 2}
s2[5] = :five
r3 << s2[:a] << s2[:b] << s2[5] << s2.keys
class HC
  @@n = 0
  def self.n = @@n
  def hash
    @@n += 1
    1
  end
  def eql?(o) = equal?(o)
end
x1 = HC.new
x2 = HC.new
hc = {x1 => 1, x2 => 2}
before = HC.n
hc2 = hc.dup
r3 << (HC.n - before) << hc2[x2] << hc2.size
p r3
`, "[19, 33, nil, false, [:k0, :k1, :k2, :k4], [:k19, :k3], nil, 1, nil, true, true, 13, 11, nil, nil, [\"w0\", \"w1\", \"w2\"], 1, 3, 4, 5, 6, [:a, :b, \"a\", 1, 1.0, nil], 15, 9, nil, [:a, \"a\", 1, 1.0], 2, :uno, :two, nil, 1, nil, :two, :a, nil, 5, 0, 5, \"xx\", 1, 10, [\"30\", \"31\", \"32\"], 35, nil, \"new\", 11, 11, 11, true, false, 1, 1, [:fresh], 12, 2, [0, 2, 3, 4, 6, 7, 8], 7]\n[29, 9, nil, nil, [0, 3, 6, 12], nil, 1, 2, 1, nil, 31, :a, :b, nil, nil, :big, :one, nil]\n[1, 2, :five, [:a, :b, 5], 0, 2, 2]\n"},
	// hooks written in Ruby are found whether the method is bytecode or
	// compiled (Method.rubyCode): .inherited, method_missing for a private
	// method called with a receiver
	{"ruby-hooks-compiled", `
r = []
class Base
  def self.inherited(k)
    (@subs ||= []) << k.name
    super
  end
  def self.subs = @subs
end
class Sub1 < Base; end
class Sub2 < Base; end
r << Base.subs
class Shy
  def method_missing(name, *a) = "mm:#{name}"
  private def hidden = :secret
  def peek = hidden
end
r << Shy.new.hidden << Shy.new.peek
p r
`, "[[\"Sub1\", \"Sub2\"], \"mm:hidden\", :secret]\n"},
	// Bigint division and modulo floor toward -inf for every sign
	// (bigint.go; found by differential fuzzing against MRI)
	{"bigint-floor-division", `
b = 2**64
p [b / 3, b / -3, -b / 3, -b / -3, b / 4, b / -4, -b / -4]
p [b % 3, b % -3, -b % 3, -b % -3]
p [9223372036854775808 / -3, -9223372036854775809 / 2]
`, "[6148914691236517205, -6148914691236517206, -6148914691236517206, 6148914691236517205, 4611686018427387904, -4611686018427387904, 4611686018427387904]\n[1, -2, 2, -1]\n[-3074457345618258603, -4611686018427387905]\n"},
	// Integer#divmod/#digits, Float#divmod/#to_int, Array#sum (exact, then
	// Kahan-Babuska, then #+), Math::DomainError: what the AOT fuzzer uses
	{"divmod-digits-sum", `
def t(l); r = yield; puts "#{l} = #{r.inspect}"; rescue => e; puts "#{l} raised #{e.class}: #{e.message}"; end
t("7.divmod(2.0)") { 7.divmod(2.0) }; t("7.divmod(-2.5)") { 7.divmod(-2.5) }; t("-7.divmod(2)") { -7.divmod(2) }
t("7.divmod(0)") { 7.divmod(0) }; t("7.divmod(0.0)") { 7.divmod(0.0) }; t("(2**64).divmod(-3)") { (2**64).divmod(-3) }
t("7.divmod(2**64)") { 7.divmod(2**64) }; t("-7.divmod(2**64)") { -7.divmod(2**64) }; t("7.divmod(nil)") { 7.divmod(nil) }
t("7.5.divmod(2)") { 7.5.divmod(2) }; t("-9223372036854775808.divmod(-1)") { -9223372036854775808.divmod(-1) }
t("-7.5.divmod(2)") { -7.5.divmod(2) }; t("1e30.divmod(7)") { 1e30.divmod(7) }; t("(0.0/0).divmod(1)") { (0.0/0).divmod(1) }; t("7.divmod(1.0/0)") { 7.divmod(1.0/0) }
t("0.digits") { 0.digits }; t("-1.digits") { -1.digits }; t("255.digits(16)") { 255.digits(16) }; t("5.digits(1)") { 5.digits(1) }
t("5.digits(-2)") { 5.digits(-2) }; t("5.digits(0)") { 5.digits(0) }; t("(2**64).digits(2**33)") { (2**64).digits(2**33) }; t("10.digits(2**64)") { 10.digits(2**64) }; t("5.digits(2.5)") { 5.digits(2.5) }
t("(2**70).digits.size") { [(2**70).digits.size, (2**70).digits.first(3), 1234.digits(100)] }
t("Math::DomainError") { [Math::DomainError.ancestors.include?(ArgumentError), Math::DomainError.name] }
t("sum") { [[1, 2].sum(10), [0.1, 0.2, 0.3].sum, [0.1, 0.2, 0.3].sum(0.0), [1, 0.1, 0.2].sum, [3.0, 1e100, -1e100].sum, [1.0/0, -1.0/0].sum, [Float::NAN, 1.0].sum.nan?, ["a", "b"].sum(""), [[1], [2]].sum([]), [1, 2].sum { |x| x * 10 }, [2**64, -1].sum, [1, 2.5, 3].sum] }
t("sum2") { [[].sum, [].sum(0.0), [9223372036854775807, 1].sum, [2**64, 0.5].sum, [0.1, 2**64, 0.2].sum, [1, 2].sum(2**70)] }
t("sum err") { ["a"].sum }; t("sum nil") { [1, nil].sum }; t("sum float then str") { [1.0, "a"].sum }
t("sum mut") { a = [1, 2, 3]; a.sum { |x| a << 9 if a.size < 5; x } }
t("sum break") { [1, 2, 3].sum { |x| break :out if x == 2; x } }
`, "7.divmod(2.0) = [3, 1.0]\n7.divmod(-2.5) = [-3, -0.5]\n-7.divmod(2) = [-4, 1]\n7.divmod(0) raised ZeroDivisionError: divided by 0\n7.divmod(0.0) raised ZeroDivisionError: divided by 0\n(2**64).divmod(-3) = [-6148914691236517206, -2]\n7.divmod(2**64) = [0, 7]\n-7.divmod(2**64) = [-1, 18446744073709551609]\n7.divmod(nil) raised TypeError: nil can't be coerced into Integer\n7.5.divmod(2) = [3, 1.5]\n-9223372036854775808.divmod(-1) = [9223372036854775808, 0]\n-7.5.divmod(2) = [-4, 0.5]\n1e30.divmod(7) = [142857142857142852444009529344, 5.0]\n(0.0/0).divmod(1) raised FloatDomainError: NaN\n7.divmod(1.0/0) = [0, 7.0]\n0.digits = [0]\n-1.digits raised Math::DomainError: out of domain\n255.digits(16) = [15, 15]\n5.digits(1) raised ArgumentError: invalid radix 1\n5.digits(-2) raised ArgumentError: negative radix\n5.digits(0) raised ArgumentError: invalid radix 0\n(2**64).digits(2**33) = [0, 2147483648]\n10.digits(2**64) = [10]\n5.digits(2.5) = [1, 0, 1]\n(2**70).digits.size = [22, [4, 2, 4], [34, 12]]\nMath::DomainError = [false, \"Math::DomainError\"]\nsum = [13, 0.6, 0.6, 1.3, 3.0, NaN, true, \"ab\", [1, 2], 30, 18446744073709551615, 6.5]\nsum2 = [0, 0.0, 9223372036854775808, 1.8446744073709552e+19, 1.8446744073709552e+19, 1180591620717411303427]\nsum err raised TypeError: String can't be coerced into Integer\nsum nil raised TypeError: nil can't be coerced into Integer\nsum float then str raised TypeError: String can't be coerced into Float\nsum mut = 24\nsum break = :out\n"},
	{"mrblib", `
p [2, 4, 6].all? { |x| x.even? }, [2, 3, 6].all? { |x| x.even? }
p [1, 3, 5].any? { |x| x.even? }, [1, 2, 5].any? { |x| x.even? }
p [1, 2, 3, 4].detect { |x| x > 2 }, [1, 2].find(-> { :none }) { |x| x > 5 }
p [1, 2, 3, 4].find_all { |x| x.even? }, [1, 2, 3, 4].reject { |x| x.even? }
p ["a", 1, "b", 2].grep(String) { |s| s.upcase }
p [1, 2, 3].include?(2), [1, 2, 3].include?(9)
p [1, 2, 3, 4].inject(:+), [1, 2, 3, 4].reduce(10) { |acc, x| acc + x }
ewi = []; [:a, :b].each_with_index { |v, i| ewi << [v, i] }; p ewi
p [1, 2, 3, 4].partition { |x| x.even? }
p [3, 1, 2].min, [3, 1, 2].max, (1..3).entries
p [1, 2, 3].hash == [1, 2, 3].hash, [1, 2, 3].hash != [1, 2, 4].hash

class Box
  include Comparable
  attr_reader :v
  def initialize(v) = @v = v
  def <=>(o) = @v <=> o.v
end
a, b, c = Box.new(1), Box.new(2), Box.new(2)
p a < b, a <= b, b == c, b > a, b >= c, b.between?(a, Box.new(3))

idx = []; [:x, :y].each_index { |i| idx << i }; p idx
arr = [1, 2, 3]; arr.collect! { |x| x * 2 }; p arr
arr.map! { |x| x + 1 }; p arr

h = {a: 1, b: 2}
p h.delete(:a), h.delete(:z) { |k| "miss:#{k}" }, h
p h.merge({b: 20, c: 30}) { |k, v1, v2| v1 + v2 }
ks = []; h.each_key { |k| ks << k }; vs = []; h.each_value { |v| vs << v }; p ks, vs
p({a: 1, b: 2, c: 3}.select { |k, v| v > 1 }, {a: 1, b: 2, c: 3}.reject { |k, v| v > 1 })

p 4.next, 4.succ
steps = []; 1.step(7, 2) { |i| steps << i }; p steps
fsteps = []; 1.0.step(2.0, 0.5) { |f| fsteps << f }; p fsteps

lines = []; "a\nb\nc".each_line { |l| lines << l }; p lines
bytes = []; "ABC".each_byte { |x| bytes << x }; p bytes
p "hello world".sub("o", "X"), "hello world".gsub("l", "L")
p "foo".gsub("o", "[\\&]"), "a\\b".gsub("\\", "/")
p "hello".gsub("l") { |m| m.upcase }
s = "hello"; p s.sub!("l", "L"); p s.gsub!("l", "L")

e1 = NameError.new("bad", :foo)
e2 = NoMethodError.new("nm", :bar, [1, 2])
p e1.name, e2.name, e2.args
`, "true\nfalse\nfalse\ntrue\n3\n:none\n[2, 4]\n[1, 3]\n[\"A\", \"B\"]\ntrue\nfalse\n10\n20\n[[:a, 0], [:b, 1]]\n[[2, 4], [1, 3]]\n1\n3\n[1, 2, 3]\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\ntrue\n[0, 1]\n[2, 4, 6]\n[3, 5, 7]\n1\n\"miss:z\"\n{b: 2}\n{b: 22, c: 30}\n[:b]\n[2]\n{b: 2, c: 3}\n{a: 1}\n5\n5\n[1, 3, 5, 7]\n[1.0, 1.5, 2.0]\n[\"a\\n\", \"b\\n\", \"c\"]\n[65, 66, 67]\n\"hellX world\"\n\"heLLo worLd\"\n\"f[o][o]\"\n\"a/b\"\n\"heLLo\"\n\"heLlo\"\n\"heLLo\"\n:foo\n:bar\n[1, 2]\n"},
	{"math", `
def t(l); r = yield; puts "#{l} = #{r.inspect}"; rescue => e; puts "#{l} raised #{e.class}: #{e.message}"; end
t("10.digits(1e30)") { 10.digits(1e30) }
t("(-1).digits(1)") { (-1).digits(1) }
t("(-1).digits(-2)") { (-1).digits(-2) }
t("Math") { [(Math::PI * 1000).round, (Math::E * 1000).round, Math.sqrt(16), Math.cbrt(27), Math.sin(0), Math.cos(0), Math.tan(0), Math.exp(0), Math.log(Math::E), Math.log(8, 2), Math.log2(16), Math.log10(1000), Math.hypot(3, 4), Math.atan2(0, 1), Math.frexp(12.0), Math.ldexp(0.75, 4)] }
t("Math.sqrt(-1)") { Math.sqrt(-1) }
t("Math.log(-1)") { Math.log(-1) }
t("Math.acos(2)") { Math.acos(2) }
t("Math.acosh(0.5)") { Math.acosh(0.5) }
t("Math.log(0)") { Math.log(0) }
t("Math.sqrt(nan)") { Math.sqrt(Float::NAN).nan? }
`, "10.digits(1e30) = [10]\n(-1).digits(1) raised Math::DomainError: out of domain\n(-1).digits(-2) raised Math::DomainError: out of domain\nMath = [3142, 2718, 4.0, 3.0, 0.0, 1.0, 0.0, 1.0, 1.0, 3.0, 4.0, 3.0, 5.0, 0.0, [0.75, 4], 12.0]\nMath.sqrt(-1) raised Math::DomainError: Numerical argument is out of domain - sqrt\nMath.log(-1) raised Math::DomainError: Numerical argument is out of domain - log\nMath.acos(2) raised Math::DomainError: Numerical argument is out of domain - acos\nMath.acosh(0.5) raised Math::DomainError: Numerical argument is out of domain - acosh\nMath.log(0) = -Infinity\nMath.sqrt(nan) = true\n"},
	{"prepend", `
module P1; def f = "P1>" + super; end
module P2; def f = "P2>" + super; end
module Inc; def f = "Inc>" + super; end
class Base; def f = "Base"; end
class C < Base
  include Inc
  prepend P1, P2
  def f = "C>" + super
  def g = "g"
end
p C.ancestors.first(6)
p C.new.f, C.new.g
module P1; def g = "P1g>" + super; end
p C.new.g
`, "[P1, P2, C, Inc, Base, Object]\n\"P1>P2>C>Inc>Base\"\n\"g\"\n\"P1g>g\"\n"},
	{"fib", `def fib(n) = n < 2 ? n : fib(n-1) + fib(n-2); puts fib(20)`, "6765\n"},
	{"literals", `p 1, -3, 300, 70000, 1.5, 1e100, :s, "a\n", nil, true, [1, [2]], {a: 1, "b" => 2}, 1..3`,
		"1\n-3\n300\n70000\n1.5\n1.0e+100\n:s\n\"a\\n\"\nnil\ntrue\n[1, [2]]\n{a: 1, \"b\" => 2}\n1..3\n"},
	{"bigint", `x = 2**64; p x, x * x, 10**20 / 3, -(2**70) / 7`,
		"18446744073709551616\n340282366920938463463374607431768211456\n33333333333333333333\n-168655945816773043347\n"},
	{"overflow", `p 9223372036854775807 + 1, -9223372036854775808 - 1, 3037000500 * 3037000500`,
		"9223372036854775808\n-9223372036854775809\n9223372037000250000\n"},
	{"class", `
class Animal
  attr_reader :name
  def initialize(name) = @name = name
  def to_s = "#{self.class.name}(#{@name})"
  def speak = "..."
end
class Dog < Animal
  def speak = "Woof from #{name}, not #{super}"
end
d = Dog.new("Rex")
puts d, d.speak, Dog.superclass, Dog.ancestors.include?(Kernel)
`, "Dog(Rex)\nWoof from Rex, not ...\nAnimal\ntrue\n"},
	{"args", `
def m(a, b = 2, *r, c, k: 5, **o, &blk) = [a, b, r, c, k, o, blk&.call]
p m(1, 9)
p m(1, 2, 3, 4, 5, k: 6, z: 7) { :b }
def opt(a, b = a * 2, c = b + 1) = [a, b, c]
p opt(1), opt(1, 5), opt(1, 5, 0)
`, "[1, 2, [], 9, 5, {}, nil]\n[1, 2, [3, 4], 5, 6, {z: 7}, :b]\n[1, 2, 3]\n[1, 5, 6]\n[1, 5, 0]\n"},
	{"blocks", `
def twice = [yield(1), yield(2)]
p twice { |x| x * 10 }
a = []
[1, 2, 3].each { |x| a << x * x }
p a, (1..4).to_a.map { _1 + 1 }
sum = 0
3.times { |i| sum += i }
p sum
p [[1, 2], [3, 4]].map { |x, y| x + y }
counter = 0
inc = -> { counter += 1 }
inc.(); inc.call
p counter
`, "[10, 20]\n[1, 4, 9]\n[2, 3, 4, 5]\n3\n[3, 7]\n2\n"},
	{"break-next-return", `
r = [1, 2, 3, 4].each { |x| break x * 100 if x == 3 }
p r
p [1, 2, 3].map { |x| next 0 if x == 2; x }
def find = [5, 6, 7].each { |x| return x if x > 5 }
p find
def yb = yield
p(yb { break 42 })
`, "300\n[1, 0, 3]\n6\n42\n"},
	{"exceptions", `
class MyErr < StandardError; end
def f
  raise MyErr, "boom"
rescue ArgumentError
  :wrong
rescue MyErr => e
  "caught #{e.message} #{e.class}"
ensure
  puts "ensure"
end
puts f
begin
  [1].each { |x| raise "in block" }
rescue => e
  p e
end
def g
  return 1
ensure
  puts "g-ensure"
end
p g
x = begin; no_such_method_xyz(1); rescue NoMethodError => e; e.class; end
p x
begin; nil.foo; rescue NoMethodError => e; puts e.message; end
begin; 1 / 0; rescue ZeroDivisionError => e; puts e.message; end
p((begin; raise "a"; rescue; retry_ok = true; end))
`, "ensure\ncaught boom MyErr\n#<RuntimeError: in block>\ng-ensure\n1\nNoMethodError\nundefined method 'foo' for nil\ndivided by 0\ntrue\n"},
	{"loops", `
i = 0
while i < 5
  i += 1
  next if i == 2
  break if i == 4
end
p i
r = 0
for k in 1..3 do r += k end
p r
x = 0
begin
  x += 1
  raise "e" if x < 3
rescue
  retry
end
p x
p (loop do break :out end)
`, "4\n6\n3\n:out\n"},
	{"modules-consts", `
module Greet
  HELLO = "hi"
  def greet = "#{HELLO} #{name}"
end
class P
  include Greet
  def name = "pat"
end
p P.new.greet, Greet::HELLO, P.include?(Greet)
module Outer; X = 1; class Inner; def x = X; end; end
p Outer::Inner.new.x
`, "\"hi pat\"\n\"hi\"\ntrue\n1\n"},
	{"strings-hashes", `
s = "abc"
s << "def"
p s.length, s.upcase, s.reverse, "#{s}-#{1 + 1}", "x" * 3
h = Hash.new(0)
"a b a c a".split.each { |w| h[w] += 1 }
p h, h.keys, h["a"], h.fetch("b")
p [3, 1, 2].sort, [1, 2, 3].inject(:+), [1, 2, 3].reduce { |a, b| a * b }
`, "6\n\"ABCDEF\"\n\"fedcba\"\n\"abcdef-2\"\n\"xxx\"\n{\"a\" => 3, \"b\" => 1, \"c\" => 1}\n[\"a\", \"b\", \"c\"]\n3\n1\n[1, 2, 3]\n6\n6\n"},
	{"method-missing-send", `
class Dyn
  def method_missing(name, *args) = "#{name}:#{args.inspect}"
  def respond_to_missing?(n, p = false) = true
end
p Dyn.new.hello(1, 2)
p 5.send(:+, 3), [1, 2].map(&:to_s)
`, "\"hello:[1, 2]\"\n8\n[\"1\", \"2\"]\n"},
	{"singleton-and-class-methods", `
class K
  def self.make = new
  class << self
    def kind = :k
  end
end
o = Object.new
def o.hi = :hi
p K.make.class, K.kind, o.hi
`, "K\n:k\n:hi\n"},
	{"floats", `p 0.1 + 0.2, 1.0 / 3, 2.0 ** 0.5, 1e16, 1e15, 0.0001, 0.00001, -0.0, 7 / 2, -7 / 2, 7 % -3, 10.0.to_i`,
		"0.30000000000000004\n0.3333333333333333\n1.4142135623730951\n1.0e+16\n1.0e+15\n0.0001\n1.0e-05\n-0.0\n3\n-4\n-2\n10\n"},
}

func TestRunPrograms(t *testing.T) {
	for _, tc := range runTests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := run(t, tc.src)
			if err != nil {
				t.Fatalf("error: %v\noutput so far:\n%s", err, got)
			}
			if got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}

// TestExpectationsMatchMRI runs the programs under MRI 4.1, the reference
// (opt-in with PURE_CHECK_MRI=1; RUBY overrides the binary), so the
// expected outputs are CRuby's, not ours. Not the `ruby` on PATH.
func TestExpectationsMatchMRI(t *testing.T) {
	if os.Getenv("PURE_CHECK_MRI") == "" {
		t.Skip("set PURE_CHECK_MRI=1 (and RUBY) to compare with MRI")
	}
	ruby := os.Getenv("RUBY")
	if ruby == "" {
		home, _ := os.UserHomeDir()
		ruby = filepath.Join(home, ".local/share/mise/installs/ruby/4.1.0-preview1/bin/ruby")
	}
	if _, err := os.Stat(ruby); err != nil {
		t.Skipf("MRI 4.1 not found at %s (set RUBY)", ruby)
	}
	for _, tc := range runTests {
		out, err := exec.Command(ruby, "-e", tc.src).CombinedOutput()
		if err != nil || string(out) != tc.want {
			t.Errorf("%s: MRI says (%v):\n%s\nwant:\n%s", tc.name, err, out, tc.want)
		}
	}
}

func TestUncaughtException(t *testing.T) {
	_, err := run(t, "def f = raise(ArgumentError, 'bad')\nf")
	if err == nil || err.Error() != "bad (ArgumentError)" {
		t.Fatalf("err = %v", err)
	}
	re := err.(*RubyError)
	bt := re.Exception().exc().backtrace
	if bt.Type() != MrbTTArray || len(bt.ary().a) < 2 || !strings.Contains(bt.ary().a[0].String(), "t.rb:1") {
		t.Errorf("backtrace = %v", bt.Array())
	}
}

func TestGoMethodsAndCallbacks(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	var out bytes.Buffer
	mrb.Stdout = &out
	calc := mrb.DefineClass("Calc", nil)
	mrb.DefineMethodV(calc, "twice", func(mrb *MrbState, self Value) Value {
		v, err := mrb.Yield(mrb.GetArgsBlock(), mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.numArith(OpMUL, v, IntValue(2))
	}, ArgsReq(1))
	mrb.DefineMethodV(calc, "fail", func(mrb *MrbState, self Value) Value {
		return mrb.Raise(mrb.EArgumentError(), "from Go")
	}, ArgsNone())
	bin := compile(t, `
c = Calc.new
p c.twice(20) { |x| x + 1 }
p c.twice(1) { |x| break :broke }
begin; c.fail; rescue ArgumentError => e; p e.message; end
begin; c.twice; rescue ArgumentError => e; p e.message; end
def ruby_side(a, b) = a * b
`, false)
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatal(err)
	}
	want := "42\n:broke\n\"from Go\"\n\"wrong number of arguments (given 0, expected 1)\"\n"
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
	v, err := mrb.Funcall(mrb.TopSelf(), "ruby_side", IntValue(6), IntValue(7))
	if err != nil || v.Int() != 42 {
		t.Errorf("Funcall = %v, %v", v.Int(), err)
	}
}

func TestExtensionOpcodeAndDebugTag(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	// a hand-assembled irep: R1 = 41; EXTOP R1 (R1 += 1); RETURN R1
	const opInc = Opcode(200)
	ok := mrb.RegisterOpcode(opInc, "INC", FmtB, func(mrb *MrbState, ci *CallInfo, regs []Value, in Insn) error {
		regs[in.A] = IntValue(regs[in.A].Int() + 1)
		return nil
	})
	if !ok || mrb.RegisterOpcode(OpADD, "X", FmtB, nil) {
		t.Fatal("RegisterOpcode")
	}
	seen := false
	mrb.RegisterDebugTag(7, func(mrb *MrbState, ci *CallInfo, regs []Value, a uint32, c uint16) error {
		seen = a == 1 && c == 3
		return nil
	})
	// a hook that jumps: SKIP sets the frame's pc past the next instruction
	const opSkip = Opcode(201)
	mrb.RegisterOpcode(opSkip, "SKIP", FmtZ, func(mrb *MrbState, ci *CallInfo, regs []Value, in Insn) error {
		ci.pc += 1
		return nil
	})
	ir := &Irep{Nlocals: 1, Nregs: 3, Iseq: []byte{
		byte(OpLOADI8), 1, 41,
		byte(opInc), 1,
		byte(opSkip),
		byte(OpLOADI_0), 1, // skipped
		byte(OpDEBUG), 1, 7, 3,
		byte(OpRETURN), 1,
	}}
	v, err := mrb.RunIrep(ir)
	if err != nil || v.Int() != 42 || !seen {
		t.Fatalf("v=%d err=%v seen=%v", v.Int(), err, seen)
	}
}
