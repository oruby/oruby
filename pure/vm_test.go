package pure

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

var runTests = []struct{ name, src, want string }{
	{"proc-arity-around-callback", `
def with_renderer(renderer)
  [renderer, yield]
end

callback = proc { |controller, action| with_renderer(controller, &action) }
if callback.arity == 2
  p callback.call(:controller, -> { :action })
else
  p callback.arity
end
p [proc {}.arity, proc { |a, b = 1| }.arity, proc { |a, *b, c| }.arity, ->(a, b = 1) {}.arity]
`, "[:controller, :action]\n[0, 1, -3, -2]\n"},
	{"hash-each-pair-arguments", `
h = {[:array_key] => {nested: true}, :second => 2}
separate = []
h.each_pair do |key, value|
  next if key == :second
  separate << [key, value]
end
p separate

p h.each { |key, value| break [key, value] }
p h.each { |pair| break pair }
p h.each { |*args| break args }
p h.each { |(key, value)| break [key, value] }

one = []
h.each(&->(pair) { one << pair })
p one
begin
  h.each(&->(key, value) {})
rescue ArgumentError => e
  p e.message
end
`, "[[[:array_key], {nested: true}]]\n[[:array_key], {nested: true}]\n[[:array_key], {nested: true}]\n[[[:array_key], {nested: true}]]\n[[:array_key], {nested: true}]\n[[[:array_key], {nested: true}], [:second, 2]]\n\"wrong number of arguments (given 1, expected 2)\"\n"},
	{"structural-hash-keys", `
a = {name: "book", count: 1}
b = {count: 1, name: "book"}
c = {name: "book", count: 1.0}
p [a.eql?(b), a.hash == b.hash, a.eql?(c), a.eql?([])]
h = {a => :first}
p [h[b], h[c]]
h[b] = :updated
p [h.size, h[a]]

x, y = {}, {}
x[:self], y[:self] = x, y
p [x.eql?(y), x.hash == y.hash, {x => :cycle}[y]]
y[:extra] = true
p x.eql?(y)

class CustomEqualityHash < Hash; end
a = CustomEqualityHash.new
b = CustomEqualityHash.new
a[:a] = b[:a] = 1
h = {a => :first}
p h[b]
class CustomEqualityHash
  def eql?(other) = false
end
p [h[a], h[b]]

class CollidingHash < Hash
  def hash = 7
end
a, b, c = CollidingHash.new, CollidingHash.new, CollidingHash.new
a[:n], b[:n], c[:n] = 1, 2, 1
h = {a => :first, b => :second}
p [h.size, h[c], h[b]]

class NestedEquality
  def eql?(other) = raise("custom equality")
end
begin
  {a: NestedEquality.new}.eql?({a: NestedEquality.new})
rescue RuntimeError => e
  p e.message
end
`, "[true, true, false, false]\n[:first, nil]\n[1, :updated]\n[true, true, :cycle]\nfalse\n:first\n[:first, nil]\n[2, :first, :second]\n\"custom equality\"\n"},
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
d1, d2 = +"dyn", +"dyn"
class SubS < String; end
r << (-d1).equal?(-d2) << (-d1).equal?(-"dyn") << (-SubS.new("q")).frozen? << (-SubS.new("q")).class
class SubA < Array; end
iv = SubS.new("w")
iv.instance_variable_set(:@t, 7)
r << iv.dup.class << iv.dup.instance_variable_get(:@t) << SubA.new([1]).dup.class << ("\xff".b.dup.encoding == "\xff".b.encoding)
class SB < String; def initialize_copy(o) = (super; @x = 1; self); end
class AB < Array; def initialize_copy(o) = (super; @y = 2); end
sb = SB.new("ab").dup
r << sb << sb.instance_variable_get(:@x) << AB.new([1]).dup << AB.new([1]).dup.instance_variable_get(:@y)
r << String.private_instance_methods(false).include?(:initialize_copy) << Object.private_instance_methods.include?(:initialize_copy)
bstr = -"bin_test".b
r << bstr.frozen? << bstr.encoding.name << (-"bin_test").encoding.name << :"bin_é".name.encoding.name
p r
`, "[true, Float, Integer, true, \"ab   \", \"xyxab\", \"ab\", \"..\u00e9\", \"ab1231\", \"zero width padding\", false, false, true, true, true, false, true, true, true, SubS, SubS, 7, SubA, true, \"ab\", 1, [1], 2, true, true, true, \"ASCII-8BIT\", \"UTF-8\", \"UTF-8\"]\n"},
	// argument layout without a copy of the arguments (vm_enter.go): rest
	// and post parameters overlapping the registers they come from, empty
	// and long rests, optionals before posts, packed (n=15) calls,
	// keywords and auto-splatted block arguments
	{"enter-args-in-place", `
def rp(a, *r, b) = [a, r, b]
def rp2(a, *r, b, c) = [a, r, b, c]
def orp(a, o = :o, *r, b) = [a, o, r, b]
def op(a, o = :o, p = :p, b) = [a, o, p, b]
def rk(a, *r, b, k: 1) = [a, r, b, k]
r = []
r << rp(1, 2) << rp(1, 2, 3) << rp(1, 2, 3, 4, 5)
r << rp2(1, 2, 3) << rp2(1, 2, 3, 4) << rp2(1, 2, 3, 4, 5, 6)
r << orp(1, 2) << orp(1, 2, 3) << orp(1, 2, 3, 4) << orp(1, 2, 3, 4, 5)
r << op(1, 2) << op(1, 2, 3) << op(1, 2, 3, 4)
r << rk(1, 2) << rk(1, 2, 3, k: 9) << rk(1, 2, 3, 4)
args = (1..16).to_a
r << rp(*args) << orp(*args)
r << [[1, 2, 3, 4]].map { |a, *m, z| [a, m, z] }
r << [[1, 2]].map { |a, o = :o, *m, z| [a, o, m, z] }
p r
`, "[[1, [], 2], [1, [2], 3], [1, [2, 3, 4], 5], [1, [], 2, 3], [1, [2], 3, 4], [1, [2, 3, 4], 5, 6], [1, :o, [], 2], [1, 2, [], 3], [1, 2, [3], 4], [1, 2, [3, 4], 5], [1, :o, :p, 2], [1, 2, :p, 3], [1, 2, 3, 4], [1, [], 2, 1], [1, [2], 3, 9], [1, [2, 3], 4, 1], [1, [2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15], 16], [1, 2, [3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15], 16], [[1, [2, 3], 4]], [[1, :o, [], 2]]]\n"},
	// Symbol#to_s/#name/#id2name and Module#name: the same frozen String
	// each time (string.go fstring), as MRI 4.1's
	{"name-fstrings", `
module NmM; end
p :abc.name.equal?(:abc.name), :abc.name.frozen?, :abc.name
p String.name.frozen?, String.name.equal?(String.name), NmM.name, Class.new.name
p :abc.to_s.frozen?, :abc.to_s.equal?(:abc.to_s), :abc.id2name.equal?(:abc.name)
p((begin; :abc.to_s << "x"; rescue FrozenError => e; e.class; end))
`, "true\ntrue\n\"abc\"\ntrue\ntrue\n\"NmM\"\nnil\ntrue\ntrue\ntrue\nFrozenError\n"},
	// zsuper (OP_ARGARY, vm_enter.go vmArgary): the method's current
	// arguments, required/optional/rest/post, keywords and block, also from
	// a block inside the method (read through its env)
	{"zsuper-argary", `
class ZP
  def m(a, b = 2, *r, z) = [a, b, r, z, block_given? ? yield : nil]
  def k(a, *r, x: 1) = [a, r, x]
  def n(a, b) = [a, b]
  def count(*args) = args.size
end
class ZC < ZP
  def m(a, b = 2, *r, z) = super
  def k(a, *r, x: 1)
    a = a * 10
    super
  end
  def n(a, b) = [1].map { super }.first
  def count(*args) = super
end
c = ZC.new
p c.m(1, 9), c.m(1, 3, 9), c.m(1, 3, 4, 5, 9), c.m(1, 3, 4, 9) { :blk }
p c.k(1), c.k(1, 2, 3, x: 4), c.n(5, 6)
p c.count(*(1..20).to_a)
class ZP
  def m(a, b, *r, z) = [:redefined, a, b, r, z, yield]
end
p c.m(2, 3, 4, 8) { :new_block }
`, "[1, 2, [], 9, nil]\n[1, 3, [], 9, nil]\n[1, 3, [4, 5], 9, nil]\n[1, 3, [4], 9, :blk]\n[10, [], 1]\n[10, [2, 3], 4]\n[5, 6]\n20\n[:redefined, 2, 3, [4], 8, :new_block]\n"},
	// Array#initialize forms (rb_ary_initialize; compiled code calls it
	// directly, so Array.new(ary) of a subclass copied nothing), and dup
	// running a subclass's initialize_copy that calls super
	{"array-new-and-subclass-dup", `
class AB < Array; def initialize_copy(o) = (super; @y = 2); end
a = AB.new([1])
d = a.dup
class AD < Array; def initialize_copy(o); p [:o, o]; super; end; end
r = [a, d, d.class, d.instance_variable_get(:@y), AD.new([4]).dup]
r << Array.new([5, 6]) << Array.new(2, :x) << Array.new(3) { |i| i * i } << Array.new
r << (Array.new(-1) rescue $!.message) << (Array.new("x") rescue $!.class) << Array.new(2.0)
r << Array.new(Struct.new(:to_ary).new([7]))
x = [1, 2]; x.send(:initialize); r << x
p r
`, "[:o, [4]]\n[[1], [1], AB, 2, [4], [5, 6], [:x, :x], [0, 1, 4], [], \"negative array size\", TypeError, [nil, nil], [7], []]\n"},
	// Module#const_added after a constant is defined (assignment, class
	// before inherited and its body, module, const_set, autoload; not a
	// reopened class): Zeitwerk defines a namespace's autoloads from it
	{"const-added", `
$log = []
class Base
  def self.inherited(k) = ($log << [:inherited, k.name])
end
module M
  def self.const_added(n) = ($log << [:added, n, const_defined?(n, false)])
  X = 1
  class C < Base; $log << :body; end
  module D; end
  const_set(:E, 2)
  autoload :F, "nope"
  class C; end
  X2 = X
end
p $log
p Module.private_instance_methods(false).include?(:const_added)
autoload :Lz, "nope"
module Mx; Y = 1; end
class Kx; include Mx; end
p [Object.const_defined?(:Lz), Kx.const_defined?(:Y), Kx.const_defined?(:Y, false), Kx.const_defined?(:String), Kx.const_defined?(:String, false), Mx.const_defined?(:String), Object.const_defined?("Mx::Y"), Object.const_defined?(:Nope)]
`, "[[:added, :X, true], [:added, :C, true], [:inherited, \"M::C\"], :body, [:added, :D, true], [:added, :E, true], [:added, :F, true], [:added, :X2, true]]\ntrue\n[true, true, false, true, false, true, true, false]\n"},
	// exit, abort and SystemExit as MRI's (exit.go)
	{"exit-and-abort", `
r = []
begin; exit; rescue SystemExit => e; r << [e.status, e.success?, e.message]; end
begin; exit(false); rescue SystemExit => e; r << [e.status, e.success?]; end
begin; exit(3); rescue SystemExit => e; r << e.status; end
begin; abort; rescue SystemExit => e; r << [e.status, e.message]; end
r << (exit("x") rescue $!.class)
r << [SystemExit.new.status, SystemExit.new(false).success?, SystemExit.new(2, "m").message, SystemExit.new("only msg").message, SystemExit.new("only msg").status]
p r
`, "[[0, true, \"exit\"], [1, false], 3, [1, \"exit\"], TypeError, [0, false, \"m\", \"only msg\", 0]]\n"},
	// an autoload stays registered after its file fails to load: the next
	// lookup tries again, lexically or by path, and autoload? still names it
	{"autoload-retry", `
module SC; end
SC.autoload(:Configuration, "nope_sc_cfg")
$r = []
module SC
  $r << (begin; Configuration; rescue LoadError, NameError => e; e.class; end)
end
$r << (begin; SC::Configuration; rescue LoadError, NameError => e; e.class; end)
$r << SC.autoload?(:Configuration)
p $r
`, "[LoadError, LoadError, \"nope_sc_cfg\"]\n"},
	// Integer#size (concurrent-ruby reads it at load time)
	{"integer-size", `
p [1.size, (-1).size, (2**62).size, (2**63).size, (2**64).size, (2**128).size, (-(2**100)).size, (2**63 - 1).size]
`, "[8, 8, 8, 8, 9, 17, 13, 8]\n"},
	// methods from mruby's extension gems' Ruby (mrbgems.mrb, loaded after
	// pure's Go methods, adding only missing ones)
	{"ext-gem-methods", `
a = [3, 1, 4, 1, 5, 9, 2, 6]
r = []
r << a.each_slice(3).to_a << a.each_cons(7).to_a.size << a.tally << a.sum << a.min_by { -_1 } << a.max_by { -_1 }
r << a.minmax_by { _1 % 5 } << a.zip(a.reverse).first(2) << a.uniq << a.take_while { _1 < 4 } << a.drop(5)
r << a.none? { _1 > 9 } << a.grep_v(1..3) << a.filter(&:even?) << a.find_index(5) << a.drop_while { _1 < 4 }
r << (1..6).each_slice(2).map(&:sum) << {a: 1, b: nil}.filter { |k, v| v } << {a: {b: 2}}.dig(:a, :b)
r << "hello".chars.tally.max_by(&:last) << [[1, 2], [3, 4]].sum([]) << (1..4).sum { _1 * 2 }
p r
`, "[[[3, 1, 4], [1, 5, 9], [2, 6]], 2, {3 => 1, 1 => 2, 4 => 1, 5 => 1, 9 => 1, 2 => 1, 6 => 1}, 31, 9, 1, [5, 4], [[3, 6], [1, 2]], [3, 1, 4, 5, 9, 2, 6], [3, 1], [9, 2, 6], true, [4, 5, 9, 6], [4, 2, 6], 4, [4, 1, 5, 9, 2, 6], [3, 7, 11], {a: 1}, 2, [\"l\", 2], [1, 2, 3, 4], 20]\n"},
	// Array methods mruby keeps in C (array_ext.go)
	{"array-ext", `
a = [1, 2, 3, 4, 5]
r = []
r << a.at(1) << a.at(-1) << a.at(9) << a.slice(1, 2) << a.slice(1..) << a.to_ary.equal?(a)
r << a.values_at(0, 2, 9, -1) << a.values_at(1..2, 4..6) << a.fetch(1) << a.fetch(9, :d) << a.fetch(9) { |i| i * 2 }
r << (a.fetch(9) rescue [$!.class, $!.message]) << a.fetch_values(0, 2) << (a.fetch_values(9) rescue $!.class)
b = [1, 2, 3]; r << b.insert(1, :x, :y) << [1, 2].insert(-1, 9) << [1, 2].insert(-2, 9) << [1].insert(3, 7) << (b.insert(-9, 0) rescue [$!.class, $!.message])
h = [[:a, 1], [:b, 2], :c]; r << h.assoc(:b) << h.rassoc(1) << h.assoc(:z)
r << a.rotate << a.rotate(2) << a.rotate(-1) << [].rotate << (c = [1, 2, 3]; c.rotate!(1); c)
r << [1, 2, 3].fill(0) << [1, 2, 3, 4].fill(0, 2) << [1, 2, 3, 4].fill(0, 1, 2) << [1, 2, 3].fill { |i| i * i } << [1, 2, 3, 4].fill(9, 1..2)
r << [1, 2].union([2, 3], [4]) << [1, 2, 3, 2].difference([2], [3]) << [1, 2, 3, 2].intersection([2, 3], [3, 2])
d = [1, 2, 3, 4, 5]; r << d.slice!(1) << d << d.slice!(1, 2) << d << d.slice!(9) << [1, 2, 3].slice!(1..)
r << a.sample.class << a.sample(3).size << a.sample(9).sort << [].sample << a.shuffle.sort << (e = [3, 1, 2]; e.shuffle!; e.sort)
p r
`, "[2, 5, nil, [2, 3], [2, 3, 4, 5], true, [1, 3, nil, 5], [2, 3, 5, nil, nil], 2, :d, 18, [IndexError, \"index 9 outside of array bounds: -5...5\"], [1, 3], IndexError, [1, :x, :y, 2, 3], [1, 2, 9], [1, 9, 2], [1, nil, nil, 7], [IndexError, \"index -9 too small for array; minimum: -6\"], [:b, 2], [:a, 1], nil, [2, 3, 4, 5, 1], [3, 4, 5, 1, 2], [5, 1, 2, 3, 4], [], [2, 3, 1], [0, 0, 0], [1, 2, 0, 0], [1, 0, 0, 4], [0, 1, 4], [1, 9, 9, 4], [1, 2, 3, 4], [1], [2, 3], 2, [1, 5], [3, 4], [1, 5], nil, [2, 3], Integer, 3, [1, 2, 3, 4, 5], nil, [1, 2, 3, 4, 5], [1, 2, 3]]\n"},
	// defined?(A::B::C): a pending autoload counts for the last name,
	// a missing or non-module segment answers nil (kernelDefinedConstPath)
	{"defined-const-path", `
module R; autoload :T, "nope_t"; X = 1; module In; end; end
p [defined?(R::T), defined?(R::X), defined?(R::Z), defined?(R::In::Nope), defined?(::R::X), defined?(R::X::Y), defined?(Nope::X), defined?(R::In)]
`, "[\"constant\", \"constant\", nil, nil, \"constant\", nil, nil, \"constant\"]\n"},
	// Integer methods pure had not ported (integer_ext.go); the extension
	// gems' Array#bsearch_index uses truncate
	{"integer-ext", `
p [7.truncate, 1234.truncate(-2), -1234.truncate(-2), 5.truncate(2), -7.magnitude, 65.ord, ~5, 5[0], 5[1], 6.bit_length, (-1).bit_length, 12.gcd(18), 4.lcm(6), 12.gcdlcm(18), 3.pow(4), 3.pow(4, 5), 7.remainder(3), -7.remainder(3), 7.fdiv(2), 1.coerce(2.5), 3.numerator, 3.denominator, 0b1010.allbits?(0b10), 0b1010.anybits?(0b101), 0b1010.nobits?(0b101), 10.ceildiv(3)]
p [[1, 3, 5, 7].bsearch_index { _1 >= 4 }, [1, 3, 5, 7].bsearch { _1 >= 4 }, (-6)[1], (2**70)[70], (2**70).bit_length]
`, "[7, 1200, -1200, 5, 7, 65, -6, 1, 0, 3, 0, 6, 12, [6, 36], 81, 1, 1, -1, 3.5, [2.5, 1.0], 3, 1, true, false, true, 4]\n[2, 5, 1, 1, 71]\n"},
	// Struct.new on a Struct subclass makes a subclass of it (Faraday::Options)
	{"struct-subclass-new", `
class Opts < Struct; def self.m = :m; def hi = :hi; end
K = Opts.new(:a, :b)
x = K.new(1, 2)
p [K.superclass, K.m, x.a, x.hi, x.to_a, K.members, Struct.new(:z).superclass]
`, "[Opts, :m, 1, :hi, [1, 2], [:a, :b], Struct]\n"},
	{"struct-super-initialize", `
Field = Struct.new(:name, :options, :block) do
  def initialize(*)
    super
    self.name = name.to_s.upcase
  end
end
class InheritedField < Field; end
field = Field.new(:name, {if: :active})
p [field.name, field.options[:if], field.block]
p InheritedField.new(:name, {}, :block).to_a
`, "[\"NAME\", :active, nil]\n[\"NAME\", {}, :block]\n"},
	{"data-record", `
Result = Data.define(:created, :skipped) do
  def total = created + skipped
end
first = Result.new(2, 5)
second = Result[skipped: 4, created: 3]
p [first.total, first.frozen?, second.created, second.skipped, second.respond_to?(:created=)]
p [first.to_h[:created], Result.members]
p (Result.new(1) rescue $!.class)
`, "[7, true, 3, 4, false]\n[2, [:created, :skipped]]\nArgumentError\n"},
	{"string-to-rational", `
p ["0.6.8".to_r, " -1_2.5e-1suffix".to_r, "1/2.3".to_r, "none".to_r]
p ("1/0".to_r rescue $!.class)
key = "2/4".to_r
p [{key => :found}.fetch(0.5r), key.eql?(0.5r), key.hash == 0.5r.hash, key.eql?(0.5)]
`, "[(3/5), (-5/4), (10/23), (0/1)]\nZeroDivisionError\n[:found, true, true, false]\n"},
	{"string-dump", `
p ["é😀".dump == '"\u00E9\u{1F600}"', "\xff".b.dump == '"\xFF"'.b]
p ["\x00\b".dump == '"\x00\b"', '#{foo}'.dump == '"\#{foo}"']
p ["é😀".length, "é😀".b.length, "é😀".b.size]
`, "[true, true]\n[true, true]\n[2, 6, 6]\n"},
	{"format-inspect", `
p ["token == %p" % [:T_NUMBER], "%p.include?" % [[:T_QUOTED, :T_LITERAL]], "%p %04d" % [:x, 12]]
`, "[\"token == :T_NUMBER\", \"[:T_QUOTED, :T_LITERAL].include?\", \":x 0012\"]\n"},
	// MonitorMixin's mon_initialize and friends (the logger gem's LogDevice)
	{"monitor-mixin", `
require "monitor"
class LD; include MonitorMixin; def initialize; mon_initialize; end; end
d = LD.new
r = [d.mon_locked?, d.try_mon_enter, d.mon_locked?, d.mon_owned?]
d.mon_exit
r << d.mon_locked? << d.mon_synchronize { :in } << (d.send(:mon_check_owner) rescue $!.class) << MonitorMixin.private_instance_methods(false).include?(:mon_initialize) << MonitorMixin.private_instance_methods(false).include?(:mon_check_owner)
p r
`, "[false, true, true, true, false, :in, ThreadError, true, true]\n"},
	{"fiber-channel-handoff", `
require "monitor"
root = Fiber.current
Fiber[:key] = :root
mutex = Mutex.new
f = Fiber.new do |n, scale:|
  Fiber[:key] = :child
  p [Fiber.current == root, Thread.current == Thread.main, mutex.owned?, Fiber[:key]]
  begin
    x = Fiber.yield(n * scale, Fiber[:key])
    raise "fiber failure" if x == :fail
    x
  ensure
    p :ensured
  end
end
p mutex.synchronize { f.resume(3, scale: 4) }
p [f.alive?, Fiber[:key]]
begin; f.resume(:fail); rescue RuntimeError => e; p e.message; end
p f.alive?
begin; f.resume; rescue FiberError => e; p e.class; end
a = Fiber.new { Fiber.yield(:nested); :returned }
b = Fiber.new { Fiber.yield(a.resume); a.resume }
p [b.resume, b.resume, a.alive?]
monitor = Monitor.new
Thread.current[:local] = :root
Thread.current.thread_variable_set(:shared, :shared)
probe = Fiber.new do
  [monitor.mon_locked?, monitor.mon_owned?, monitor.try_enter, Fiber.blocking?,
   Thread.current[:local], Thread.current.thread_variable_get(:shared)]
end
p monitor.synchronize { probe.resume }
Fiber.new { Fiber.yield(:parked) }.resume
`, "[false, true, false, :child]\n[12, :child]\n[true, :root]\n:ensured\n\"fiber failure\"\nfalse\nFiberError\n[:nested, :returned, false]\n[true, false, false, false, nil, :shared]\n"},
	{"ruby-threads-and-queues", `
request = Queue.new
response = Queue.new
worker = Thread.new do
  Thread.current.thread_variable_set(:role, :worker)
  Fiber.new { response << request.pop * 2 }.resume
  [Thread.current == Thread.main, Thread.current.thread_variable_get(:role)]
end
p [worker.alive?, Thread.list.include?(worker)]
request << 21
p response.pop(timeout: 1)
p worker.value
p [worker.join == worker, worker.alive?, Queue.new.pop(timeout: 0)]
mutex, cv = Mutex.new, ConditionVariable.new
ready = false
reader = Thread.new do
  mutex.synchronize { cv.wait(mutex) until ready }
  :signaled
end
Thread.pass
mutex.synchronize { ready = true; cv.signal }
p reader.value
stopping = Queue.new
entered = Queue.new
t = Thread.new do
  begin
    entered << true
    Queue.new.pop
  ensure
    stopping << :ensured
  end
end
entered.pop
t.kill.join
p stopping.pop(timeout: 1)
`, "[true, true]\n42\n[false, :worker]\n[true, false, nil]\n:signaled\n:ensured\n"},
	{"singleton-class-attached-object", `
o = Object.new
p [o.singleton_class.attached_object.equal?(o), String.singleton_class.attached_object,
   (String.attached_object rescue [$!.class, $!.message])]
`, "[true, String, [TypeError, \"'String' is not a singleton class\"]]\n"},
	{"exception-detailed-message", `
e = ArgumentError.new("first\nsecond")
p e.detailed_message
p e.detailed_message(highlight: false, extra: true)
p RuntimeError.new("").detailed_message
`, "\"first (ArgumentError)\\nsecond\"\n\"first (ArgumentError)\\nsecond\"\n\"unhandled exception\"\n"},
	{"hash-dup-default-proc", `
class HashDefaults
  def initialize
    @value = :default
  end
  def build
    Hash.new { |h,k| h[k] = [@value, k] }
  end
end
original = HashDefaults.new.build
duplicate = original.dup
p [duplicate[:missing], original.empty?, Hash[original][:missing], Hash.new(:value).dup[:missing]]
p({missing: nil, keep: false}.compact.each_pair.to_a)
`, "[[:default, :missing], true, nil, :value]\n[[:keep, false]]\n"},
	{"lexical-refinements", `
class RefinementTarget
  def original; :base; end
end
module LocalRefinements
  refine RefinementTarget do
    def original; [super, :refined]; end
    private
    def helper; :private_helper; end
  end
  refine Integer do
    def +(x); [self, x]; end
  end
end
module Outside
  def self.read; RefinementTarget.new.original; end
end
module Within
  def self.before; RefinementTarget.new.original; end
  using LocalRefinements
  def self.after; RefinementTarget.new.original; end
  def self.sum; 1 + 2; end
  module Behavior
    def call_helper; helper; end
  end
end
class RefinementChild < RefinementTarget
  include Within::Behavior
end
p [Outside.read, Within.before, Within.after, Within.sum, RefinementChild.new.call_helper]
p RefinementTarget.new.original
`, "[:base, :base, [:base, :refined], [1, 2], :private_helper]\n:base\n"},
	{"class-eval-block-lexical-namespace", `
module HookNamespace
  VALUE = :lexical
  INSTALL = proc do
    module Extension
      VALUE = HookNamespace::VALUE
    end
    def hook_value; Extension::VALUE; end
  end
  def self.install(receiver)
    receiver.class_eval(&INSTALL)
  end
end
class HookReceiver
  VALUE = :dynamic
end
HookNamespace.install(HookReceiver)
p [HookNamespace::Extension::VALUE, HookReceiver.const_defined?(:Extension, false), HookReceiver.new.hook_value]
`, "[:lexical, false, :lexical]\n"},
	{"integer-chr-and-string-upto", `
p [233.chr(Encoding::UTF_8), 255.chr.unpack1("H*"), 65.chr("US-ASCII"), (256.chr rescue $!.class), ((2**64).chr rescue $!.class)]
a = []
"a".upto("c") { |c| a << c }
p a
`, "[\"é\", \"ff\", \"A\", RangeError, RangeError]\n[\"a\", \"b\", \"c\"]\n"},
	{"defined-super", `
class Parent
  def inherited_method; end
end
class Child < Parent
  def inherited_method; defined?(super); end
  def own_method; defined?(super); end
end
p [Child.new.inherited_method, Child.new.own_method]
`, "[\"super\", nil]\n"},
	{"defined-method-on-receiver", `
class DefinedReceiver
  def visible; raise "defined? invoked the method"; end
  protected def protected_target; end
  private def private_target; end

  def check(other)
    [defined?(other.visible), defined?(other.protected_target), defined?(other.private_target)]
  end

  def respond_to_missing?(name, include_private)
    raise "defined? requested private methods" if include_private
    name == :dynamic_target
  end
end

def bad_receiver; raise "receiver failed"; end
obj = DefinedReceiver.new
p [defined?(obj.visible), defined?(obj.protected_target), defined?(obj.private_target)]
p obj.check(obj)
p [defined?(obj.dynamic_target), defined?(obj.missing_target), defined?(bad_receiver.visible)]
class DefinedReceiver
  undef_method :visible
end
p defined?(obj.visible)

module DefinedReceiverRefinement
  refine DefinedReceiver do
    def refined_target; end
  end
end
p defined?(obj.refined_target)
using DefinedReceiverRefinement
p defined?(obj.refined_target)
`, "[\"method\", nil, nil]\n[\"method\", \"method\", nil]\n[\"method\", nil, nil]\nnil\nnil\n\"method\"\n"},
	// Float's constants (dentaku reads Float::DIG)
	{"float-constants", `
p Float.constants.sort.map { |c| [c, Float.const_get(c)] }
module Mx; A = 1; end; class Cx; include Mx; B = 2; end; class Dx < Cx; C = 3; end
p [Dx.constants.sort, Dx.constants(false), Mx.constants, Object.constants.include?(:String), Comparable.constants]
`, "[[:DIG, 15], [:EPSILON, 2.220446049250313e-16], [:INFINITY, Infinity], [:MANT_DIG, 53], [:MAX, 1.7976931348623157e+308], [:MAX_10_EXP, 308], [:MAX_EXP, 1024], [:MIN, 2.2250738585072014e-308], [:MIN_10_EXP, -307], [:MIN_EXP, -1021], [:NAN, NaN], [:RADIX, 2]]\n[[:A, :B, :C], [:C], [:A], true, []]\n"},
	// iterators called without a block return an Enumerator (array_methods.go
	// enumWithoutBlock), so chains as each_with_index.map work
	{"blockless-enumerators", `
a = [3, 1, 2]
r = []
r << a.each_with_index.map { |x, i| x * i } << a.map.with_index { |x, i| [x, i] } << a.each_with_index.to_a
r << a.map.class << a.flat_map.class << a.sort_by.with_index { |x, i| -i } << a.group_by.class
r << a.filter_map.with_index { |x, i| x if i > 0 } << a.reverse_each.to_a << a.collect.to_a
h = {a: 1, b: 2}
r << h.transform_values.with_index { |v, i| v + i } << h.transform_keys(a: :x) << h.transform_keys.class
r << h.transform_keys(&:to_s) << h.transform_keys(a: :x) { |k| k.to_s }
r << 3.times.to_a << 1.upto(3).map { |i| i * 2 } << 3.downto(1).to_a << (1..3).each.to_a
r << a.dup.sort_by!.class << a.each_with_object([]).class
p r
`, "[[0, 1, 4], [[3, 0], [1, 1], [2, 2]], [[3, 0], [1, 1], [2, 2]], Enumerator, Enumerator, [2, 1, 3], Enumerator, [1, 2], [2, 1, 3], [3, 1, 2], {a: 1, b: 3}, {x: 1, b: 2}, Enumerator, {\"a\" => 1, \"b\" => 2}, {x: 1, \"b\" => 2}, [0, 1, 2], [2, 4, 6], [3, 2, 1], [1, 2, 3], Enumerator, Enumerator]\n"},
	// Method#parameters, also of a compiled method (the compiler's list,
	// method_object.go aotParameters): ActiveSupport's delegate builds its
	// methods from it
	{"method-parameters", `
class PM
  def a(x, y = 1, *r, z, k:, j: 2, **o, &b) = nil
  def n = nil
  def an(*, **, &) = nil
  def kc(k:, &b) = nil
  def kd(**o, &b) = nil
end
p PM.instance_method(:a).parameters, PM.instance_method(:n).parameters
p PM.new.method(:an).arity, PM.instance_method(:kc).parameters, PM.instance_method(:kd).parameters
`, "[[:req, :x], [:opt, :y], [:rest, :r], [:req, :z], [:keyreq, :k], [:key, :j], [:keyrest, :o], [:block, :b]]\n[]\n-1\n[[:keyreq, :k], [:block, :b]]\n[[:keyrest, :o], [:block, :b]]\n"},
	// a body's default visibility (class_methods.go setDefaultVis; compiled
	// bodies keep it in their AotScope): a bare private/public/protected or
	// module_function applies to the defs after it in that body only
	{"default-visibility", `
module MF
  module_function
  def a = 1
end
module MF
  def b = 2
end
class PV
  def pub = 1
  private
  def priv = 2
  public
  def pub2 = 3
  protected
  def prot = 4
end
class PV
  def again = 5
end
p MF.a, MF.respond_to?(:b), MF.private_instance_methods(false), MF.public_instance_methods(false)
p PV.public_method_defined?(:pub), PV.private_method_defined?(:priv), PV.public_method_defined?(:pub2)
p PV.protected_method_defined?(:prot), PV.public_method_defined?(:again)
`, "1\nfalse\n[:a]\n[:b]\ntrue\ntrue\ntrue\ntrue\ntrue\n"},
	// keyword arguments without copies (vm_enter.go): a Hash vmSendFrom
	// packs from literal k: v pairs is consumed in place (CallInfo.kwFresh);
	// a caller's **h is copied, never changed; no keywords given and no
	// **rest: no Hash at all (KARG/KEY_P/KEYEND take nil as empty)
	{"kwargs-no-copies", `
def req(a:, b: 2) = [a, b]
def rest(a: 1, **o) = [a, o]
def opt(a: 1) = a
def none_ok(x, k: :d) = [x, k]
def bad(a: 1) = a
class KwP
  def k(a: 1, b: 2) = [a, b]
end
class KwC < KwP
  def k(a: 1, b: 2) = super
end
class KwMM
  def method_missing(n, *args, **kw) = [n, args, kw]
end
def r2(*args) = req(*args)
class Object
  ruby2_keywords def r2k(*args) = req(*args)
  # the flagged Hash in args stays the caller's: req gets a copy
  ruby2_keywords def r2k2(*args) = [req(*args), args.last]
end
h = {a: 10, b: 20}
r = []
r << req(a: 1) << req(a: 1, b: 3) << req(**h) << h
r << rest << rest(a: 5, z: 6) << rest(**h) << h
r << opt << opt(a: 4) << none_ok(1) << none_ok(1, k: 2)
r << (begin; bad(c: 1); rescue ArgumentError => e; e.message; end)
r << (begin; req; rescue ArgumentError => e; e.message; end)
r << KwC.new.k << KwC.new.k(b: 5) << KwMM.new.zz(1, q: 2)
r << send(:req, a: 7) << r2k(a: 8, b: 9) << r2k2(a: 6, b: 5)
3.times { |i| r << req(a: i) }
o = rest(a: 1, y: 2)[1]
o[:y] = 3
r << rest(a: 1, y: 2)
p r
`, "[[1, 2], [1, 3], [10, 20], {a: 10, b: 20}, [1, {}], [5, {z: 6}], [10, {b: 20}], {a: 10, b: 20}, 1, 4, [1, :d], [1, 2], \"unknown keyword: :c\", \"missing keyword: :a\", [1, 2], [1, 5], [:zz, [1], {q: 2}], [7, 2], [8, 9], [[6, 5], {a: 6, b: 5}], [0, 2], [1, 2], [2, 2], [1, {y: 2}]]\n"},
	// keywords passed without a Hash (vm_send.go kwUnpackTarget, CallInfo
	// kwbuf): KARG/KEY_P/KEYEND on the pairs; a string key is unknown;
	// private self-calls unpacked, protected calls from another object and
	// method_missing get a Hash; define_method bodies; a keyword value that
	// is itself a keyword call; block keyword parameters
	{"kwargs-unpacked", `
def kk(a: 1, b: 2) = [a, b]
class KwPriv
  def run = [helper(x: 3), other_one(self)]
  def other_one(o) = o.prot(y: 4)
  protected def prot(y: 0) = y
  private def helper(x:) = x
end
class KwDm
  define_method(:dm) { |a:, b: 5| [a, b] }
  def method_missing(n, *a, k: 0) = [n, a, k]
end
def yk = yield(a: 7)
r = []
r << (begin; kk("a" => 1); rescue ArgumentError => e; e.message; end)
r << KwPriv.new.run << KwDm.new.dm(a: 1) << KwDm.new.zz(1, k: 2)
r << kk(a: kk(b: 8), b: kk(a: 6)) << yk { |a: 0| a }
r << ->(a:, b: 2) { [a, b] }.call(a: 1) << proc { |x, k: 1| [x, k] }.call(5, k: 6) << proc { |h| h }.call(a: 1)
r << (begin; kk(a: 1, c: 3); rescue ArgumentError => e; e.message; end)
# a keyword method again through the same site after a keyword-free call:
# the reused frame must not see the earlier call's keywords
def kn(a: :none) = a
# packed positionals (*args) with literal keywords and a block
def kpb(*s, k: 0) = [s, k, block_given? ? yield : nil]
def kpf(*s, &b) = kpb(*s, k: 1, &b)
r << kpf(:x, :y) { :blk } << kpf
kr = []
[[1], nil, [2], nil].each { |x| kr << (x ? kn(a: x) : kn) }
r << kr
p r
`, "[\"unknown keyword: \\\"a\\\"\", [3, 4], [1, 5], [:zz, [1], 2], [[1, 8], [6, 2]], 7, [1, 2], [5, 6], {a: 1}, \"unknown keyword: :c\", [[:x, :y], 1, :blk], [[], 1, nil], [[1], :none, [2], :none]]\n"},
	{"aot-keyword-pair-dispatch", `
class KeywordTarget
  def nested(x:) = x
  def call_with(pos = {}, needed:, option: nested(x: :default))
    [pos, needed, option]
  end
end
def keyword_site(target, value)
  target.call_with({pos: value}, needed: value)
end
t = KeywordTarget.new
p keyword_site(t, 4)
p t.call_with(needed: 3, option: nil)
p t.call_with(**{needed: 5})
begin
  t.call_with(needed: 0, unexpected: 1, more: 2)
rescue ArgumentError => e
  p e.message.include?("unexpected")
end
class KeywordTarget
  def call_with(pos, **rest) = [pos, rest]
end
p keyword_site(t, 7)
`, "[{pos: 4}, 4, :default]\n[{}, 3, nil]\n[{}, 5, :default]\ntrue\n[{pos: 7}, {needed: 7}]\n"},
	// lazy blocks (proc.go escapeProc, Context.releaseEnv): a block handed
	// straight to a call is reused with its env when its frame returns,
	// unless something captured it: an &blk parameter, a closure made in
	// the block or in the method it was given to, define_method, Hash.new,
	// proc, a stored lambda. Each captured block must still work after
	// many other blocks have run (and reused freed ones).
	{"lazy-block-escapes", `
class Keep
  def kept(&b) = (@kept = b)
  def call_kept = @kept.call
end
def mk(v, &b) = -> { b.call(v) }
def churn = (1..50).map { |i| [i].map { |j| j * 2 }.sum }.sum
def rec(n) = n.zero? ? 0 : [n].sum { |x| x + rec(n - 1) }
def ret_from = [1, 2, 3].each { |x| return x * 10 if x == 2 }
def ys(a) = yield(*a)
def two = [[1].map { |x| x + 1 }, [2].map { |x| x + 2 }]
# zsuper in a returned lambda passes the method's block from its env
class SupP; def sup(x) = yield(x); end
class SupC < SupP; def sup(x) = -> { super }; end
def make_sup = SupC.new.sup(4) { |v| v * 5 }
# &blk parameters that only hand the block on keep it lazy (code.go
# blockParamSafe); the others capture it
class Fw
  def call_it(&b) = b.call(2)
  def if_it(x, &b) = b ? b.call(x) : :none
  def fwd_each(a, &b) = a.each(&b)
  def fwd2(a, &b) = fwd_each(a, &b)
  def ret_it(&b) = b
  def keep_iv(&b)
    @iv = b
    :kept
  end
  def iv = @iv
  def clos(&b) = -> { b.call(5) }
  def fwd_keep(k, &b) = k.kept(&b)
  def fwd_hash(&b) = Hash.new(&b)
  def nest_fwd(a, &b) = [a].map { |x| [x, x + 1].map(&b) }
  def nest_keep(&b)
    [1].each { @nk = b }
    :nk
  end
  def nk = @nk
  def nest_lam(&b) = -> { [3, 4].map(&b) }
  # a test of b: b || d returns it (captured); the guard and && forms
  # overwrite the tested copy on the Proc's branch (handed on)
  def or_it(&b) = b || :dflt
  def guard(&b)
    return :g unless b
    b.call(1)
  end
  def and_it(&b) = b && b.call(1)
end
# one creating frame per case: a frame's first block is the one reused
def fw_ret(fw) = fw.ret_it { 1 }
def fw_clos(fw) = fw.clos { |v| v * 3 }
def fw_iv(fw) = fw.keep_iv { 9 }
def fw_keep(fw, k) = fw.fwd_keep(k) { 8 }
def fw_hash(fw) = fw.fwd_hash { |h, x| x * 2 }
def fw_nk(fw) = fw.nest_keep { 6 }
def fw_lam(fw) = fw.nest_lam { |v| v * 10 }
def fw_or(fw) = fw.or_it { 12 }
def fw_make(fw, k)
  [fw_ret(fw), fw_clos(fw), fw_iv(fw), fw_keep(fw, k), fw_hash(fw), fw_nk(fw), fw_lam(fw), fw_or(fw)]
end

r = []
k = Keep.new
[5].each { |v| k.kept { v * 3 } }
l = mk(:from_mk) { |s| s }
saved = []
[1, 2, 3].each { |x| saved << -> { x * 100 } }
cls = Class.new
[:a, :b].each { |n| cls.define_method(n) { n.to_s * 2 } }
hs = [7].map { |d| Hash.new { |h, key| key * d } }
pr = [9].map { |q| proc { q + 1 } }
m = Mutex.new
syn = nil
[4].each { |z| m.synchronize { syn = -> { z * 11 } } }
nested = [1].map { |a| [2].map { |b| -> { a + b } } }.flatten
sup = make_sup
fw = Fw.new
fwk = Keep.new
fwacc = []
fwr = [fw.call_it { |x| x * 7 }, fw.if_it(3) { |x| x + 1 }, fw.if_it(3), fw.fwd2([1, 2]) { |x| fwacc << x },
       fw.nest_fwd(5) { |v| v * 2 }]
fwm = fw_make(fw, fwk)
churn
r << k.call_kept << l.call << saved.map(&:call) << cls.new.a << cls.new.b
r << hs[0][6] << pr[0].call << syn.call << nested[0].call
r << rec(6) << ret_from << ys([1, 2]) { |a, b| a + b } << two
ewi = []
[1, 2, 3].each_with_index { |x, i| ewi << x * i }
r << ewi << [3, 4].map { |x| next x * 2 if x > 3; x }
r << [10, 20].each { |x| break x + 1 }
churn
r << k.call_kept << l.call << saved.map(&:call) << nested[0].call << sup.call
r << fwr << fwacc << fwm[0].call << fwm[1].call << fw.iv.call << fwk.call_kept << fwm[4][21]
r << fw.nk.call << fwm[6].call << fwm[7].call << fw.guard { |x| x + 1 } << fw.guard << fw.and_it { |x| x * 4 }
p r
`, "[15, :from_mk, [100, 200, 300], \"aa\", \"bb\", 42, 10, 44, 3, 21, 20, 3, [[2], [4]], [0, 2, 6], [3, 8], 11, 15, :from_mk, [100, 200, 300], 3, 20, [14, 4, :none, [1, 2], [[10, 12]]], [1, 2], 1, 15, 9, 8, 42, 6, [30, 40], 12, 2, :g, 4]\n"},
	// frozen literals, "lit".-@ (prism.go's frozen_string_literal rewrite):
	// fused into opFString (code.go), one frozen String per content, until
	// String#-@ is redefined or a module with -@ is prepended; a literal a
	// jump enters (the ternary's) stays STRING + send
	{"frozen-literal-uminus", `
def lit = "abc".-@
def lit2 = "abc".-@
def pick(c) = (c ? "p" : "q").-@
r = []
a = lit
r << a << a.frozen? << a.equal?(lit) << a.equal?(lit2) << "abc".-@.equal?(a)
r << (begin; a << "x"; rescue FrozenError => e; e.class; end)
r << pick(true) << pick(false).frozen?
u = +"abc"
r << (-u).frozen? << u.frozen?
class String
  def -@ = "redef:" + self
end
r << lit << lit.frozen? << pick(true)
module Up
  def -@ = "up:" + self
end
String.prepend(Up)
r << lit << lit2
p r
`, "[\"abc\", true, true, true, true, FrozenError, \"p\", true, true, false, \"redef:abc\", false, \"redef:p\", \"up:abc\", \"up:abc\"]\n"},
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
	{"include-prepended-module", `
module M
  def a; :a; end
  prepend Module.new {
    def p_m; :p; end
    def a; [:prep, super]; end
  }
  def b; :b; end
end
class C
  include M
end
module M
  def c; :c; end
end
x = C.new
p [x.a, x.b, x.p_m, x.c]
`, "[[:prep, :a], :b, :p, :c]\n"},
	{"array-pop-shift-n", `
a = [1, 2, 3, 4, 5]
r = [a.pop, a.pop(0), a.pop(2), a.dup]
b = [1, 2, 3, 4, 5]
r << b.shift << b.shift(0) << b.shift(2) << b.dup
r << [1].pop(10) << [1].shift(10)
begin
  [1].pop(-1)
rescue ArgumentError => e
  r << e.class
end
begin
  [1].shift(-1)
rescue ArgumentError => e
  r << e.class
end
p r
`, "[5, [], [3, 4], [1, 2], 1, [], [2, 3], [4, 5], [1], [1], ArgumentError, ArgumentError]\n"},
	{"array-class-bracket", `
class MyAry < Array; end
a = Array[]
b = Array[1, 2, 3]
c = MyAry[1, 2]
p [a, b, c, c.class == MyAry]
`, "[[], [1, 2, 3], [1, 2], true]\n"},
	{"module-function-private", `
module M
  private
  def foo(x) = x + 1
  module_function :foo
end
p M.foo(41)
`, "42\n"},
	{"float-round-ndigits", `
p [1.6.round, 1.234.round(1), 1.236.round(2), 123.4.round(-1)]
`, "[2, 1.2, 1.24, 120]\n"},
	{"string-delete-bang", `
s1 = +"a=b="
r1 = s1.delete!("=")
s2 = +"abc"
r2 = s2.delete!("=")
s3 = +"hello"
r3 = s3.delete!("l")
p [r1, s1, r2, s2, r3, s3]
`, "[\"ab\", \"ab\", nil, \"abc\", \"heo\", \"heo\"]\n"},
	{"string-setbyte", `
s = +"abc"
r = [s.setbyte(1, 66), s.setbyte(-1, 67), s]
begin
  s.setbyte(3, 68)
rescue IndexError => e
  r << e.class
end
p r
`, "[66, 67, \"aBC\", IndexError]\n"},
	{"interpolated-string-source-encoding", `
ascii = +"abc"
unicode = +"é"
binary = Encoding::BINARY
p [Kernel.__oruby_dstr_enc(ascii, binary).equal?(ascii), ascii.encoding.name]
p [Kernel.__oruby_dstr_enc(unicode, binary).equal?(unicode), unicode.encoding.name]
`, "[true, \"ASCII-8BIT\"]\n[true, \"UTF-8\"]\n"},
	// a block with required parameters only skips its OP_ENTER (vm.go
	// OpBLKCALL): missing, extra and spread arguments, a lambda
	{"block-enter-skip", `
def y0 = yield
def y1 = yield(1)
def y2 = yield(1, 2)
def y3 = yield(1, 2, 3)
def ya = yield([4, 5])
r = []
r << y0 { |a| a }
r << y1 { |a, b| [a, b] }
r << y3 { |a, b| [a, b] }
r << ya { |a, b| [a, b] }
r << ya { |a| a }
r << y2 { |a, b, c, d| [a, b, c, d] }
r << y2 { |a| x = 7; [a, x] }
r << y1 { |a| t = defined?(t); [a, t] }
3.times { |i| r << y2 { |a, b| z ||= i; [a + b, z] } }
l = ->(a) { a }
r << (y2(&l) rescue $!.class)
r << y1(&l)
p r
`, `[nil, [1, nil], [1, 2], [4, 5], [4, 5], [1, 2, nil, nil], [1, 7], [1, "local-variable"], [3, 0], [3, 1], [3, 2], ArgumentError, 1]
`},
	// SENDB to a cached bytecode method continues in the loop (vm.go):
	// block, &proc, &:sym, a non-Proc block operand, private and singleton
	{"sendb-inline", `
class C
  def m(a) = yield(a) + 1
  def n(&b) = b
  private def pv = yield
  def call_pv = pv { :private_ok }
end
c = C.new
r = []
3.times { |i| r << c.m(i) { |x| x * 10 } }
r << (c.m(1) rescue $!.class)
blk = proc { |x| x - 1 }
r << c.m(5, &blk)
r << c.m(5, &:succ)
r << c.n { 1 }.call
r << c.call_pv
r << (c.pv { 1 } rescue $!.class)
o = Object.new
def o.m(a) = yield(a) * 2
[c, o, c].each { |x| r << x.m(2) { |v| v } }
p r
`, "[1, 11, 21, LocalJumpError, 5, 7, 1, :private_ok, NoMethodError, 3, 4, 3]\n"},
	// literal keywords to a method with required and named keyword
	// parameters take invokeIrepKw
	{"keyword-invoker", `
class K
  def kw(a:, b: 2) = [a, b]
  def kw2(x, y, a:, b: 2) = [x, y, a, b]
  def kwonly(a: 1) = a
end
k = K.new
r = []
3.times { |i| r << k.kw(a: i) }
r << k.kw(b: 5, a: 4)
r << (k.kw(b: 1) rescue $!.message)
r << (k.kw(a: 1, c: 2) rescue $!.message)
r << k.kw2(1, 2, a: 3)
r << k.kwonly(a: 9)
h = {a: 7}
r << k.kw(**h)
r << h
def k.kw(a:, b: 0) = a * 100 + b
r << k.kw(a: 1, b: 1)
p r
`, `[[0, 2], [1, 2], [2, 2], [4, 5], "missing keyword: :a", "unknown keyword: :c", [1, 2, 3, 2], 9, [7, 2], {a: 7}, 101]
`},
	// recv.m(*ary) sends the elements without an Array (opSplatSend):
	// lengths changing at one site, conversions, method_missing, no aliasing
	{"splat-send", `
class S
  def m1(a) = a
  def m2(a, b = 2) = [a, b]
  def mr(*a) = a
  def mk(a, k: 0) = [a, k]
  def method_missing(n, *a) = [n, a]
  def respond_to_missing?(*) = true
  def self_call(x) = m2(*x)
end
s = S.new
r = []
[[1], [3, 4], [5]].each { |a| r << s.m2(*a) }
[[1], [], [1, 2, 3]].each { |a| r << s.mr(*a) }
r << (s.m1(*[1, 2]) rescue $!.message)
r << (s.m1(*[]) rescue $!.message)
o = Object.new
def o.to_a = [:x]
r << s.mr(*o)
r << s.mr(*nil)
r << s.mr(*1..3)
big = (1..20).to_a
r << s.mr(*big).size
r << s.zz(*[1, 2])
r << s.self_call([8, 9])
a = [1]
m = s.mr(*a)
m << 2
r << a
r << [1, 2, 3].push(*a)
r << a.equal?(s.mr(*a))
def s.mr(*a) = :redefined
r << s.mr(*[1])
p r
`, `[[1, 2], [3, 4], [5, 2], [1], [], [1, 2, 3], "wrong number of arguments (given 2, expected 1)", "wrong number of arguments (given 0, expected 1)", [:x], [], [1, 2, 3], 20, [:zz, [1, 2]], [8, 9], [1], [1, 2, 3, 1], false, :redefined]
`},
	// a frame revisits one block literal after the callee kept the block
	// it was given (&b, a proc or lambda that yields, Hash.new(&b)): the
	// kept block is not the one the next visit reuses (makeProc's lazyP)
	{"lazy-block-reuse-after-retain", `
$kept = []
def keep_amp(&b) = $kept << b
def keep_proc = $kept << proc { |v| yield(v) }
def keep_yielder = $kept << lambda { |v| yield(v) }
def keep_hash(&b) = $kept << Hash.new(&b)
def keep_some(i, &b) = (i.odd? ? $kept << b : b.call(i))
def run(tag)
  i = 0
  while i < 3
    case tag
    when :amp then keep_amp { |v| [tag, i, v] }
    when :proc then keep_proc { |v| [tag, i, v] }
    when :yielder then keep_yielder { |v| [tag, i, v] }
    when :hash then keep_hash { |h, k| [tag, i, k] }
    when :some then keep_some(i) { |v| [tag, i, v] }
    end
    i += 1
  end
end
r = []
%i[amp proc yielder some].each do |tag|
  $kept = []
  run(tag)
  r << [tag, $kept.size, $kept.map(&:object_id).uniq.size, $kept.map { |b| b.call(:x) }]
end
$kept = []
run(:hash)
r << [:hash, $kept.size, $kept.map { |h| h[:k] }, $kept.map { |h| h.default_proc.object_id }.uniq.size]
$kept = []
run(:amp)
$kept[0].instance_variable_set(:@tag, 1)
run(:amp)
r << $kept.map { |b| b.instance_variable_get(:@tag) }
p r
`, `[[:amp, 3, 3, [[:amp, 3, :x], [:amp, 3, :x], [:amp, 3, :x]]], [:proc, 3, 3, [[:proc, 3, :x], [:proc, 3, :x], [:proc, 3, :x]]], [:yielder, 3, 3, [[:yielder, 3, :x], [:yielder, 3, :x], [:yielder, 3, :x]]], [:some, 1, 1, [[:some, 3, :x]]], [:hash, 3, [[:hash, 3, :k], [:hash, 3, :k], [:hash, 3, :k]], 3], [1, nil, nil, nil, nil, nil]]
`},
	// Array#sort_by is Go (sortByKeys), not mruby-enum-ext's Ruby version,
	// which sorted [key, index] pairs with Array#<=>: Array#<=> runs only to
	// compare keys that are Arrays (3 times here, as in MRI), equal keys keep
	// their order, and a redefined Integer#<=> is still honoured
	{"array-sort-by", `
$calls = 0
class Array
  alias __cmp_orig <=>
  def <=>(o) = ($calls += 1; __cmp_orig(o))
end
r = []
r << %w[bb a cc d ee f].sort_by(&:size)
r << [[1, 9], [2, 3]].sort_by { |a, b| b }
r << [3, 1.5, 2].sort_by { |x| x }
r << [[2, "b"], [1, "z"], [1, "a"]].sort_by { |a| a }
r << (begin; [1, "a"].sort_by { |x| x }; rescue ArgumentError; :arg; end)
a = [3, 1, 2]
r << a.sort_by { |x| a << 0 if a.size < 5; x }
class Integer
  alias __o <=>
  def <=>(o) = -__o(o)
end
r << [1, 3, 2].sort_by { |x| x }
class Integer
  alias <=> __o
end
r << $calls
p r
`, `[["a", "d", "f", "bb", "cc", "ee"], [[2, 3], [1, 9]], [1.5, 2, 3], [[1, "a"], [1, "z"], [2, "b"]], :arg, [0, 0, 1, 2, 3], [3, 2, 1], 3]
`},
	// the Go fast paths of Enumerable methods mruby has in Ruby (enum_fast.go):
	// a Hash's pairs for |k, v| and |kv| blocks, an early stop that runs the
	// #each's ensure and stays inside a nested walk, throw and break through
	// them, a redefined Integer#<=>; expected output from MRI
	{"enum-fast-paths", `
$log = []
class Bag; include Enumerable; def initialize(*a) = @a = a; def each(&b) = (@a.each(&b); self); end
class EnsureEach; include Enumerable; def each; yield 1; yield 2; yield 3; ensure; $log << :ensured; end; end
h = {a: 1, b: 2, c: 3}
r = []
r << h.map { |k, v| [k, v] } << h.map { |kv| kv } << h.select { |k, v| v > 1 } << h.reject { |k, v| v > 1 }
r << (1..6).select(&:even?) << (1..4).map { |x| x * x } << Bag.new(3, 1, 2).sort_by { |x| x }
r << [3, 1, 2].minmax << [3, 1, 2].min << %w[b a c].max << h.min_by { |k, v| -v } << (1..9).max_by { |x| x % 4 }
r << (1..100).sum << (1...1).sum << (1..10).sum(0.5) << [1, 2.5].sum << (1..4).inject(:*) << h.sum { |k, v| v }
r << [1, 1, 2].tally << Bag.new(1, 2, 3, 4, 5).each_slice(2).to_a
x = []; (1..4).each_cons(2) { |c| x << c }; r << x
r << [nil, false].any? << [1, nil].all? << h.none? { |k, v| v > 3 } << (1..).find { |i| i * i > 50 }
r << Bag.new(1, 2).include?(2.0) << h.include?(:a) << h.each_with_index.to_a.size
$log = []; r << EnsureEach.new.find { |i| i == 2 } << $log
r << Bag.new(1, 2, 3).find { |i| Bag.new(4, 5).any? { |j| j == 5 } && i == 2 }
r << catch(:t) { Bag.new(1, 2).map { |i| throw :t, i * 7 } }
r << h.map { |k, v| break k }
r << (begin; [1, "a"].max; rescue ArgumentError => e; e.class; end)
class Integer; alias __o <=>; def <=>(o) = -__o(o); end
r << [3, 1, 2].min << [3, 1, 2].minmax
class Integer; alias <=> __o; end
p r
`, `[[[:a, 1], [:b, 2], [:c, 3]], [[:a, 1], [:b, 2], [:c, 3]], {b: 2, c: 3}, {a: 1}, [2, 4, 6], [1, 4, 9, 16], [1, 2, 3], [1, 3], 1, "c", [:c, 3], 3, 5050, 0, 55.5, 3.5, 24, 6, {1 => 2, 2 => 1}, [[1, 2], [3, 4], [5]], [[1, 2], [2, 3], [3, 4]], false, false, true, 8, true, true, 3, 2, [:ensured], 2, 7, :a, ArgumentError, 3, [3, 1]]
`},
	// String#swapcase (string_swapcase.go): Unicode letters, :ascii, a binary
	// String's ASCII letters only, "ß", swapcase! on an unchanged or frozen
	// String, and Symbol#swapcase through it; expected output from MRI
	{"string-swapcase", `
r = []
r << "Hello World 123".swapcase << "ÀéÎõ".swapcase << "".swapcase << "abc".swapcase(:ascii) << "Àé".swapcase(:ascii)
s = +"aBc"; r << s.swapcase! << s << (+"123").swapcase!
r << (begin; "aB".freeze.swapcase!; rescue => e; e.class; end)
r << :aBc.swapcase << :Hello.swapcase << "x\xFFY".b.swapcase << "ß".swapcase
r << (begin; "a".swapcase(:bogus); rescue => e; e.class; end)
p r
`, `["hELLO wORLD 123", "àÉîÕ", "", "ABC", "Àé", "AbC", "AbC", nil, FrozenError, :AbC, :hELLO, "X\xFFy", "SS", ArgumentError]
`},
	// a call site warmed before `using` takes the refinement after it,
	// whatever fast path it cached (inline Go, inline bytecode, block send);
	// defined?(@x) is not a call, so refining the helper changes nothing
	{"refinement-after-warm-site", `
class RW
  def go = :base
  def blk = yield
end
class Object
  def nap = :base
end
module RWRef
  refine Kernel do
    def __defined_ivar?(_) = :refined
  end
  refine RW do
    def go = :refined
    def blk = [:refined, yield]
  end
  refine Object do
    def nap = :refined
  end
end
o = RW.new
r = []
i = 0
while i < 4
  using RWRef if i == 2
  r << [defined?(@x), o.go, o.blk { 1 }, nil.nap]
  i += 1
end
p r
`, `[[nil, :base, 1, :base], [nil, :base, 1, :base], [nil, :refined, [:refined, 1], :refined], [nil, :refined, [:refined, 1], :refined]]
`},
	// defined?(@x) answers in place (opDefinedIvar), one frozen String
	{"defined-ivar-inline", `
class D
  def initialize; @x = nil; end
  def x? = defined?(@x)
  def y? = defined?(@y)
  def set_y = @y = 1
end
d = D.new
r = []
3.times { r << d.x? << d.y? }
d.set_y
r << d.y?
r << d.x?.frozen?
r << d.x?.equal?(d.x?)
r << defined?(@top)
@top = 1
r << defined?(@top)
class Integer; def iv? = defined?(@a); end
r << 5.iv?
p r
`, `["instance-variable", nil, "instance-variable", nil, "instance-variable", nil, "instance-variable", true, true, nil, "instance-variable", nil]
`},
	// blocks called from Go (CallProcKw) skip a simple ENTER
	// (enterSimpleBlock): spread, missing and extra arguments, lambdas
	{"go-called-block-enter", `
r = []
[[1, 2], [3, 4]].each { |a, b| r << [a, b] }
[[1, 2]].each { |a| r << a }
[5, 6].each_with_index { |a| r << a }
[5, 6].each_with_index { |a, i, z| r << [a, i, z] }
{k: 1}.each { |k| r << k }
{k: 1}.each { |k, v| r << [k, v] }
2.times { |a, b| r << [a, b] }
r << [1].map { |x| y = x * 2; [x, y] }
r << ([1].each(&->(a, b) {}) rescue $!.class)
r << [7].map(&->(a) { a + 1 })
r << [[8, 9]].map(&->(a) { a })
r << [1, 2].inject { |s, x| s + x }
r << [3, 4].each_slice(1).map { |a,| a }
p r
`, `[[1, 2], [3, 4], [1, 2], 5, 6, [5, 0, nil], [6, 1, nil], [:k, 1], [:k, 1], [0, nil], [1, nil], [[1, 2]], ArgumentError, [8], [[8, 9]], 3, [3, 4]]
`},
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

// TestRubyConstants: RUBY_ constants as standalone oruby's (mruby.go):
// oruby's values (not MRI's), frozen, the same objects as Ruby::X.
func TestRubyConstants(t *testing.T) {
	got, err := run(t, `p [RUBY_DESCRIPTION.start_with?("oruby 0.1.0 (4.1.0) ["), RUBY_ENGINE, RUBY_ENGINE_VERSION, RUBY_VERSION, RUBY_PATCHLEVEL, RUBY_RELEASE_DATE, RUBY_REVISION]
p [RUBY_DESCRIPTION.frozen?, RUBY_VERSION.equal?(Ruby::VERSION), Ruby::ENGINE, RUBY_COPYRIGHT.start_with?("oruby - Copyright")]`)
	want := "[true, \"oruby\", \"0.1.0\", \"4.1.0\", 0, \"2026-11-01\", \"oruby\"]\n[true, true, \"oruby\", true]\n"
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

// TestConstSourceLocation: where constants were set from Ruby code (class,
// module, assignment, const_set, a pending autoload), [] for core ones,
// nil for missing ones, as MRI 4.1. Interpreted only: compiled code has no
// Ruby frames to take a location from.
func TestConstSourceLocation(t *testing.T) {
	got, err := run(t, `module Outer
  X = 1
  class Inner
  end
  module Mixin
    Y = 2
  end
end
class Kid
  include Outer::Mixin
end
Outer.const_set(:Z, 3)
autoload :Lazy, "nope/lazy"
r = []
r << Outer.const_source_location(:X) << Object.const_source_location("Outer::Inner") << Object.const_source_location(:Outer)
r << Kid.const_source_location(:Y) << Kid.const_source_location(:Y, false) << Outer.const_source_location(:Z)
r << Object.const_source_location(:String) << Object.const_source_location(:Nope) << Object.const_source_location("Outer::Nope")
r << Object.const_source_location(:Lazy) << Outer::Inner.const_source_location(:String)
puts r.map { |l| l && !l.empty? ? [l[0] == __FILE__, l[1]] : l }.inspect`)
	want := "[[true, 2], [true, 3], [true, 1], [true, 6], nil, [true, 12], [], nil, nil, [true, 13], []]\n"
	if err != nil || got != want {
		t.Fatalf("got %q, %v\nwant %q", got, err, want)
	}
}

// TestProgramExit: how a program ends, as MRI 4.1: an uncaught error is
// reported, then the at_exit handlers run, the last registered first;
// exit gives its status quietly; an exit in a handler sets the status.
func TestProgramExit(t *testing.T) {
	for _, tc := range []struct {
		src, out, errHas string
		code             int
	}{
		{`at_exit { puts "ae1" }; at_exit { puts "ae2" }; raise "boom"`, "ae2\nae1\n", "boom (RuntimeError)", 1},
		{`at_exit { puts "ae" }; exit 4`, "ae\n", "", 4},
		{`at_exit { exit 7 }; puts "main"`, "main\n", "", 7},
	} {
		bin := compile(t, tc.src, true)
		mrb := Open()
		var out, errOut bytes.Buffer
		mrb.Stdout, mrb.Stderr = &out, &errOut
		_, err := mrb.LoadIrepBytes(bin)
		code := 0
		if err != nil {
			code, _ = mrb.ReportException("t", err)
		} else {
			code = mrb.FinishProgram("t")
		}
		mrb.Close()
		if out.String() != tc.out || code != tc.code || !strings.Contains(errOut.String(), tc.errHas) || tc.errHas == "" && errOut.Len() > 0 {
			t.Errorf("%s: out %q stderr %q code %d; want out %q, stderr with %q, code %d", tc.src, out.String(), errOut.String(), code, tc.out, tc.errHas, tc.code)
		}
	}
}

// TestConstAddedLargeFrame: a const_added hook that runs Ruby while a class
// body with a large frame (a big literal) sets a constant: the VM reloads its
// registers after SETCONST (the hook can move the stack). Without that the
// class body's self read as the Hash (i18n's transliterator). MRI 4.1:
// [true, true, 120].
func TestConstAddedLargeFrame(t *testing.T) {
	var pairs []string
	for i := 0; i < 120; i++ {
		pairs = append(pairs, fmt.Sprintf("%q => %d", fmt.Sprintf("k%d", i), i))
	}
	got, err := run(t, `
def deep(n) = n == 0 ? 0 : deep(n - 1) + 1
module Hook
  def const_added(n)
    deep(50)
    super
  end
end
Module.prepend(Hook)
class Foo
  BIG = {`+strings.Join(pairs, ", ")+`}.freeze
  def a = 1
  private
  def x = 1
end
p [Foo.private_method_defined?(:x), Foo.public_method_defined?(:a), Foo::BIG.size]`)
	if err != nil || got != "[true, true, 120]\n" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestUncaughtException(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	_, err := mrb.LoadIrepBytes(compile(t, "def f = raise(ArgumentError, 'bad')\nf", true))
	if err == nil || err.Error() != "bad (ArgumentError)" {
		t.Fatalf("err = %v", err)
	}
	re := err.(*RubyError)
	bt := mrb.ExcBacktrace(re.Exception())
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

func TestMovePairPreservesOrderAndBranchEntry(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	for _, test := range []struct {
		name string
		cond Opcode
		want int64
	}{
		{"fallthrough", OpLOADFALSE, 1},
		{"jump-to-second-move", OpLOADTRUE, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			ir := &Irep{Nlocals: 1, Nregs: 5, Iseq: []byte{
				byte(OpLOADI_1), 1,
				byte(OpLOADI_2), 2,
				byte(test.cond), 3,
				byte(OpJMPIF), 3, 0, 3,
				byte(OpMOVE), 2, 1,
				byte(OpMOVE), 4, 2,
				byte(OpRETURN), 4,
			}}
			if got := ir.decoded(mrb).insns[4].op; got != opMovePair {
				t.Fatalf("first MOVE decoded as %v, want opMovePair", got)
			}
			v, err := mrb.RunIrep(ir)
			if err != nil || v.Int() != test.want {
				t.Fatalf("RunIrep = %v, %v, want %d", v, err, test.want)
			}
		})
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

func TestCoalesceReturns(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	// MOVE R[2], R[1]; RETURN R[2] (R[2] >= Nlocals=2) -> RETURN R[1]
	irMove := &Irep{Nlocals: 2, Nregs: 3, Iseq: []byte{
		byte(OpLOADI8), 1, 77,
		byte(OpMOVE), 2, 1,
		byte(OpRETURN), 2,
	}}
	if op := irMove.decoded(mrb).insns[1].op; op != OpRETURN {
		t.Fatalf("decoded op = %v, want OpRETURN", op)
	}
	v, err := mrb.RunIrep(irMove)
	if err != nil || v.Int() != 77 {
		t.Fatalf("irMove = (%v, %v), want 77", v, err)
	}

	// LOADTRUE R[1]; RETURN R[1] -> RETTRUE
	irTrue := &Irep{Nlocals: 1, Nregs: 2, Iseq: []byte{
		byte(OpLOADTRUE), 1,
		byte(OpRETURN), 1,
	}}
	if op := irTrue.decoded(mrb).insns[0].op; op != OpRETTRUE {
		t.Fatalf("decoded op = %v, want OpRETTRUE", op)
	}
	v, err = mrb.RunIrep(irTrue)
	if err != nil || !v.IsTrue() {
		t.Fatalf("irTrue = (%v, %v), want true", v, err)
	}

	// Jump into the second instruction (RETURN) must NOT coalesce the first.
	irJump := &Irep{Nlocals: 1, Nregs: 3, Iseq: []byte{
		byte(OpLOADTRUE), 2,
		byte(OpJMPIF), 2, 0, 2, // jumps to RETURN 1 (insn 3)
		byte(OpLOADFALSE), 1,
		byte(OpRETURN), 1,
	}}
	if op := irJump.decoded(mrb).insns[2].op; op != OpLOADFALSE {
		t.Fatalf("jumped target coalesced unexpectedly: %v", op)
	}
	v, err = mrb.RunIrep(irJump)
	if err != nil || !v.IsNil() {
		t.Fatalf("irJump = (%v, %v), want nil", v, err)
	}
}
