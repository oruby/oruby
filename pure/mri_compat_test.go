package pure

import "testing"

// TestMRICompat runs Ruby programs whose expected output was recorded with
// MRI 4.1 (ruby 4.1.0-preview1).
func TestMRICompat(t *testing.T) {
	cases := []struct{ name, why, src, want string }{
		{"aset_modcmp_tryconvert", "Array#[]= forms, Module comparison, String/Array/Hash.try_convert",
			`def t(label)
  r = begin; yield; rescue => e; "#{e.class}: #{e.message}"; end
  $out << "#{label} => #{r.inspect}"
end
$out = []
t("idx") { a = [1,2,3]; a[1] = 9; a }
t("idx-neg") { a = [1,2,3]; a[-1] = 9; a }
t("idx-pad") { a = [1]; a[3] = 9; a }
t("idx-small") { a = [1,2]; a[-3] = 9; a }
t("sl") { a = [1,2,3,4]; a[1,2] = [8,9,10]; a }
t("sl-scalar") { a = [1,2,3]; a[0,2] = 7; a }
t("sl-ins") { a = [1,2,3]; a[1,0] = [5,6]; a }
t("sl-pad") { a = [1]; a[3,1] = [5]; a }
t("sl-neg") { a = [1,2,3]; a[-2,5] = :x; a }
t("sl-neglen") { a = [1,2,3]; a[0,-1] = 1; a }
t("sl-small") { a = [1,2,3]; a[-4,1] = 1; a }
t("rng") { a = [1,2,3,4,5]; a[1..2] = [:a]; a }
t("rng-ex") { a = [1,2,3,4,5]; a[1...-1] = []; a }
t("rng-endless") { a = [1,2,3]; a[1..] = [9]; a }
t("rng-beginless") { a = [1,2,3]; a[..0] = [9,8]; a }
t("rng-out") { a = [1,2,3]; a[-5..-1] = 1; a }
t("rng-past") { a = [1,2]; a[4..5] = [7]; a }
t("rng-rev") { a = [1,2,3,4]; a[3..1] = [:z]; a }
t("self") { a = [1,2]; a[0,1] = a; a }
t("toary") { o = Object.new; def o.to_ary; [4,5]; end; a = [1,2,3]; a[0,1] = o; a }
t("float") { a = [1,2,3]; a[1.7] = :f; a }
t("ret") { a = [1,2,3]; (a[0,2] = [9]) }
t("argc") { [].send(:[]=, 1) }
t("frozen") { [1].freeze[0] = 2 }
t("mod<") { [Integer < Numeric, Numeric < Integer, Integer < String, Integer < Integer, Comparable > Integer, Integer >= Integer, Integer > Numeric, (Integer <=> Numeric), (Numeric <=> Integer), (Integer <=> String), (Integer <=> 3)] }
t("mod<err") { Integer < 3 }
t("tryc") { o = Object.new; def o.to_str; "s"; end; [String.try_convert("x"), String.try_convert(1), String.try_convert(o), Array.try_convert([1]), Array.try_convert(1), Hash.try_convert({a: 1})] }
t("tryc-err") { o = Object.new; def o.to_str; 1; end; String.try_convert(o) }
$out.each { |l| puts l }
`,
			`idx => [1, 9, 3]
idx-neg => [1, 2, 9]
idx-pad => [1, nil, nil, 9]
idx-small => "IndexError: index -3 too small for array; minimum: -2"
sl => [1, 8, 9, 10, 4]
sl-scalar => [7, 3]
sl-ins => [1, 5, 6, 2, 3]
sl-pad => [1, nil, nil, 5]
sl-neg => [1, :x]
sl-neglen => "IndexError: negative length (-1)"
sl-small => "IndexError: index -4 too small for array; minimum: -3"
rng => [1, :a, 4, 5]
rng-ex => [1, 5]
rng-endless => [1, 9]
rng-beginless => [9, 8, 2, 3]
rng-out => "RangeError: -5..-1 out of range"
rng-past => [1, 2, nil, nil, 7]
rng-rev => [1, 2, 3, :z, 4]
self => [1, 2, 2]
toary => [4, 5, 2, 3]
float => [1, :f, 3]
ret => [9]
argc => "ArgumentError: wrong number of arguments (given 1, expected 2..3)"
frozen => "FrozenError: can't modify frozen Array: [1]"
mod< => [true, false, nil, false, true, true, false, -1, 1, nil, nil]
mod<err => "TypeError: compared with non class/module"
tryc => ["x", nil, "s", [1], nil, {a: 1}]
tryc-err => "TypeError: can't convert Object into String (Object#to_str gives Integer)"
`},
		{"method_added", "method_added and singleton_method_added: def, define_method, attr_*, alias, a raising hook",
			`$seen = []
module CM
  def method_added(m)
    super(m)
    $seen << [name, :added, m, public_method_defined?(m)]
  end
end
class A
  extend CM
  def x; end
  private def y; end
  define_method(:z) { }
  attr_accessor :w
  alias_method :x2, :x
  alias x3 x
end
class B < A
  def b; end
end
class S
  def self.singleton_method_added(m)
    $seen << [:S, :sadded, m]
  end
  def self.k; end
  class << self
    def k2; end
  end
end
o = Object.new
def o.singleton_method_added(m); $seen << [:obj, m]; end
def o.q; end
class R
  def self.method_added(m)
    raise "no #{m}" if m == :bad
  end
  def good; end
end
r = begin; class R; def bad; end; end; rescue => e; e.message; end
$seen << [:raised, r, R.method_defined?(:bad)]
p Module.private_instance_methods.include?(:method_added), BasicObject.private_instance_methods.include?(:singleton_method_added)
$seen.each { |s| p s }
`,
			`true
true
["A", :added, :x, true]
["A", :added, :y, true]
["A", :added, :z, true]
["A", :added, :w, true]
["A", :added, :w=, true]
["A", :added, :x2, true]
["A", :added, :x3, true]
["B", :added, :b, true]
[:S, :sadded, :singleton_method_added]
[:S, :sadded, :k]
[:S, :sadded, :k2]
[:obj, :singleton_method_added]
[:obj, :q]
[:raised, "no bad", true]
`},
		{"enum_gc_roots", "Enumerable over a Ruby #each with GC.start inside the walk: what a fast path keeps stays alive",
			`class Gen
  include Enumerable
  def each; 300.times { |i| yield({"k" => (i.to_s * 3)}) ; x = "garbage" * 50; [x, x]; }; end
end
def chk(name, v) = p([name, v])
r = Gen.new.reject { |h| GC.start if h["k"] == "150150150"; false }
chk :reject, r.map { |h| h["k"] }.uniq.size
r = Gen.new.select { |h| GC.start if h["k"] == "150150150"; true }
chk :select, r.map { |h| h["k"] }.uniq.size
r = Gen.new.map { |h| GC.start if h["k"] == "150150150"; h["k"] + "!" }
chk :map, r.uniq.size
r = Gen.new.to_a.tap { GC.start }
chk :to_a, r.map { |h| h["k"] }.uniq.size
r = Gen.new.inject([]) { |a, h| GC.start if h["k"] == "150150150"; a + [h] }
chk :inject, r.map { |h| h["k"] }.uniq.size
r = Gen.new.partition { |h| GC.start if h["k"] == "150150150"; h["k"].size > 5 }
chk :partition, r.map { |x| x.map { |h| h["k"] }.size }
r = Gen.new.max_by { |h| GC.start if h["k"] == "150150150"; h["k"].to_i }
chk :max_by, r["k"]
r = Gen.new.min { |a, b| a["k"].size <=> b["k"].size } rescue chk(:min, $!)
r = Gen.new.each_slice(7).map { |s| GC.start; s.map { |h| h["k"] }.size }.sum
chk :each_slice, r
r = Gen.new.sort_by { |h| GC.start if h["k"] == "150150150"; -h["k"].to_i }
chk :sort_by, r.map { |h| h["k"] }.uniq.size
r = Gen.new.group_by { |h| GC.start if h["k"] == "150150150"; h["k"].size }
chk :group_by, r.transform_values(&:size)
r = Gen.new.each_with_object([]) { |h, a| GC.start if h["k"] == "150150150"; a << h }
chk :ewo, r.map { |h| h["k"] }.uniq.size
r = Gen.new.find { |h| h["k"] == "299299299" }
chk :find, r["k"]
r = Gen.new.minmax_by { |h| GC.start if h["k"] == "150150150"; h["k"].to_i }
chk :minmax_by, r.map { |h| h["k"] }
r = Gen.new.zip(Gen.new.to_a).tap { GC.start }
chk :zip, r.map { |a, b| a["k"] + b["k"] }.uniq.size
r = Gen.new.entries.tap { GC.start }
chk :entries, r.size
r = Gen.new.filter_map { |h| GC.start if h["k"] == "150150150"; h["k"] + "?" }
chk :filter_map, r.uniq.size
r = Gen.new.flat_map { |h| GC.start if h["k"] == "150150150"; [h["k"] + "a", h["k"] + "b"] }
chk :flat_map, r.uniq.size
r = Gen.new.inject { |a, h| GC.start if h["k"] == "150150150"; a["k"].size >= h["k"].size ? a : h }
chk :inject1, r["k"]
r = Gen.new.min_by { |h| GC.start if h["k"] == "150150150"; [-h["k"].size, h["k"]] }
chk :min_by, r["k"]
`,
			`[:reject, 300]
[:select, 300]
[:map, 300]
[:to_a, 300]
[:inject, 300]
[:partition, [290, 10]]
[:max_by, "299299299"]
[:each_slice, 300]
[:sort_by, 300]
[:group_by, {3 => 10, 6 => 90, 9 => 200}]
[:ewo, 300]
[:find, "299299299"]
[:minmax_by, ["000", "299299299"]]
[:zip, 300]
[:entries, 300]
[:filter_map, 300]
[:flat_map, 600]
[:inject1, "100100100"]
[:min_by, "100100100"]
`},
		{"format", "format/String#%: %s of numbers and objects, integer and float conversions, errors",
			`p "%-6s|%s" % ["a", 123], format("%s", 20261120120000), format("%-6s|", 7), format("%5s|", 1.5), format("%s %s", nil, :sym)
p format("%d %05d %x %o %b %+d", 42, -42, 255, 8, 5, 3), format("%d|%d", 1.9, -1.9), format("%d", "0x1f"), format("%d", 2**70)
p format("%.2f %e %g %f", 3.14159, 12345.678, 0.0001, 2), format("%5.1f|%-8.3f|", 2.25, 1)
p format("%c%c", 65, "hello"), format("%10.3s|", "abcdef"), format("%*d|%-*d|", 5, 1, 4, 2), format("%%|%s", [1, "a"])
p format("%p %s", "x", {a: 1}), format("%i", 7), format("%x", 2**65)
p((format("%d", "abc") rescue [$!.class, $!.message]))
p((format("%f", "x") rescue [$!.class, $!.message]))
`,
			`"a     |123"
"20261120120000"
"7     |"
"  1.5|"
" sym"
"42 -0042 ff 10 101 +3"
"1|-1"
"31"
"1180591620717411303424"
"3.14 1.234568e+04 0.0001 2.000000"
"  2.2|1.000   |"
"Ah"
"       abc|"
"    1|2   |"
"%|[1, \"a\"]"
"\"x\" {a: 1}"
"7"
"20000000000000000"
[ArgumentError, "invalid value for Integer(): \"abc\""]
[ArgumentError, "invalid value for Float(): \"x\""]
`},
		{"core_misc", "String#center, Kernel#!~, private initialize & co., NoMethodError#name/args/receiver, Interrupt, fail, TOPLEVEL_BINDING, WeakKeyMap#getkey/clear",
			`p "abc".center(8), "abc".center(8, "12"), "abc".center(2), "äb".center(7, "xy"), "abc".center(9, "-"), "".center(3, "ab")
p "abc".ljust(6, "12"), "abc".rjust(6, "12"), "abc".ljust(5.9)
p(nil !~ "x")
p (begin; "a".center(5, ""); rescue => e; [e.class, e.message]; end)
p (begin; "a".center("5"); rescue => e; [e.class, e.message]; end)
o = Object.new; def o.=~(x) = x == 1
p [o !~ 1, o !~ 2]
p [String, Array, Hash, Object, Exception].map { |c| c.public_instance_methods.select { |m| %i[initialize initialize_copy respond_to_missing?].include?(m) } }
class Foo; def initialize; end; def initialize_copy(o); end; def respond_to_missing?(*) = true; end
p Foo.public_instance_methods(false).sort, Foo.private_instance_methods(false).sort
e = (Object.new.foo(1, :b) rescue $!)
p [e.class, e.name, e.args, e.receiver.class]
p [Interrupt.ancestors.take(3), (fail "f" rescue $!.message), TOPLEVEL_BINDING.class]
m = ObjectSpace::WeakKeyMap.new; k = "key"; m[k] = 1
p [m.getkey(k).equal?(k), m.clear.equal?(m), m.key?(k)]
`,
			`"  abc   "
"12abc121"
"abc"
"xyäbxyx"
"---abc---"
"aab"
"abc121"
"121abc"
"abc  "
true
[ArgumentError, "zero width padding"]
[TypeError, "no implicit conversion of String into Integer"]
[false, true]
[[], [], [], [], []]
[]
[:initialize, :initialize_copy, :respond_to_missing?]
[NoMethodError, :foo, [1, :b], Object]
[[Interrupt, SignalException, Exception], "f", Binding]
[true, true, false]
`},
		{"kernel_lambda", "Kernel#lambda makes a lambda: return, arity (AMS lookup chain)",
			`module LC
  L = lambda do |a, b, c|
    return if a == 1
    "x#{a}"
  end
  D = [L, L].freeze
end
def m; l = lambda { return 1 }; l.call; 2; end
def each_ret; [1, 2].each { |x| l = lambda { |y| return y * 10 }; return l.call(x) }; end
pr = proc { |a, b| [a, b] }
l = lambda { |a, b| [a, b] }
p LC::L.call(1, 2, 3), LC::L.call(2, 2, 3)
p Array[*LC::D].flat_map { |f| f.call(1, 2, 3) }.compact
p m, each_ret
p [pr.lambda?, l.lambda?, lambda(&l).equal?(l), ->{}.lambda?, proc {}.lambda?]
p pr.call(1), pr.call([3, 4])
begin; l.call(1); rescue ArgumentError => e; p e.message; end
x = 0; inc = lambda { x += 1 }; inc.call; inc.(); p x
`,
			`nil
"x2"
[]
2
10
[false, true, true, true, false]
[1, nil]
[3, 4]
"wrong number of arguments (given 1, expected 2)"
2
`},
		{"nil_conversions_protected_methods", "NilClass#to_h & co. (regexp_parser), Object#protected_methods (amazing_print)",
			`p nil.to_h, nil.to_f, nil.to_a, nil.to_i, (nil =~ "x")
p nil.to_r, nil.rationalize, nil.rationalize(0.1)
class Base; class << self; attr_accessor :features; def inherited(s); super; s.features = features.to_h.map { |k, v| [k, v.dup] }.to_h; end; end; end
class Any < Base; end
p Any.features
class Q; protected def prot; end; private def priv; end; public def pub; end; end
p Q.new.protected_methods, Q.new.private_methods.include?(:priv), Q.new.protected_methods(false)
`,
			`{}
0.0
[]
0
nil
(0/1)
(0/1)
(0/1)
{}
[:prot]
true
[:prot]
`},
		{"const_missing", "const_missing hook on every failed constant read (regexp_parser version fallback), NameError name/receiver",
			`module M
  module_function
  def const_missing(n)
    n.to_s.start_with?("V") ? "fallback #{n}" : super
  end
end
p M::V4_1_0, M.const_get(:V9), M.const_get("V1_2")
module M; def self.inner; V7; end; end
p M.inner
begin; M::Nope; rescue NameError => e; p [e.class, e.message, e.name, e.receiver]; end
class Base; def self.const_missing(n) = [:base, n]; end
class Kid < Base; def self.get = Thing; end
p Kid::Foo, Kid.get
begin; Object.const_get(:NoSuchThing); rescue NameError => e; p [e.message, e.name, e.receiver]; end
module Z; end
begin; Z::Y; rescue NameError => e; p [e.message, e.name, e.receiver]; end
module Z; def self.f = Missing; end
begin; Z.f; rescue NameError => e; p [e.message, e.name, e.receiver]; end
begin; UnknownTop; rescue NameError => e; p [e.message, e.name]; end
`,
			`"fallback V4_1_0"
"fallback V9"
"fallback V1_2"
"fallback V7"
[NameError, "uninitialized constant M::Nope", :Nope, M]
[:base, :Foo]
[:base, :Thing]
["uninitialized constant NoSuchThing", :NoSuchThing, Object]
["uninitialized constant Z::Y", :Y, Z]
["uninitialized constant Z::Missing", :Missing, Z]
["uninitialized constant UnknownTop", :UnknownTop]
`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := run(t, c.src)
			if err != nil {
				t.Fatalf("%s: %v\noutput so far:\n%s", c.why, err, got)
			}
			if got != c.want {
				t.Errorf("%s\n got:\n%s\nwant:\n%s", c.why, got, c.want)
			}
		})
	}
}
