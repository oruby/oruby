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
	if bt.tt != MrbTTArray || len(bt.ary().a) < 2 || !strings.Contains(bt.ary().a[0].String(), "t.rb:1") {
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
