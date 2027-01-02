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
	// bare super, which compiled code runs through AotSuperForwarded
	{"super-forwarded", `
class A
  def none = [:none, block_given?]
  def one(a) = [a, block_given?]
  def two(a, b) = [a, b]
  def three(a, b, c) = [a, b, c]
  def opt(a, b = :dflt) = [a, b]
  def rest(*a) = a
  def kw(a, k: 1) = [a, k]
  def blk(a) = yield(a)
  def change(a) = a = [a, :changed]
  def hsh(a, b) = [a, b]
end
class B < A
  def none = super
  def one(a) = super
  def two(a, b)
    a = "new #{a}"
    super
  end
  def three(a, b, c) = super
  def opt(a, b = 5) = super
  def rest(a, b) = super
  def kw(a, k: 2) = super
  def blk(a) = super
  def change(a)
    x = super
    [a, x]
  end
  def hsh(a, b = {}) = super
  def respond_to?(m, priv = false) = super || m == :magic
  def ==(o) = super
  def method_missing(m, *a) = m == :magic ? a : super
  def respond_to_missing?(m, p) = super
  def to_s = super[0, 6]
end
b = B.new
3.times do |i|
  r = [b.none, b.none { }, b.one(1), b.one(2) { }, b.two(1, 2), b.three(1, 2, 3), b.opt(1), b.opt(1, 2),
       b.rest(1, 2), b.kw(1), b.kw(1, k: 3), b.blk(4) { |x| x * 2 }, b.change(1), b.hsh(1), b.hsh(1, { a: 2 })]
  p r if i == 2
end
p b.respond_to?(:magic), b.respond_to?(:nope), b.respond_to?(:one), b == b, b == 1, b.magic(1, 2), b.to_s
begin; b.nope(1); rescue NoMethodError => e; p e.name; end
begin
  Class.new { def lost(a) = super }.new.lost(1)
rescue NoMethodError => e
  p e.name, e.args, e.receiver.class.name, e.message[0, 38]
end
`, `[[:none, false], [:none, true], [1, false], [2, true], ["new 1", 2], [1, 2, 3], [1, 5], [1, 2], [1, 2], [1, 2], [1, 3], 8, [1, [1, :changed]], [1, {}], [1, {a: 2}]]
true
false
true
true
false
[1, 2]
"#<B:0x"
:nope
:lost
[1]
nil
"super: no superclass method 'lost' for"
`},
	// a ruby2_keywords Hash is keywords where *args is written, not elsewhere
	{"ruby2-keywords", `def t(n); r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end; puts "#{n}: #{r}"; end
class R
  ruby2_keywords def last(*a) = a.last
  ruby2_keywords def fwd(*a, &b) = g(*a, &b)
  ruby2_keywords def snd(*a) = send(:g, *a)
  ruby2_keywords def psnd(*a) = public_send(:g, *a)
  ruby2_keywords def one(*a) = g(1, *a)
  ruby2_keywords def yld(*a) = yield(*a)
  ruby2_keywords def cal(*a, &b) = b.call(*a)
  ruby2_keywords def mth(*a) = method(:g).call(*a)
  ruby2_keywords def umt(*a) = R.instance_method(:g).bind_call(self, *a)
  ruby2_keywords def iex(*a, &b) = instance_exec(*a, &b)
  ruby2_keywords def neu(*a) = N.new(*a)
  ruby2_keywords def mm(*a) = zork(*a)
  ruby2_keywords def cur(*a) = L.curry.call(*a)
  ruby2_keywords def twice(*a) = fwd(*a)
  ruby2_keywords def none(*a) = rst(*a)
  ruby2_keywords def pls(*a) = g(a.last)
  ruby2_keywords def pls2(*a) = send(:g, a.last)
  ruby2_keywords def pls3(*a, &b) = b.call(a.last)
  ruby2_keywords def pls4(*a) = yield(a.last)
  ruby2_keywords def pls5(*a) = N.new(a.last)
  ruby2_keywords def pls6(*a) = g(1, a.last)
  ruby2_keywords def pls7(*a) = g(a.last, z: 1)
  ruby2_keywords def pls8(*a) = zork(a.last)
  ruby2_keywords def id(*a) = rst(a.last)[0].equal?(a.last)
  def g(*a, **k) = [a, k]
  def rst(*a) = a
  def method_missing(n, *a, **k) = [n, a, k]
  def respond_to_missing?(*) = true
end
class N; attr_reader :v; def initialize(x = nil, a: 0) = @v = [x, a]; end
class S0; attr_reader :v; def initialize(x = nil, a: 0) = @v = [x, a]; end
class S1 < S0; ruby2_keywords def initialize(*a) = super; end
class S2 < S0; ruby2_keywords def initialize(*a) = super(*a); end
class S3 < S0; ruby2_keywords def initialize(*a) = super(a.last); end
L = ->(*a, **k) { [a, k] }
r = R.new
%i[fwd snd psnd one mth umt mm twice none pls pls2 pls6 pls7 pls8 id].each { |m| t(m) { [r.send(m, a: 2), r.public_send(m, 5, a: 2), r.method(m).call(a: 3)] } }
%i[yld cal iex pls3 pls4].each { |m| t(m) { [r.send(m, a: 2) { |x = 7, a: 0| [x, a] }, r.send(m, 5, a: 2) { |x = 7, a: 0| [x, a] }] } }
%i[neu pls5].each { |m| t(m) { [r.send(m, a: 2).v, r.send(m, 5, a: 2).v] } }
[S1, S2, S3].each { |c| t(c) { [c.new(a: 2).v, c.new(5, a: 2).v] } }
t("flag") { h = r.last(a: 1); [Hash.ruby2_keywords_hash?(h), Hash.ruby2_keywords_hash?(r.none(*[h])[0]), Hash.ruby2_keywords_hash?(r.rst(h)[0]), Hash.ruby2_keywords_hash?(h)] }
t("big") { r.fwd(*(1..20), a: 1) }
`, `fwd: [[[], {a: 2}], [[5], {a: 2}], [[], {a: 3}]]
snd: [[[], {a: 2}], [[5], {a: 2}], [[], {a: 3}]]
psnd: [[[], {a: 2}], [[5], {a: 2}], [[], {a: 3}]]
one: [[[1], {a: 2}], [[1, 5], {a: 2}], [[1], {a: 3}]]
mth: [[[], {a: 2}], [[5], {a: 2}], [[], {a: 3}]]
umt: [[[], {a: 2}], [[5], {a: 2}], [[], {a: 3}]]
mm: [[:zork, [], {a: 2}], [:zork, [5], {a: 2}], [:zork, [], {a: 3}]]
twice: [[[], {a: 2}], [[5], {a: 2}], [[], {a: 3}]]
none: [[{a: 2}], [5, {a: 2}], [{a: 3}]]
pls: [[[{a: 2}], {}], [[{a: 2}], {}], [[{a: 3}], {}]]
pls2: [[[{a: 2}], {}], [[{a: 2}], {}], [[{a: 3}], {}]]
pls6: [[[1, {a: 2}], {}], [[1, {a: 2}], {}], [[1, {a: 3}], {}]]
pls7: [[[{a: 2}], {z: 1}], [[{a: 2}], {z: 1}], [[{a: 3}], {z: 1}]]
pls8: [[:zork, [{a: 2}], {}], [:zork, [{a: 2}], {}], [:zork, [{a: 3}], {}]]
id: [true, true, true]
yld: [[7, 2], [5, 2]]
cal: [[7, 2], [5, 2]]
iex: [[7, 2], [5, 2]]
pls3: [[{a: 2}, 0], [{a: 2}, 0]]
pls4: [[{a: 2}, 0], [{a: 2}, 0]]
neu: [[nil, 2], [5, 2]]
pls5: [[{a: 2}, 0], [{a: 2}, 0]]
S1: [[nil, 2], [5, 2]]
S2: [[nil, 2], [5, 2]]
S3: [[{a: 2}, 0], [{a: 2}, 0]]
flag: [true, false, true, true]
big: [[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20], {a: 1}]
`},
	{"ruby2-keywords-forwarded", `class R
  ruby2_keywords def last(*a) = a.last
  def g(*a, **k) = [a, k]
  def e(*a, **k) = g(*a, **k)
  def f(*a, **k, &b) = g(*a, **k, &b)
  def d(...) = g(...)
  def r(*a) = g(*a)
  def s(*a, &b) = g(*a, &b)
end
r = R.new; h = r.last(a: 2)
p r.e(h), r.f(h), r.d(h), r.r(h), r.s(h), r.e(1, h), r.g(*[1, h], **{}), r.r({a: 2})
`, `[[{a: 2}], {}]
[[{a: 2}], {}]
[[{a: 2}], {}]
[[], {a: 2}]
[[], {a: 2}]
[[1, {a: 2}], {}]
[[1, {a: 2}], {}]
[[{a: 2}], {}]
`},
	// Method#curry, >> and <<, method() through respond_to_missing?, clone(freeze:)
	{"method-objects", `def t; r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end; puts r; end
class G
  def add(a, b = 0, *r, k: 0) = [a, b, r, k]
  def two(a, b) = a * 10 + b
  def three(a, b, c) = [a, b, c]
  def method_missing(n, *a, **k, &b) = n.to_s.start_with?("dyn") ? [n, a, k, b&.call] : super
  def respond_to_missing?(n, all = false) = n == :dyn || all && n == :dyn_private || super
end
g = G.new; m = g.method(:dyn)
t { [m.call(1, k: 2), m.call { 5 }, m.(1), m[2], m === 3] }
t { [m.name, m.arity, m.parameters, m.owner, m.receiver.equal?(g), m.source_location] }
t { [1, 2].map(&m) }
t { m.to_proc.call(1, z: 2) }
t { m.unbind.bind(g).call(9) }
t { g.method(:dyn_private).call }
t { g.public_method(:dyn).call }
t { g.public_method(:dyn_private) rescue $!.is_a?(NameError) }
t { g.method(:nope) rescue [$!.is_a?(NameError), $!.name] }
class H; def respond_to_missing?(*) = raise(RangeError, "x"); end
t { H.new.method(:q) }
t { H.new.method(:to_s).name }
t { c = g.method(:three).curry; [c[1][2][3], c[1, 2][3], c.(1).(2, 3), c.lambda?] }
t { g.method(:add).curry[1] }
t { g.method(:add).curry(3)[1][2][3] }
t { g.method(:three).curry(2) }
t { g.method(:two).curry(2)[1][2] }
t { m.curry(2)[1][2] }
sq = ->(x) { x * x }
t { (g.method(:two) >> sq).call(1, 2) }
t { (g.method(:two) >> g.method(:add)).call(1, 2) }
t { (g.method(:two).unbind.bind(g) << ->(x) { x }).call(1) }
t { (g.method(:add) << sq).call(4) }
t { (g.method(:add) >> sq.method(:class).unbind.bind(sq)).call(1) rescue $!.class }
t { (g.method(:add) >> :first.to_proc).call(7, k: 3) }
t { ((g.method(:add) >> ->((*, k)) { k })).call(7, k: 3) }
t { g.method(:add) >> 3 }
t { g.method(:add) << nil }
t { (g.method(:add) >> sq).lambda? }
t { o = Object.new; def o.call(x) = [:o, x]; [(g.method(:two) >> o).call(1, 2), (g.method(:two) >> o).class] }
class F
  attr_reader :log
  def initialize_clone(o, freeze: :none) = (super(o); @log = freeze)
end
t { f = F.new; [f.clone.log, f.clone(freeze: nil).log, f.clone(freeze: false).log] }
t { f = F.new.clone(freeze: true); [f.log, f.frozen?] }
t { f = F.new.freeze; [f.clone(freeze: false).frozen?, f.clone.frozen?] }
class F2; def initialize_clone(o) = super; end
t { F2.new.clone.class }
t { F2.new.clone(freeze: true) }
class F3; def initialize_clone(o, freeze: nil) = super; attr_accessor :c; def initialize_copy(o) = @c = 1; end
t { [F3.new.clone(freeze: false).c, F3.new.clone(freeze: true).frozen?, F3.new.dup.c] }
t { ["a".clone(freeze: true).frozen?, [1].freeze.clone(freeze: false).frozen?, {a: 1}.clone(freeze: true).frozen?] }
`, `[[:dyn, [1], {k: 2}, nil], [:dyn, [], {}, 5], [:dyn, [1], {}, nil], [:dyn, [2], {}, nil], [:dyn, [3], {}, nil]]
[:dyn, -1, [[:rest]], G, true, nil]
[[:dyn, [1], {}, nil], [:dyn, [2], {}, nil]]
[:dyn, [1], {z: 2}, nil]
[:dyn, [9], {}, nil]
[:dyn_private, [], {}, nil]
[:dyn, [], {}, nil]
true
[true, :nope]
RangeError: x
:to_s
[[1, 2, 3], [1, 2, 3], [1, 2, 3], true]
[1, 0, [], 0]
[1, 2, [3], 0]
ArgumentError: wrong number of arguments (given 2, expected 3)
12
[:dyn, [1, 2], {}, nil]
144
[12, 0, [], 0]
ArgumentError: wrong number of arguments (given 1, expected 2)
[16, 0, [], 0]
ArgumentError
7
3
TypeError: callable object is expected
TypeError: callable object is expected
true
[[:o, 12], Proc]
[:none, :none, false]
[true, true]
[false, true]
F2
ArgumentError: wrong number of arguments (given 2, expected 1)
[1, true, 1]
[true, false, true]
`},
	// argument counts of methods with keywords, **nil, clone(freeze:), frozen singleton classes
	{"counts-arity-frozen", `def t; r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message.split(":0x")[0]}"; end; puts r; end
def req1(a, k: 0) = [a, k]
def rk(a, k:) = [a, k]
def two(a:, b:) = [a, b]
def ob(a, b = 1, *c, k:) = k
def oo(a, b = 1, k:, j: 2) = k
def kr(a, **o) = [a, o]
def nn(a, **nil) = a
def n0(**nil) = 1
def pl(a) = a
t { req1(k: 1) }
t { req1(1, 2, k: 1) }
t { req1(1, 2, 3) }
t { req1 }
t { rk }
t { rk(k: 1) }
t { rk(1, 2, k: 1) }
t { two(1, a: 1, b: 2) }
t { two({a: 1}) }
t { ob }
t { ob(k: 1) }
t { oo(1, 2, 3, k: 1) }
t { oo }
t { kr(z: 1) }
t { kr }
t { nn(a: 1) }
t { nn }
t { nn(1, 2) }
t { n0(1) }
t { pl(k: 1) }
t { pl(1, k: 1) }
t { pl }
t { ->(a, k: 1) { a }.call(k: 2) }
t { ->(a, k:) { a }.call }
t { ->(a, k:) { a }.call(*(1..20), k: 3) }
class Object; define_method(:dm) { |a, k:| a }; end
t { dm }
t { dm(k: 1) }
class C; def initialize(a, k:) = 1; end
t { C.new }
t { method(:nn).call(a: 1) }
t { C.new(k: 1) }
t { C.new(1, 2, k: 1) }
t { send(:rk, k: 1) }
t { method(:rk).call(k: 1) }
t { ruby = ->(a, b = 2, k:, j:) { 1 }; ruby.call(1, 2, 3, k: 1, j: 2) }
t { [method(:nn).arity, method(:n0).arity, ->(**nil) {}.arity, ->(a, **nil) {}.arity, ->(a, b = 1, **nil) {}.arity, proc { |a, **nil| }.arity, method(:nn).unbind.arity] }
t { [method(:rk).arity, method(:kr).arity, method(:req1).arity, method(:oo).arity, ->(a, *b, **nil) {}.arity] }
t { [method(:nn).to_proc.arity, ->(k: 1) {}.arity, ->(k:) {}.arity] }
class M; def nn(a, **nil) = a; end
t { M.instance_method(:nn).arity }
t { "a".clone(freeze: 3) }
t { "a".clone(freeze: "x") }
t { 5.clone(freeze: 1) }
t { Object.new.clone(freeze: []) }
t { Object.new.clone(1) }
t { Object.new.clone(z: 1) }
t { 5.clone(freeze: false) }
t { o = Object.new; def o.s = 1; o.freeze; [o.singleton_class.frozen?, o.clone.singleton_class.frozen?, o.clone(freeze: false).singleton_class.frozen?, o.dup.singleton_class.frozen?] }
t { o = Object.new; def o.s = 1; c = o.clone(freeze: true); [c.singleton_class.frozen?, o.singleton_class.frozen?] }
t { o = Object.new.freeze; [o.singleton_class.frozen?, o.clone.singleton_class.frozen?] }
t { o = Object.new; def o.s = 1; o.freeze; c = o.clone; def c.z = 1 }
t { o = Object.new.freeze; def o.z = 1 }
t { o = Object.new; o.singleton_class; o.freeze; o.singleton_class.frozen? }
t { [method(:nn).to_proc.parameters, method(:rk).to_proc.parameters, method(:rk).to_proc.lambda?] }
t { [->(a = 1, **nil) {}.arity, ->(*a, **nil) {}.arity, ->(a, b = {x: 1}, **nil) { a }.arity, ->(a = 1, **r) {}.arity] }
t { String.singleton_class.frozen? }
`, `ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 2, expected 1)
ArgumentError: wrong number of arguments (given 3, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 2, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 1, expected 0; required keywords: a, b)
ArgumentError: wrong number of arguments (given 1, expected 0; required keywords: a, b)
ArgumentError: wrong number of arguments (given 0, expected 1+; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1+; required keyword: k)
ArgumentError: wrong number of arguments (given 3, expected 1..2; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1..2; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: no keywords accepted
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 2, expected 1)
ArgumentError: wrong number of arguments (given 1, expected 0)
{k: 1}
ArgumentError: wrong number of arguments (given 2, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 20, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: no keywords accepted
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 2, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
ArgumentError: wrong number of arguments (given 3, expected 1..2; required keywords: k, j)
[1, 0, 0, 1, -2, 1, 1]
[2, -2, -2, -3, -2]
[1, -1, 1]
1
ArgumentError: unexpected value for freeze: Integer
ArgumentError: unexpected value for freeze: String
ArgumentError: unexpected value for freeze: Integer
ArgumentError: unexpected value for freeze: Array
ArgumentError: wrong number of arguments (given 1, expected 0)
ArgumentError: unknown keyword: :z
ArgumentError: can't unfreeze Integer
[true, true, false, false]
[true, false]
[true, true]
FrozenError: can't modify frozen Object: #<Object
FrozenError: can't modify frozen Object: #<Object
true
[[[:req, :a], [:nokey]], [[:req, :a], [:keyreq, :k]], true]
[-1, -1, -2, -1]
false
`},
	// send(:define_method), keywords with an Array for a block, the default of **h
	{"define-method-splats", `def t; r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end; puts r; end
class K
  send(:define_method, :a1) { |a| a }
  send(:define_method, :a2) { |a, b| [a, b] }
  __send__(:define_method, :a3) { |a, k:| [a, k] }
  public_send(:define_method, :a4) { |a, b = 2| return [a, b] }
  send("define_method", :a5) { |a, b| [a, b] }
  [:a6, :a7].each { |n| send(:define_method, n) { |a, b| return [n, a, b] } }
end
K.send(:define_method, :b1) { |a, b| [a, b] }
K.send(:define_method, :b2) { |a| return a }
o = K.new
o.send(:define_singleton_method, :s1) { |a, b| return [a, b] }
t { o.a1 }
t { o.a1([1, 2]) }
t { o.a2([1, 2]) }
t { o.a2(1, 2) }
t { o.a3(k: 1) }
t { o.a4([1, 2]) }
t { o.a4 }
t { o.a5([1, 2]) }
t { o.a6([1, 2]) }
t { o.a7(1, 2) }
t { o.b1([1, 2]) }
t { o.b2(4) }
t { o.b2 }
t { o.s1([1]) }
t { o.s1(1, 2) }
t { [o.method(:a1).arity, o.method(:a2).arity, o.method(:a4).arity, o.method(:b1).arity] }
t { o.method(:b1).parameters }
t { [1, 2].send(:each_with_index) { |a, i| } }
t { [[1, 2]].send(:map) { |a, b| b } }
t { proc { |a, b = 5, *c, k: 1| [a, b, c, k] }.call([1, 2, 3], k: 4) }
t { proc { |a, b = 5, *c, k: 1| [a, b, c, k] }.call([1, 2, 3]) }
t { proc { |a, b, k: 1| [a, b, k] }.call([1, 2], k: 3) }
t { proc { |a, k: 1| [a, k] }.call([1, 2], k: 3) }
t { proc { |a, b, **k| [a, b, k] }.call([1, 2], k: 3) }
t { proc { |a, b| [a, b] }.call([1, 2], k: 3) }
t { proc { |a, *b, k: 0| [a, b, k] }.call([1, 2], k: 3) }
t { proc { |a, b, k:| [a, b, k] }.call([1, 2], k: 3) }
def y1 = yield([1, 2], k: 3)
def y2 = yield([1, 2])
t { y1 { |a, b, k: 0| [a, b, k] } }
t { y2 { |a, b, k: 0| [a, b, k] } }
t { y1 { |a, *b, **k| [a, b, k] } }
t { instance_exec([1, 2], k: 3) { |a, b, k: 0| [a, b, k] } }
def rk(**k) = k
def ra(a, *r, j: 0, **k) = k
def rb(k: 1, **o) = o
def fw(**) = rk(**)
def df(h) = [h.default, h.default_proc.nil?, h.compare_by_identity?]
$d = Hash.new(5); $d[:a] = 1
$p = Hash.new { |h, q| 7 }; $p[:a] = 1
$i = {}.compare_by_identity; $i["a"] = 1
t { df(rk(**$d)) }
t { df(rk(**$p)) }
t { df(rk(**$i)) }
t { df(ra(1, **$d)) }
t { df(rb(**$d)) }
t { df(rk(**$d, b: 1)) }
t { df(rk(b: 1, **$d)) }
t { df(rk(**$d, **$i)) }
t { df(fw(**$d)) }
t { df({**$d}) }
t { df({**$i}) }
t { df(rk(a: 1)) }
def sb(**k) = [k, k.size]
t { sb(**$i, "a" => 2, c: 3) }
t { h = {}.compare_by_identity; h["a".dup] = 1; h["a".dup] = 2; [{**h}.size, {**h, b: 1}] }
t { h = {**$i, b: 1}; [h.compare_by_identity?, {**$d, **$i}.compare_by_identity?, {b: 1, **$i}.compare_by_identity?] }
t { h = $d; df(rk(**h)) }
t { h = $d; a = [1]; df(ra(*a, **h)) }
t { h = {a: 1}; k = rk(**h); k[:b] = 1; h }
t { rk(**nil) }
t { o = Object.new; def o.to_hash = {q: 1}; rk(**o) }
t { x, y = {a: 1}, {a: 3, b: 4}; {**x, a: 2, **y} }
t { x = rk(**$d); x[:n] = 1; $d.key?(:n) }
t { $d.freeze; rk(**$d).frozen? }
t { proc { |**k| df(k) }.call(**$d) }
t { df(method(:rk).call(**$d)) }
t { df(send(:rk, **$d)) }
`, `ArgumentError: wrong number of arguments (given 0, expected 1)
[1, 2]
ArgumentError: wrong number of arguments (given 1, expected 2)
[1, 2]
ArgumentError: wrong number of arguments (given 0, expected 1; required keyword: k)
[[1, 2], 2]
ArgumentError: wrong number of arguments (given 0, expected 1..2)
ArgumentError: wrong number of arguments (given 1, expected 2)
ArgumentError: wrong number of arguments (given 1, expected 2)
[:a7, 1, 2]
ArgumentError: wrong number of arguments (given 1, expected 2)
4
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 1, expected 2)
[1, 2]
[1, 2, -2, 2]
[[:req, :a], [:req, :b]]
[1, 2]
[2]
[[1, 2, 3], 5, [], 4]
[1, 2, [3], 1]
[[1, 2], nil, 3]
[[1, 2], 3]
[[1, 2], nil, {k: 3}]
[[1, 2], {k: 3}]
[[1, 2], [], 3]
[[1, 2], nil, 3]
[[1, 2], nil, 3]
[1, 2, 0]
[[1, 2], [], {k: 3}]
[[1, 2], nil, 3]
[5, true, false]
[nil, false, false]
[nil, true, true]
[5, true, false]
[5, true, false]
[nil, true, false]
[nil, true, false]
[nil, true, false]
[5, true, false]
[nil, true, false]
[nil, true, false]
[nil, true, false]
[{"a" => 2, c: 3}, 2]
[1, {"a" => 2, b: 1}]
[false, false, false]
[5, true, false]
[5, true, false]
{a: 1}
{}
{q: 1}
{a: 3, b: 4}
false
false
[5, true, false]
[5, true, false]
[5, true, false]
`},
	// keyword errors, counts and entry as CRuby has them (its output)
	{"keyword-errors", `def t; r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end; puts r; end
def two(a:, b:) = [a, b]
def mix(a, b:, c: 1, d:, **r) = [a, b, c, d, r]
def nokw(a) = a
def nokw0 = :ok
def nn(a, **nil) = a
def opt(a, k: 0) = [a, k]
def ob(a, b = 1, *c, k:) = k
t { two(a: 1, b: 2, x: 1, y: 2) }
t { two(**{a: 1, b: 2, x: 1, "y" => 2}) }
t { two(b: 1) }
t { two }
t { two(x: 1) }
t { two(**{b: 2, x: 1}) }
t { mix(1) }
t { mix(1, d: 2) }
t { mix(1, **{b: 2}) }
t { two({a: 1}) }
t { two(1, a: 1, b: 2) }
t { ob }
t { ob(1) }
t { nokw(**{}) }
t { nokw(1, **{}) }
t { nokw0(**{}) }
t { h = {}; [nokw0(**h), nokw(1, **h) ] }
t { nn(a: 2) }
t { nn(1, a: 2) }
t { nn(1, **{}) }
t { opt(k: 1) }
t { [method(:two).arity, method(:mix).arity, method(:nokw).arity, method(:nn).arity, method(:opt).arity, method(:ob).arity] }
t { [method(:nn).parameters, ->(**nil) {}.parameters, ->(**nil) {}.arity, method(:mix).parameters] }
t { ->(a:, b:) { a }.call(c: 1) }
t { ->(a: 1) { a }.call(c: 1, d: 2) }
t { proc { |a, k: 1| [a, k] }.call(**{}) }
D = Data.define(:x, :y, :w)
t { D.new(x: 1) }
t { D.new(x: 1, z: 2, q: 3) }
t { D.new(x: 1, y: 2, w: 3, z: 4, q: 5) }
t { Enumerator.new { |y| y.yield(1, a: 2) }.each { |x, a: 0| break [x, a] } }
t { Enumerator.new { |y| y.yield(1, a: 2); y.yield(a: 3); y << 4; y.yield }.to_a }
t { Enumerator.new { |y| y.yield(1, a: 2) }.next }
t { Enumerator.new { |y| y.yield(1, a: 2) }.each_with_index.to_a }
t { Enumerator.new { |y| [5, 6].each(&y) }.to_a }
t { Enumerator.new { |y| y.to_proc.call(1, a: 2) }.each { |x, a: 0| break [x, a] } }
t { Enumerator.new { |y| y.yield({a: 2}) }.each { |x = 7, a: 0| break [x, a] } }
t { b = proc { |x = 7, a: 0| [x, a] }; [b.call({a: 2}), [{a: 2}].map(&b), b.call(a: 2), {a: 2}.then(&b)] }
t { Enumerator.new { |y| p((y << 1 << 2).equal?(y)) }.each { |x| x } }
def y1 = yield({a: 2})
t { y1 { |x = 7, a: 0| [x, a] } }
def rest(*a, k: 0) = [a, k]
t { [rest({k: 1}), rest(k: 1), rest(1, {k: 1}), send(:rest, {k: 2}), method(:rest).call({k: 3}), [{k: 4}].map(&method(:rest))] }
`, `ArgumentError: unknown keywords: :x, :y
ArgumentError: unknown keywords: :x, "y"
ArgumentError: missing keyword: :a
ArgumentError: missing keywords: :a, :b
ArgumentError: missing keywords: :a, :b
ArgumentError: missing keyword: :a
ArgumentError: missing keywords: :b, :d
ArgumentError: missing keyword: :b
ArgumentError: missing keyword: :d
ArgumentError: wrong number of arguments (given 1, expected 0; required keywords: a, b)
ArgumentError: wrong number of arguments (given 1, expected 0; required keywords: a, b)
ArgumentError: wrong number of arguments (given 0, expected 1+; required keyword: k)
ArgumentError: missing keyword: :k
ArgumentError: wrong number of arguments (given 0, expected 1)
1
:ok
[:ok, 1]
ArgumentError: no keywords accepted
ArgumentError: no keywords accepted
1
ArgumentError: wrong number of arguments (given 0, expected 1)
[1, 2, 1, 1, -2, -3]
[[[:req, :a], [:nokey]], [[:nokey]], 0, [[:req, :a], [:keyreq, :b], [:keyreq, :d], [:key, :c], [:keyrest, :r]]]
ArgumentError: missing keywords: :a, :b
ArgumentError: unknown keywords: :c, :d
[nil, 1]
ArgumentError: missing keywords: :y, :w
ArgumentError: missing keywords: :y, :w
ArgumentError: unknown keywords: :z, :q
[1, 2]
[[1, {a: 2}], {a: 3}, 4, nil]
[1, {a: 2}]
[[[1, {a: 2}], 0]]
[5, 6]
[1, 2]
[{a: 2}, 0]
[[{a: 2}, 0], [[{a: 2}, 0]], [7, 2], [{a: 2}, 0]]
true
true
[{a: 2}, 0]
[[[{k: 1}], 0], [[], 1], [[1, {k: 1}], 0], [[{k: 2}], 0], [[{k: 3}], 0], [[[{k: 4}], 0]]]
`},
	// an alias of an inherited method belongs to the class that made it, but
	// super in its body goes on from the class the method is from
	// (Concurrent::Map aliases []=, which locks a Mutex around super)
	{"alias_inherited_super", `
class A; def f(x) = "A#{x}"; def g(x) = "Ag#{x}"; end
class B < A
  def f(x) = "B" + super
  def g(x) = [1].map { "B" + super }.first
end
class C < B
  alias_method :pf, :f
  alias pg g
end
module Mo; def f(x) = "M" + super; end
class D < A; include Mo; alias_method :mf, :f; end
module Al; def t(x) = "Al" + super; end
module Bl; include Al; alias_method :u, :t; end
class H; def t(x) = "H#{x}"; end
class I < H; include Bl; end
class S; class << self; def x = "S"; end; end
class S2 < S; class << self; def x = "2" + super; end; end
class S3 < S2; class << self; alias_method :z, :x; end; end
out = [C.new.pf(1), C.new.pg(1), D.new.mf(1), I.new.u(3), S3.z, C.instance_method(:pf).owner, C.new.method(:pf).owner,
  C.method_defined?(:pf, false), B.method_defined?(:pf), C.instance_method(:pf).bind(C.new).call(4), C.new.method(:pf).call(5)]
class C; private :pg; end
out << C.new.send(:pg, 2)
class C4 < C; alias_method :pf4, :pf; end
out << C4.new.pf4(6) << C4.instance_method(:pf4).owner
class B; def f(x) = "new"; end     # the alias keeps the old body and its super
out << C.new.pf(8)
module Pre; def f(x) = "P" + super; end
class B; prepend Pre; end
out << C.new.pf(9) << C.new.method(:pf).call(9)
class C; def pf(x) = "own" + (super rescue "none"); end
out << C.new.pf(1)
class C; undef pf; end
out << C.new.respond_to?(:pf)
puts out.join(" ")
`, "BA1 BAg1 MA1 AlH3 2S C C true false BA4 BA5 BAg2 BA6 C4 BA8 BA9 BA9 ownnone false\n"},
	// a call with a block to a compiled method of fixed arity runs its
	// fixed-arity function directly (AotCallN, aotInvoke): yield, &blk,
	// block_given?, break/next/return, a lambda or &:sym as the block
	{"fixed-arity-with-block", `class FB
  def y0 = yield
  def y1(a) = yield(a)
  def y2(a, b) = yield(a, b)
  def g0 = block_given?
  def keep(&b) = b
  def m1(a) = [a, block_given? ? yield(a) : :none]
end
o = FB.new
r = []
r << o.y0 { 1 } << o.y1(2) { |x| x * 10 } << o.y2(3, 4) { |a, b| a + b }
r << o.g0 << o.g0 { }
k = o.keep { |x| x + 1 }
r << k.call(5) << k.lambda?
r << [1, 2, 3].map { |i| o.y1(i) { |x| break x * 100 if x == 2; x } }
r << o.y1(7) { |x| next x - 1 }
l = ->(x) { x * 3 }
r << o.y1(4, &l) << o.m1(1) << o.m1(2) { |x| -x } << o.m1(:s, &:to_s)
def outer(o) = o.y0 { return :early }
r << outer(o)
p r
`, `[1, 20, 7, false, true, 6, false, [1, 200, 3], 6, 12, [1, :none], [2, -2], [:s, "s"], :early]
`},
	// a compiled method called from Go with keywords (Method#call: the
	// trampoline) gets them in the argument buffer, not a copy per call
	{"trampoline-kwargs", `def keep(*a, **k) = [a, k]
def kw2(a, b: 0, **r) = [a, b, r]
def nest(*a, **k) = (inner = keep(9, y: 8); [a, k, inner, keep(*a, **k)])
r = []
r << method(:keep).call(1, 2, x: 3)
r << method(:kw2).call(1, b: 2, c: 3)
r << method(:nest).call(5, z: 6)
r << method(:keep).call(1, **{})
h = {q: 1}
r << method(:keep).call(**h) << h
p r
`, `[[[1, 2], {x: 3}], [1, 2, {c: 3}], [[5], {z: 6}, [[9], {y: 8}], [[5], {z: 6}]], [[1], {}], [[], {q: 1}], {q: 1}]
`},
	// Array#include? as rb_equal: identity first, no call for elements whose
	// == is BasicObject's, the live length for an == that grows the Array
	{"ary-include-equal", `class Q; def ==(o) = o == :q; end
class Mut; def initialize(a) = @a = a; def ==(o) = (@a << :late; false); end
o = Object.new
a = [:a, nil, 1, 2.0, "s", o, Q.new]
r = [a.include?(:a), a.include?(nil), a.include?(1.0), a.include?(2), a.include?("s"), a.include?(o), a.include?(Object.new), a.include?(:q), a.include?(:zz)]
m = []; m << Mut.new(m); r << m.include?(:late)
r << [0.0/0.0].include?(0.0/0.0)
p r
`, `[true, true, true, true, true, true, false, true, false, true, false]
`},
	// BasicObject#!= answered without a call (methodObjNotEqual): identity
	// while == is BasicObject's, else !(a == b) through the receiver's ==
	{"neq-builtin", `class E1; def ==(o) = o.is_a?(E1); end
class E2; def ==(o) = raise("boom"); end
class E3; def !=(o) = :mine; end
def ne(a, b) = a != b
x, y = Object.new, Object.new
r = [ne(x, y), ne(x, x), ne(E1.new, E1.new), ne(E1.new, 1), ne(E3.new, 1), ne(:a, :a), ne(:a, :b), ne(nil, false), ne("a", "a"), ne(1, 1.0)]
r << (begin; ne(E2.new, 1); rescue => e; e.message; end)
class Object; def ==(o) = true; end
r << ne(x, y)
p r
`, `[true, false, false, true, :mine, false, true, true, false, false, "boom", false]
`},
	// !obj answers false inline while the receiver's class's #! is still
	// BasicObject's (AotNot, AotCoreObjNot); a #! defined later, on the
	// class or a singleton, is called
	{"not-object-site", `class NA; end
class NB; def !; :custom; end; end
def neg(o) = !o
a = NA.new
r = [neg(a), neg(a), neg(nil), neg(false), neg(1), neg(NB.new), neg(a)]
class NA; def !; :late; end; end
r << neg(a)
o = Object.new
r << neg(o)
def o.!; :single; end
r << neg(o) << neg(Object.new)
p r
`, `[false, false, true, true, false, :custom, false, :late, false, :single, false]
`},
	// one attr_reader/attr_writer site reaching readers of different
	// variables on objects of one shape; class-level ivar reads
	{"ivar-cache-names", `class A; attr_accessor :x, :y; def initialize = (@x = :ax; @y = :ay); end
class B; attr_accessor :y, :x; def initialize = (@x = :bx; @y = :by); end
class A; alias foo x; alias foo= x=; end
class B; alias foo y; alias foo= y=; end
def rd(o) = o.foo
def wr(o, v) = (o.foo = v)
a, b = A.new, B.new
r = [rd(a), rd(b), rd(a), rd(b)]
wr(a, 1); wr(b, 2); wr(a, 3)
r << [a.x, a.y, b.x, b.y]
class K; @civ = :k; X = 1; def self.civ = @civ; end
r << K.civ << K.civ
begin; K.remove_instance_variable(:X); rescue NameError => e; r << e.class; end
r << K::X
p r
`, `[:ax, :by, :ax, :by, [3, :ay, :bx, 2], :k, :k, NameError, 1]
`},
	// Base::Name sites cache per base class and constant serial (AotScopedConstGetIC)
	{"scoped-const-cache", `module Outer; X = 1; end
class Base; Y = :base_y; end
class Sub < Base; end
module Mix; Z = :mix; end
def rd(k) = [k::Y, (k::Z rescue :none)]
r = []
r << Outer::X << rd(Sub)
Outer.send(:remove_const, :X); Outer.const_set(:X, 2)
r << Outer::X
Sub.const_set(:Y, :sub_y)
r << rd(Sub)
Sub.include(Mix)
r << rd(Sub)
Sub.send(:remove_const, :Y)
r << rd(Sub)
class Base; def self.const_missing(n) = [:missing, n]; end
r << Sub::Nope << Sub::Nope
r << 3.times.map { |i| [Outer, Base][i % 2]::const_get(:X) rescue :err }.size
def rd2(k) = k::Q
[Base, Sub, Outer, Mix].each { |k| k.const_set(:Q, k.name) }
r << [Base, Sub, Outer, Mix, Base].map { rd2(_1) }
p r
`, `[1, [:base_y, :none], 2, [:sub_y, :none], [:sub_y, :mix], [:base_y, :mix], [:missing, :Nope], [:missing, :Nope], 3, ["Base", "Sub", "Outer", "Mix", "Base"]]
`},
	// a call site past its polymorphic entries uses the method cache; redefinitions still apply
	{"megamorphic-site", `cs = (1..7).map { |i| Class.new { define_method(:foo) { i } } }
def call_foo(o) = o.foo
def kind(o) = case o when Range then :r when Array then :a when Hash then :h when String then :s else :x end
objs = cs.map(&:new)
r = []
2.times { r << objs.map { |o| call_foo(o) } }
cs[5].class_eval { def foo = :redefined }
r << objs.map { |o| call_foo(o) }
s = objs[2]; def s.foo = :single
r << objs.map { |o| call_foo(o) }
cs[0].send(:remove_method, :foo)
r << (call_foo(objs[0]) rescue $!.class)
r << [1..2, [1], {a: 1}, "s", 3, nil, :y].map { |o| kind(o) }
p r
`, `[[1, 2, 3, 4, 5, 6, 7], [1, 2, 3, 4, 5, 6, 7], [1, 2, 3, 4, 5, :redefined, 7], [1, 2, :single, 4, 5, :redefined, 7], NoMethodError, [:r, :a, :h, :s, :x, :x, :x]]
`},
	// Array#join of Strings is built at its size (joinStrings)
	{"join-strings", `class MyS < String; end
p [%w[a b c].join, %w[a b c].join("-"), [].join(","), ["x"].join(","), ["é", "ü"].join("ß"), [MyS.new("m"), "n"].join("+")]
p [[1, "a", :b, nil].join("|"), ["a", ["b", ["c"]]].join("/"), ["a", 2].join]
j = %w[a b].join(","); j << "!"; p [j, j.frozen?, %w[a b].join.class]
a = ["x"]; a << a
p((a.join rescue $!.class))
`, `["abc", "a-b-c", "", "x", "éßü", "m+n"]
["1|a|b|", "a/b/c", "a2"]
["a,b!", false, String]
ArgumentError
`},
	// interpolation: compiled literal pieces append from the shared literal
	{"interp-literal-cat", `class Tos; def to_s = "T!"; end
class MyS < String; end
def f(b, d) = "a#{b}c#{d}e"
r = []
r << f(1, :x) << f(nil, "y") << f(Tos.new, 2.5) << f(MyS.new("s"), [1])
r << "é#{1}ü#{"ß"}ø"
s = f(1, 2); s << "!"; r << s
r << f(1, 2).frozen?
r << "#{1}#{2}#{3}" << "lit only" << "#{}x"
t = <<~H
  line #{1 + 1} of #{"heredoc"}
  end
H
r << t
p r
`, `["a1cxe", "acye", "aT!c2.5e", "asc[1]e", "é1üßø", "a1c2e!", false, "123", "lit only", "x", "line 2 of heredoc\nend\n"]
`},
	// [x, *a] appends a's elements without copying a first; const_defined?
	// and defined?(Const) make no [file, line]
	{"splat-cat", `a = [1, 2]
b = [0, *a]
b << 9
p [b, a]
c = [*a, *a, 3]
p c
class Sp; def to_a = [7, 8]; end
p [0, *Sp.new, *nil, *5]
d = [*a]
d << 1
p [a, d]
def f(*r) = r
p f(1, *a)
p f(*a, 2)
x = a
p [*x, *x].size
module CD; X = 1; end
class CDK; include CD; end
p [CD.const_defined?(:X), CDK.const_defined?(:X), CDK.const_defined?(:X, false), CDK.const_defined?(:Nope), defined?(CD::X), defined?(CD::Nope)]
`, `[[0, 1, 2, 9], [1, 2]]
[1, 2, 1, 2, 3]
[0, 7, 8, 5]
[[1, 2], [1, 2, 1]]
[1, 1, 2]
[1, 2, 2]
4
[true, true, false, false, "constant", nil]
`},
	// define_method of a block that only returns a variable around it
	// (class_attribute): written through its writer, shadowed, redefined
	{"captured-readers", `module CA
  def self.define(owner, name, value)
    owner.define_singleton_method(name) { value }
    owner.define_singleton_method(:"#{name}=") do |v|
      if owner.equal?(self) then value = v else CA.define(self, name, v) end
    end
  end
end
class Ka; end
class Kb < Ka; end
class Kc < Kb; def self.own = hidden; private_class_method def self.hidden = 5; end
CA.define(Ka, :foo, "a")
CA.define(Ka, :bar, nil)
def rd(k) = k.foo
def rb(k) = k.bar
def both = p([rd(Ka), rd(Kb), rd(Kc), rb(Ka), rb(Kc)])
2.times { both }
Ka.foo = "a2"
both
Kb.foo = [1]
both
Kb.foo << 2
Ka.foo = "a3"
both
Kc.bar = :c
both
def Kb.foo = "mine"
both
class << Kb; remove_method :foo; end
both
p Kc.own
begin; Kc.hidden; rescue NoMethodError => e; p e.class; end
begin; Kc.foo(1); rescue ArgumentError => e; puts e.message; end
i = 0
x = 0
c = Class.new { define_method(:x) { x } }.new
while i < 5; x += i; i += 1; print c.x, " "; end
puts
`, `["a", "a", "a", nil, nil]
["a", "a", "a", nil, nil]
["a2", "a2", "a2", nil, nil]
["a2", [1], [1], nil, nil]
["a3", [1, 2], [1, 2], nil, nil]
["a3", [1, 2], [1, 2], nil, :c]
["a3", "mine", "mine", nil, :c]
["a3", "a3", "a3", nil, :c]
5
NoMethodError
wrong number of arguments (given 1, expected 0)
0 1 3 6 10 
`},
	// is_a?, Module#=== and case/when sites: repeated, polymorphic and redefined
	{"kind-sites", `module Mo; end
class Pa; end
class Ch < Pa; end
class Odd; def self.===(o) = :odd; def is_a?(c) = :mine; end
def isa(o, c) = o.is_a?(c)
def kof(o, c) = o.kind_of?(c)
def eqq(c, o) = c === o
def cs(o, a, b)
  case o
  when a then :a
  when b then :b
  else :none
  end
end
def lit(o)
  case o
  when Integer, Float then :num
  when nil then :nil
  when Mo then :mo
  when Pa then :pa
  when String, Symbol then :text
  when 1..2 then :never
  end
end
def err
  yield
rescue TypeError, NoMethodError => e
  puts e.class
end
pa, ch = Pa.new, Ch.new
2.times do
  p [isa(pa, Pa), isa(ch, Pa), isa(pa, Ch), isa(1, Integer), isa(nil, NilClass), isa(:a, Pa), isa(Pa, Class), isa(Pa, Module), isa(Odd.new, Pa), isa(ch, Mo)]
  p [kof(pa, Pa), kof(1.5, Float), kof(ch, Comparable), kof("", Comparable)]
  p [eqq(Pa, ch), eqq(Pa, 1), eqq(Ch, pa), eqq(Odd, 1), eqq(1, 1), eqq(1..3, 2), eqq(Mo, ch), eqq(Integer, 2), eqq(:a, :a)]
  p [cs(ch, Ch, Pa), cs(pa, Ch, Pa), cs(1, 1..2, 3), cs(:x, Symbol, :x), cs(5, Odd, 1), cs("", Mo, Pa)]
  p [1, 2.0, nil, ch, pa, "s", :s, [], true].map { |o| lit(o) }
end
err { isa(1, 2) }
err { isa(pa, nil) }
err { isa(BasicObject.new, Pa) }
r = [eqq(Mo, ch), isa(ch, Mo), lit(ch)]
class Pa; include Mo; end
p r, [eqq(Mo, ch), isa(ch, Mo), lit(ch), eqq(Mo, Ch.new), isa(pa, Mo)]
s = Object.new
x = [eqq(Comparable, s), isa(s, Comparable)]
s.extend(Comparable)
p x, [eqq(Comparable, s), isa(s, Comparable), eqq(Comparable, Object.new)]
def Mo.===(o) = :mo_eqq
p [eqq(Mo, 1), eqq(Mo, ch), eqq(Pa, ch), lit([]), cs(1, Mo, 1)]
def ch.is_a?(c) = :single
p [isa(ch, Pa), isa(Ch.new, Pa), kof(ch, Pa)]
class Pa; def is_a?(c) = :redef; end
p [isa(pa, Pa), isa(Ch.new, Pa), isa(ch, Pa), isa(1, Integer)]
class Module; alias old_eqq ===; def ===(o) = [:mod, old_eqq(o)]; end
p [eqq(Pa, ch), eqq(Pa, 1), eqq(Mo, 1)]
class Module; alias === old_eqq; end
p [eqq(Pa, ch), eqq(Pa, 1)]
n = 0
400.times { |i| c = Class.new(i.even? ? Pa : Object); o = c.new; n += 1 if eqq(Pa, o); n += 1 if eqq(c, o); n += 1 if kof(o, c); n += 1 if eqq(c, pa); n += 1 if kof(o, Mo) }
p n
`, `[true, true, false, true, true, false, true, true, :mine, false]
[true, true, false, true]
[true, false, false, :odd, true, true, false, true, true]
[:a, :b, :a, :a, :a, :none]
[:num, :num, :nil, :pa, :pa, :text, :text, nil, nil]
[true, true, false, true, true, false, true, true, :mine, false]
[true, true, false, true]
[true, false, false, :odd, true, true, false, true, true]
[:a, :b, :a, :a, :a, :none]
[:num, :num, :nil, :pa, :pa, :text, :text, nil, nil]
TypeError
TypeError
NoMethodError
[false, false, :pa]
[true, true, :mo, true, true]
[false, false]
[true, true, false]
[:mo_eqq, :mo_eqq, true, :mo, :a]
[:single, true, true]
[:redef, :redef, :single, true]
[[:mod, true], [:mod, false], :mo_eqq]
[true, false]
1200
`},
	// attr_reader sites: other classes, shapes, visibility and redefinition
	{"attr-sites", `class A
  attr_reader :x, :late
  attr_accessor :y
  def initialize(x, y = nil)
    @x = x
    @y = y
  end
  def set(k, v) = instance_variable_set(k, v)
  def priv = hid
  def me = self.x
  private attr_reader :hid
end
class B < A
  def initialize(x)
    @z = 0
    @y = x
    @x = [x]
  end
end
class C
  def x = :c
  def y = :cy
end
class D
  def method_missing(n, *) = [:mm, n]
  def respond_to_missing?(*) = true
end
class S1 < String
  attr_reader :x
  def initialize(x) = (@x = x; super())
end
M = Module.new { attr_accessor :x }
def rx(o) = o.x
def ry(o) = o.y
def late(o) = o.late
def try(o) = o.hid
def err
  yield
rescue NoMethodError => e
  puts e.message.split(" for ")[0]
end
a = A.new(1, 2)
b = B.new(3)
p [rx(a), rx(a), rx(b), rx(a), rx(C.new), rx(D.new), rx(a), rx(S1.new(7)), rx(S1.new(8)), rx(b)]
p [ry(a), ry(b), ry(b), ry(C.new), ry(a)]
p [late(a), late(a)]
a.set(:@late, 5)
p [late(a), late(A.new(1)), late(a), rx(a), a.me, a.me, a.priv, a.priv]
a.y = 9
p [ry(a), ry(a)]
def a.x = :single
p [rx(a), rx(A.new(4)), rx(a)]
c = A.new(6)
p [rx(c), rx(c)]
class A; def x = [:redef, @x]; end
p [rx(c), rx(c), rx(b)]
class B; attr_reader :x; end
p [rx(b), rx(b), rx(c)]
class A; attr_reader :x; end
p [rx(c), rx(c)]
c.singleton_class.include(M)
p [rx(c), rx(c)]
c.freeze
p [rx(c), ry(c)]
c = A.new(1).tap { |o| o.remove_instance_variable(:@x) }
p [rx(c), ry(c), ry(c)]
class A; undef_method :y; end
err { ry(c) }
err { try(c) }
err { rx(nil) }
err { rx(5) }
class A; public :hid; end
p [try(c), try(c)]
class A; private :hid; end
err { try(c) }
n = 0
300.times { |i| n += rx(A.new(i)) + rx(B.new(i))[0] }
p n
`, `[1, 1, [3], 1, :c, [:mm, :x], 1, 7, 8, [3]]
[2, 3, 3, :cy, 2]
[nil, nil]
[5, nil, 5, 1, 1, 1, nil, nil]
[9, 9]
[:single, 4, :single]
[6, 6]
[[:redef, 6], [:redef, 6], [:redef, [3]]]
[[3], [3], [:redef, 6]]
[6, 6]
[6, 6]
[6, nil]
[nil, nil, nil]
undefined method 'y'
private method 'hid' called
undefined method 'x'
undefined method 'x'
[nil, nil]
private method 'hid' called
89700
`},
	// methods with optional parameters or closures through their fixed-arity entries
	{"opt-closure-entries", `def err
  yield
rescue ArgumentError, NoMethodError => e
  puts "#{e.class}: #{e.message.split(" for ")[0]}"
end
class O
  def o1(a = :d) = [a]
  def o2(a, b = a, c = [a, b]) = [a, b, c]
  def o3(a, b, c = b, d = 4) = [a, b, c, d]
  def seven(a, b, c, d, e, f, g = 7) = [a, g]
  def blk(a, b = 2, &k) = [a, b, k ? k.call(a, b) : nil]
  def given(a = 1) = [a, block_given?, block_given? ? yield(a) : nil]
  def fwd(a, b = 5, &k) = [a, b].map(&k)
  def nilopt(a = nil, b = (a.nil? ? :n : a)) = [a, b]
  def counter(n = 0) = -> { n += 1 }
  def c0 = [1, 2].map { |x| [x, self.class] }
  def c1(a) = [1, 2].map { |x| a += x }
  def c2(a, b)
    [1, 2, 3].each { |x| return [:ret, x, b] if x == a }
    a = 9
    [1].each { b = a }
    b
  end
  def cb(a, &k) = [a].map { |x| k ? k.call(x) : x }
  def cy(a) = [a, a].map { |x| yield x }
  def keep(&k) = -> { k }
  def rec(n, acc = []) = n == 0 ? acc : rec(n - 1, acc + [n])
  def ens(a = 1, b = 2)
    return [a, b].each { |x| return x if x > 1 }
  ensure
    a = b
  end
end
class O2 < O
  def o1(a = :sub) = super + [:s]
  def o2(a, b = 7, *) = super(a, b)
  def o3(a, b, c = 0, d = 1)
    c = :mod
    super
  end
  def c1(a) = [0].flat_map { super }
  def blk(a, b = 3) = super
end
o = O.new
p o.o1, o.o1(nil), o.o1({k: 1}), o.o1(k: 1), o.o2(1), o.o2(1, nil), o.o2(1, 2, 3), o.o3(1, 2), o.o3(1, 2, 3), o.o3(1, 2, 3, 5)
p o.seven(1, 2, 3, 4, 5, 6), o.seven(1, 2, 3, 4, 5, 6, 8)
p o.blk(1), o.blk(1) { |a, b| a + b }, o.blk(3, 4) { |a| a }, o.blk(1, &:+), o.given, o.given(2) { |a| a * 3 }, o.given { |a| a }
p o.fwd(1, &:to_s), o.fwd(1, 2) { |a| a + 1 }, o.nilopt, o.nilopt(3), o.nilopt(3, nil)
k = o.counter
k2 = o.counter(10)
p [k.call, k.call, k2.call, k.call, k2.call]
p o.c0, o.c1(5), o.c2(2, :b), o.c2(7, :b), o.cb(1), o.cb(1) { |x| x + 1 }, o.cy(4) { |x| -x }, o.cy([1, 2]) { |a, b| b }
p o.keep { 42 }.call.call, o.keep.call, o.rec(4), o.ens, o.ens(5), o.ens(0, 1)
s = O2.new
p s.o1, s.o1(1), s.o2(1), s.o3(1, 2), s.o3(1, 2, 3, 4), s.c1(1), s.blk(1) { |a, b| [b, a] }, s.blk(1, 2)
err { o.o1(1, 2) }
err { o.o2 }
err { o.o3(1) }
err { o.o3(1, 2, 3, 4, 5) }
err { o.c1 }
err { o.c2(1) }
err { o.cb(1, 2) { } }
err { o.send(:o2, *[1, 2, 3, 4]) }
p o.send(:o2, *[1, 2]), o.public_send(:o1, 3), o.method(:o2).call(1), o.method(:c1).to_proc.call(1), o.method(:o2).arity, o.method(:o2).parameters
p [3, 4].map(&o.method(:o1)), O.instance_method(:blk).bind_call(o, 6) { |*a| a }
r = 0
500.times { |i| r += o.o2(i)[1] + o.c1(i).size + o.rec(3).size + o.fwd(i) { |x| x }.size }
p r
`, `[:d]
[nil]
[{k: 1}]
[{k: 1}]
[1, 1, [1, 1]]
[1, nil, [1, nil]]
[1, 2, 3]
[1, 2, 2, 4]
[1, 2, 3, 4]
[1, 2, 3, 5]
[1, 7]
[1, 8]
[1, 2, nil]
[1, 2, 3]
[3, 4, 3]
[1, 2, 3]
[1, false, nil]
[2, true, 6]
[1, true, 1]
["1", "5"]
[2, 3]
[nil, :n]
[3, 3]
[3, nil]
[1, 2, 11, 3, 12]
[[1, O], [2, O]]
[6, 8]
[:ret, 2, :b]
9
[1]
[2]
[-4, -4]
[2, 2]
42
nil
[4, 3, 2, 1]
2
5
[0, 1]
[:sub, :s]
[1, :s]
[1, 7, [1, 7]]
[1, 2, :mod, 1]
[1, 2, :mod, 4]
[2, 4]
[1, 3, [3, 1]]
[1, 2, nil]
ArgumentError: wrong number of arguments (given 2, expected 0..1)
ArgumentError: wrong number of arguments (given 0, expected 1..3)
ArgumentError: wrong number of arguments (given 1, expected 2..4)
ArgumentError: wrong number of arguments (given 5, expected 2..4)
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 1, expected 2)
ArgumentError: wrong number of arguments (given 2, expected 1)
ArgumentError: wrong number of arguments (given 4, expected 1..3)
[1, 2, [1, 2]]
[3]
[1, 1, [1, 1]]
[2, 4]
-2
[[:req, :a], [:opt, :b], [:opt, :c]]
[[3], [4]]
[6, 2, [6, 2]]
128250
`},
	// literal keyword pairs, yield and Class#new through the compiled fast paths
	{"kw-yield-new", `class K
  def req(x, k:) = [x, k]
  def opt(x, k: 1, j: x) = [x, k, j]
  def none(k: 1, j: 2) = [k, j]
  def pos(a, b = 5, k: 1) = [a, b, k]
  def rest(a, *r, k: 1) = [a, r, k]
  def deep(n, k: nil, z: deflt(1, m: 7)) = n == 0 ? [k, z] : deep(n - 1, k: [n, k])
  def deflt(a, m: 0) = opt(a, j: m, k: opt(m, k: 3))
  def keep(x, k: 1, &b) = [x, k, b]
  def yl(x, k: 0) = yield(x, k)
  def redefault(k: 1)
    k = none(k: k, j: k) if k == 1
    k
  end
  protected def prot(k: 1) = k
  def callprot(o) = o.prot(k: 4)
end
class K2 < K
  def opt(x, k: 9, j: 8)
    super(x, k: k, j: j) + [:sub]
  end
end
def err
  yield
rescue ArgumentError, NoMethodError, LocalJumpError, FrozenError => e
  puts "#{e.class}: #{e.message.split("#<")[0]}"
end
o = K.new
p o.req(1, k: 2), o.opt(1), o.opt(1, k: 2), o.opt(1, j: 3), o.opt(1, j: 3, k: 4)
p o.none, o.none(j: 5), o.pos(1, k: 2), o.pos(1, 2, k: 3), o.rest(1, 2, 3, k: 4), o.rest(1, k: nil)
p o.deep(3, k: :a), o.redefault, o.redefault(k: 1), o.redefault(k: 2)
p K2.new.opt(1), K2.new.opt(1, k: 2), o.callprot(K.new)
x, k, b = o.keep(1, k: 2) { |v| [v, x] }
p x, k, b.call(3)
p o.yl(1, k: 2) { |a, c| [c, a] }, o.yl([1, 2]) { |a| a }
err { o.req(1) }
err { o.req(1, z: 1) }
err { o.req(1, k: 1, z: 1) }
err { o.opt(k: 1) }
err { o.opt(1, 2, k: 1) }
err { o.prot(k: 1) }
def y0 = yield
def y1(a) = yield(a)
def y2(a, b) = yield(a, b)
def y3(a, b, c) = yield(a, b, c)
p y0 { 1 }, y1(2) { |a| a }, y1([3, 4]) { |a, b| [b, a] }, y2(5, 6) { |a| a }, y2(5, 6) { |a, b, c| [a, b, c] }
p y3(1, 2, 3) { |*a| a }, y1([1, [2, 3]]) { |a, (b, c)| [a, b, c] }, y1(7, &:to_s), y2(7, 2, &:to_s)
p y1(3, &->(a) { a * 2 }), y2(3, 4, &->(a, b) { return a * b }), y1("x", &method(:String))
err { y0 }
err { y1(1) }
err { y2(1, 2, &->(a) { a }) }
p y1(1) { |a| y1(a + 1) { |c| y2(a, c) { |d, e| [a, c, d, e] } } }
p y1(1) { |a| break [:brk, a] }, y1(1) { next :nxt }
def nl(a) = y1(a) { |v| return [:ret, v] }
p nl(4)
def many(n)
  out = []
  n.times { |i| y1(i) { |v| out << [v, y2(v, i) { |a, b| a + b }] } }
  procs = (0...3).map { |i| keepb { |v| [i, v] } }
  out << procs.map { |q| q.call(1) }
  out
end
def keepb(&b) = b
p many(4)
class I
  attr_reader :a, :b, :c, :d, :e, :f
  def initialize(n = 0)
    @a = n.to_s; @b = [n]; @c = n; @d = nil; @e = 1.5; @f = :f
    @a = "#{@a}!"
  end
  def set(v) = @c = v
end
class I1; def initialize(x); @x = x; end; end
class I2 < I1; def initialize(x, y); super(x); @y = y; end; end
class I3; def initialize; raise ArgumentError, "no"; end; end
class I4; private_class_method :new; def self.make = new; end
is = (0...200).map { |i| I.new(i) }
400.times { I1.new("g") }
GC.start
p is.all? { |i| i.a == "#{i.c}!" && i.b == [i.c] && i.d.nil? && i.e == 1.5 && i.f == :f }
is.each { |i| i.set([i.c]) }
GC.start
p is.sum { |i| i.c[0] }, I.new.b
p I2.new(1, 2).instance_variables, I1.new(3).instance_variables
err { I3.new }
err { I1.new }
err { I4.new }
p I4.make.class
err { I.new(1).freeze.set(2) }
p Class.new(Array) { def initialize(n); super(n, 0); end }.new(2)`, `[1, 2]
[1, 1, 1]
[1, 2, 1]
[1, 1, 3]
[1, 4, 3]
[1, 2]
[1, 5]
[1, 5, 2]
[1, 2, 3]
[1, [2, 3], 4]
[1, [], nil]
[[1, [2, [3, :a]]], [1, [7, 3, 7], 7]]
[1, 1]
[1, 1]
2
[1, 9, 8, :sub]
[1, 2, 8, :sub]
4
1
2
[3, 1]
[2, 1]
[1, 2]
ArgumentError: missing keyword: :k
ArgumentError: missing keyword: :k
ArgumentError: unknown keyword: :z
ArgumentError: wrong number of arguments (given 0, expected 1)
ArgumentError: wrong number of arguments (given 2, expected 1)
NoMethodError: protected method 'prot' called for an instance of K
1
2
[4, 3]
5
[5, 6, nil]
[1, 2, 3]
[1, 2, 3]
"7"
"111"
6
12
"x"
LocalJumpError: no block given (yield)
LocalJumpError: no block given (yield)
ArgumentError: wrong number of arguments (given 2, expected 1)
[1, 2, 1, 2]
[:brk, 1]
:nxt
[:ret, 4]
[[0, 0], [1, 2], [2, 4], [3, 6], [[0, 1], [1, 1], [2, 1]]]
true
19900
[0]
[:@x, :@y]
[:@x]
ArgumentError: no
ArgumentError: wrong number of arguments (given 0, expected 1)
NoMethodError: private method 'new' called for class I4
I4
FrozenError: can't modify frozen I: 
[0, 0]
`},
	// send/__send__/public_send: compiled sites dispatch the named method (aotSend)
	{"send-dispatch", `class S
  def pub(a = 0, *r, k: 1, &b) = [a, r, k, b ? b.call : nil]
  def bang! = :bang
  private def priv(x) = [:priv, x]
  protected def prot = :prot
  def method_missing(n, *a, **kw) = n.to_s.start_with?("dyn_") ? [:mm, n, a, kw] : super
  def respond_to_missing?(n, p = false) = n.to_s.start_with?("dyn_") || super
  def via_self = [send(:priv, 1), __send__(:prot), public_send(:pub, 2)]
end
class T < S
  def send(*a) = [:own_send, a]
end
s = S.new
p s.send(:pub)
p s.send(:pub, 1, 2, 3, k: 4) { :blk }
p s.__send__(:priv, 5)
p s.send("priv", 6)
p s.send(:prot)
p s.send(:dyn_x, 1, z: 2)
p s.public_send(:pub, 7, k: 8)
p s.public_send(:dyn_y)
p s.via_self
p T.new.send(:pub, 9)
p T.new.__send__(:pub, 9)
class U
  private def priv(x) = x
  protected def prot(x) = x
end
%i[priv prot].each do |m|
  begin
    U.new.public_send(m, 1)
  rescue NoMethodError => e
    p [m, e.message.split(" ").first(2).join(" ")]
  end
end
begin
  s.send(:nope)
rescue NoMethodError => e
  p e.name
end
begin
  s.send
rescue ArgumentError => e
  p e.class
end
names = %i[pub bang!]
p names.map { |n| s.send(n) }
a = [:pub, 3]
p s.send(*a)
h = {k: 5}
p s.send(:pub, 1, **h)
p 3.send(:+, 4), "ab".public_send(:upcase), [1, 2].send(:map) { _1 * 2 }
`, `[0, [], 1, nil]
[1, [2, 3], 4, :blk]
[:priv, 5]
[:priv, 6]
:prot
[:mm, :dyn_x, [1], {z: 2}]
[7, [], 8, nil]
[:mm, :dyn_y, [], {}]
[[:priv, 1], :prot, [2, [], 1, nil]]
[:own_send, [:pub, 9]]
[9, [], 1, nil]
[:priv, "private method"]
[:prot, "protected method"]
:nope
ArgumentError
[[0, [], 1, nil], :bang]
[3, [], 1, nil]
[1, [], 5, nil]
7
"AB"
[2, 4]
`},
	// call sites that see many receiver classes, and singleton receivers
	{"megamorphic-sites", `classes = (1..10).map { |i| Class.new { define_method(:k) { i } } }
def call_k(o) = o.k
objs = classes.map(&:new)
p 3.times.map { objs.map { |o| call_k(o) }.sum }
classes[4].define_method(:k) { :redefined }
p objs.map { |o| call_k(o) }
module Extra; def k = :extra; end
classes[7].include(Extra)
classes[8].prepend(Extra)
p objs.map { |o| call_k(o) }
class Base; def who = :base; end
def call_who(o) = o.who
a, b, c = Base.new, Base.new, Base.new
a.singleton_class; b.singleton_class
p [call_who(a), call_who(b), call_who(c)]
def a.who = :a_own
p [call_who(a), call_who(b), call_who(c)]
module Ext; def who = :ext; end
b.extend(Ext)
p [call_who(a), call_who(b), call_who(c)]
class Base; def who = :base2; end
p [call_who(a), call_who(b), call_who(c)]
ms = (1..12).map { |i| Class.new(Base) }
p ms.map { |k| call_who(k.new) }.uniq
ms[3].define_method(:who) { :sub }
p ms.map { |k| call_who(k.new) }.uniq
`, `[55, 55, 55]
[1, 2, 3, 4, :redefined, 6, 7, 8, 9, 10]
[1, 2, 3, 4, :redefined, 6, 7, 8, :extra, 10]
[:base, :base, :base]
[:a_own, :base, :base]
[:a_own, :ext, :base]
[:a_own, :ext, :base2]
[:base2]
[:base2, :sub]
`},
	// compiled frames keep the line of each call (one line write per line)
	{"source-lines", `def where = caller_locations(1, 1)[0].lineno
def id(x) = x
def m(flag)
  out = [where, id(1).then { where }]
  out << where
  2.times { out << where }
  out << where
  if flag
    out << where
  else
    out << where
  end
  out << where
  begin
    raise "x" if flag
    out << where
  rescue
    out << where
  end
  out << id(where) << where
  out
end
p m(true), m(false)
def deep = raise("boom")
def a
  x = 1
  deep
end
begin; a; rescue => e; p e.backtrace_locations.first(2).map(&:lineno); end
`, `[4, 4, 5, 6, 6, 7, 9, 13, 18, 20, 20]
[4, 4, 5, 6, 6, 7, 11, 13, 16, 20, 20]
[24, 27]
`},
	// remove_const: cached lookups of the constant see it gone
	{"remove-const-cache", `class K
  X = 1
  def self.x = X
end
module M; Y = 2; end
class K2; include M; def self.y = Y; end
p [K.x, K2.y]
K.send(:remove_const, :X)
M.send(:remove_const, :Y)
p [(K.x rescue $!.class), (K2.y rescue $!.class)]
`, `[1, 2]
[NameError, NameError]
`},
	// extend: a lookup from the object's singleton class sees the module's
	// constants; extending other objects changes no cached lookup
	{"extend-const-cache", `Z = :top
module Ext; Z = :ext; end
module Other; Z = :other; end
o = Object.new
class << o
  def z = Z
end
class Plain; def z = Z; end
pl = Plain.new
p [o.z, pl.z]
x = Object.new
x.extend(Other)
p [o.z, pl.z, x.singleton_class.const_get(:Z)]
o.extend(Ext)
p [o.z, pl.z]
`, `[:top, :top]
[:top, :top, :other]
[:ext, :top]
`},
	// caller and backtraces across compiled, Go and bytecode frames (lazy source frames)
	{"frames-mixed", `def locs(n = 2) = caller_locations(1, 8).map(&:lineno).chunk_while { |a, b| a == b }.map(&:first).first(n)
class C
  def via_send = send(:inner)
  def inner = locs
  def via_each = [1].map { |x| locs(3) }.first
  def via_exec = instance_exec(2) { |k| locs(k) }
  define_method(:dm) { locs(2) }
  def method_missing(name, *) = name == :ghost ? locs(2) : super
  def respond_to_missing?(*) = true
  def tap_it = 1.tap { return locs(3) }
end
c = C.new
p c.via_send
p c.via_each
p c.via_exec
p c.dm
p c.ghost
p c.tap_it
p Fiber.new { c.inner }.resume
def boom(n) = n.zero? ? raise("x") : boom(n - 1)
begin
  boom(2)
rescue => e
  p e.backtrace_locations.first(4).map(&:lineno)
end
def wrap
  yield
rescue => e
  e.backtrace_locations.first(1).map(&:lineno)
end
p wrap { [1].each { raise "y" } }
p [3, 1, 2].sort_by { |x| locs(1)[0][0] + x }
def outer = Array.new(1) { locs(3) }.first
p outer
def via_exec2(o) = o.instance_exec { Array.new(1) { locs(4) }.first }
p via_exec2(c)
def missing(o)
  o.public_send(:nope_x)
rescue NoMethodError => e
  e.backtrace_locations.map(&:lineno).first(1)
end
p missing(Object.new)
def h_each = {a: 1}.each { |k, v| return locs(3) }
p h_each
`, `[4, 3]
[5, 14]
[6, 15]
[7, 16]
[8, 17]
[10, 18]
[4, 19]
[20, 20, 20, 22]
[31]
[1, 2, 3]
[33, 34]
[35, 36]
[38]
[43, 44]
`},
	// def f(...) / delegate: rest and keywords handed on without copies (AotEnterForward)
	{"forward-args", `
class Target
  def pos(*a) = a
  def kw(a = 0, k: 1, **rest) = [a, k, rest]
  def blk(x) = yield(x)
  def h(x) = x
  def boom = raise(NoMethodError.new("boom", :boom))
end
class Fwd
  def initialize; @t = Target.new; @a = []; end
  def pos(...) = @t.pos(...)
  def kw(...) = @t.kw(...)
  def blk(...) = @t.blk(...)
  def h(*args, **opts, &b) = @t.h(*args, **opts, &b)
  def push(...) = @a.push(...)
  def a = @a
  def nested(...) = pos(...)
  def boom(...)
    @t.boom(...)
  rescue NoMethodError => e
    [:rescued, e.message]
  end
  def first(...)
    x = @t
    x.pos(...)
  end
end
f = Fwd.new
p f.pos, f.pos(1, 2), f.pos(1, {a: 1}), f.pos(*[3, 4])
p f.kw, f.kw(5), f.kw(k: 2), f.kw(5, k: 3, z: 4), f.kw(**{}), f.kw(1, **{k: 9})
p f.blk(2) { |x| x * 10 }
p f.h({a: 1}), f.h(a: 2)
p f.push(1, 2), f.push(*[3]), f.a
p f.nested(7, 8), f.boom, f.first(:x)
h = {k: 5}
r = f.kw(**h); h[:k] = 6; p r, h
3.times { |i| p f.blk(i) { |x| x + 100 } }
p f.method(:pos).arity, f.method(:h).parameters
o = Object.new
def o.m(*a, **k) = [a, k]
class Fwd; ruby2_keywords def r2(*a) = @t.kw(*a); end
p f.r2(1, k: 2)
`, `[]
[1, 2]
[1, {a: 1}]
[3, 4]
[0, 1, {}]
[5, 1, {}]
[0, 2, {}]
[5, 3, {z: 4}]
[0, 1, {}]
[1, 9, {}]
20
{a: 1}
{a: 2}
[1, 2, 3]
[1, 2, 3]
[1, 2, 3]
[7, 8]
[:rescued, "boom"]
[:x]
[0, 5, {}]
{k: 6}
100
101
102
-1
[[:rest, :args], [:keyrest, :opts], [:block, :b]]
[1, 2, {}]
`},
	// a fixed-arity entry with an &blk parameter keeps the blocks it stores
	{"block-param-fixed-arity", `
class Keeper
  def initialize; @kept = []; end
  def keep(&blk) = (@kept << blk; blk)
  def keep2(a, b, &blk)
    @kept << blk
    a + b + (blk ? blk.call : 0)
  end
  def fwd(x, &blk) = keep2(x, 1, &blk)
  def run = @kept.compact.map(&:call)
end
k = Keeper.new
3.times { |i| k.keep { i * 10 } }
p k.keep2(1, 2) { 100 }
p k.fwd(5) { 7 }
p k.keep
p k.run
p k.method(:keep2).arity, k.method(:keep2).parameters
begin; k.keep2(1); rescue ArgumentError => e; p e.message; end
`, `103
13
nil
[0, 10, 20, 100, 7]
2
[[:req, :a], [:req, :b], [:block, :blk]]
"wrong number of arguments (given 1, expected 2)"
`},
	// MRI 4.1 output (mri_compat_test.go has them too); here also compiled
	{"const-missing", `
module M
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
`, `"fallback V4_1_0"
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
	{"hash-yield-pairs", `
h = {a: 1, b: 2}
l = ->(k, v) { v > 1 }
def t(m)
  r = begin; yield; rescue ArgumentError => e; "ArgumentError: #{e.message}"; end
  puts "#{m}: #{r.inspect}"
end
t(:select) { h.select(&l) }
t(:filter) { h.filter(&l) }
t(:reject) { h.reject(&l) }
t(:select!) { h.dup.select!(&l) }
t(:reject!) { h.dup.reject!(&l) }
t(:keep_if) { h.dup.keep_if(&l) }
t(:delete_if) { h.dup.delete_if(&l) }
t(:filter_map) { h.filter_map(&l) }
t(:any?) { h.any?(&l) }
t(:all?) { h.all?(&l) }
t(:count) { h.count(&l) }
t(:find) { h.find(&l) }
t(:each) { r = []; h.each(&->(k, v) { r << v }); r }
t(:each_pair) { r = []; h.each_pair(&->(k, v) { r << v }); r }
t(:map) { h.map(&l) }
t(:min_by) { h.min_by(&->(k, v) { -v }) }
t(:sum) { h.sum(&->(k, v) { v }) }
t(:partition) { h.partition(&l) }
t(:group_by) { h.group_by(&l) }
t(:sort_by) { h.sort_by(&->(k, v) { -v }) }
t(:to_h) { h.to_h(&->(k, v) { [v, k] }) }
t(:transform) { h.filter_map { |k, v| k if v > 1 } }
t(:each_with_object) { h.each_with_object([]) { |(k, v), a| a << k } }
t(:sum_proc) { h.sum { |k, v| v } }
t(:select_one) { s = []; h.select { |x| s << x; true }; s }
t(:reject_one) { s = []; h.reject { |x| s << x; false }; s }
t(:map_one) { h.map { |x| x } }
t(:find_lambda_one) { h.find(&->(x) { x[1] > 1 }) }
t(:map_splat) { h.map { |k, v| "#{k}=#{v}" } }
t(:to_h_one) { h.to_h { |x| [x, 1] } }
t(:to_h_bad) { begin; h.to_h { 1 }; rescue TypeError => e; e.message; end }
t(:to_h_len) { h.to_h { [1, 2, 3] } }
t(:to_h_sub) { sc = Class.new(Hash); s = sc[a: 1]; [s.to_h.class == Hash, s.to_h.equal?(s), h.to_h.equal?(h)] }
t(:select_raise) { begin; h.select { |k, v| raise "boom #{k}" }; rescue => e; e.message; end }
`, `select: {b: 2}
filter: {b: 2}
reject: {a: 1}
select!: {b: 2}
reject!: {a: 1}
keep_if: {b: 2}
delete_if: {a: 1}
filter_map: "ArgumentError: wrong number of arguments (given 1, expected 2)"
any?: "ArgumentError: wrong number of arguments (given 1, expected 2)"
all?: "ArgumentError: wrong number of arguments (given 1, expected 2)"
count: "ArgumentError: wrong number of arguments (given 1, expected 2)"
find: [:b, 2]
each: "ArgumentError: wrong number of arguments (given 1, expected 2)"
each_pair: "ArgumentError: wrong number of arguments (given 1, expected 2)"
map: [false, true]
min_by: "ArgumentError: wrong number of arguments (given 1, expected 2)"
sum: "ArgumentError: wrong number of arguments (given 1, expected 2)"
partition: "ArgumentError: wrong number of arguments (given 1, expected 2)"
group_by: "ArgumentError: wrong number of arguments (given 1, expected 2)"
sort_by: "ArgumentError: wrong number of arguments (given 1, expected 2)"
to_h: {1 => :a, 2 => :b}
transform: [:b]
each_with_object: [:a, :b]
sum_proc: 3
select_one: [:a, :b]
reject_one: [:a, :b]
map_one: [[:a, 1], [:b, 2]]
find_lambda_one: [:b, 2]
map_splat: ["a=1", "b=2"]
to_h_one: {a: 1, b: 1}
to_h_bad: "wrong element type Integer (expected array)"
to_h_len: "ArgumentError: element has wrong array length (expected 2, was 3)"
to_h_sub: [true, false, true]
select_raise: "boom a"
`},
	{"string-succ", `
%w[a az zz Zz a9 9 99 Az zZ a-9 1.9 a-z 1-z -9 ** a1b2 Zz9 - . 1.9.9 <<koala>> ***].each { |s| print s.succ.inspect, " " }
puts
p "".succ, "\xFF".b.succ, "\x00".b.succ, (s = "ab\xFF".b.succ; [s.getbyte(0), s.getbyte(1), s.getbyte(2)]), (s = "\x7F".succ; [s.size, s.getbyte(0), s.getbyte(1)])
p ("A".."AD").to_a.size, ("A".."AZ").to_a.last(3), ("a".."e").to_a, ("08".."11").to_a
p ("az".."bc").to_a, ("a"..."e").to_a, ("9".."11").to_a, ("y".."ab").to_a, ("b".."a").to_a, ("A".."c").to_a.size
def take3(r) = (a = []; r.each { |s| a << s; break if a.size == 3 }; a)
p take3("a"..), take3("8"..), ("zz"..."aaa").to_a, ("a".."aa").to_a.size
s = +"az"; s.succ!; p s; s.next!; p s
p "a".next, "x".frozen?
begin; "q".freeze.succ!; rescue FrozenError => e; p e.class; end
`, `"b" "ba" "aaa" "AAa" "b0" "10" "100" "Ba" "aaA" "a-10" "2.0" "b-a" "1-aa" "-10" "*+" "a1b3" "AAa0" "." "/" "2.0.0" "<<koalb>>" "**+" 
""
"\x01\x00"
"\x01"
[97, 99, 255]
[2, 1, 0]
30
["AX", "AY", "AZ"]
["a", "b", "c", "d", "e"]
["08", "09", "10", "11"]
["az", "ba", "bb", "bc"]
["a", "b", "c", "d"]
["9", "10", "11"]
[]
[]
35
["a", "b", "c"]
["8", "9", "10"]
[]
27
"ba"
"bb"
"b"
false
FrozenError
`},
	{"warning-module", `
p Warning.class, Warning.categories, Warning.categories.map { |c| Warning[c] }
Warning[:deprecated] = true; p Warning[:deprecated]
Warning[:deprecated] = false
def e; yield; rescue => x; p [x.class, x.message]; end
e { Warning[:nope] }
e { Warning["deprecated"] }
e { Warning.warn(1) }
o = Object.new; def o.write(s) = print("ERR:" + s); $stderr = o
p Warning.warn("w1\n"), Warning.warn("w2\n", category: :deprecated), Warning.warn("w3\n", category: :experimental)
module Warning; def self.warn(m, category: nil) = print("caught #{m}"); end
warn "via kernel"
warn "a", "b"
`, `Module
[:deprecated, :experimental, :performance, :strict_unused_block]
[false, true, false, false]
true
[ArgumentError, "unknown category: nope"]
[TypeError, "wrong argument type String (expected Symbol)"]
[TypeError, "wrong argument type Integer (expected String)"]
ERR:w1
ERR:w3
nil
nil
nil
caught via kernel
caught a
b
`},
	{"numeric-complex-protocol", `
[3, -3, 0, 2.5, -2.5, -0.0, 0.0/0.0, 3r/4, -1r/2, 2**70, -(2**70)].each do |x|
  p [x, x.abs2, x.arg, x.angle, x.phase, x.conj, x.conjugate, x.real, x.imag, x.imaginary, x.rect, x.rectangular, x.polar, x.real?]
end
`, `[3, 9, 0, 0, 0, 3, 3, 3, 0, 0, [3, 0], [3, 0], [3, 0], true]
[-3, 9, 3.141592653589793, 3.141592653589793, 3.141592653589793, -3, -3, -3, 0, 0, [-3, 0], [-3, 0], [3, 3.141592653589793], true]
[0, 0, 0, 0, 0, 0, 0, 0, 0, 0, [0, 0], [0, 0], [0, 0], true]
[2.5, 6.25, 0, 0, 0, 2.5, 2.5, 2.5, 0, 0, [2.5, 0], [2.5, 0], [2.5, 0], true]
[-2.5, 6.25, 3.141592653589793, 3.141592653589793, 3.141592653589793, -2.5, -2.5, -2.5, 0, 0, [-2.5, 0], [-2.5, 0], [2.5, 3.141592653589793], true]
[-0.0, 0.0, 3.141592653589793, 3.141592653589793, 3.141592653589793, -0.0, -0.0, -0.0, 0, 0, [-0.0, 0], [-0.0, 0], [0.0, 3.141592653589793], true]
[NaN, NaN, NaN, NaN, NaN, NaN, NaN, NaN, 0, 0, [NaN, 0], [NaN, 0], [NaN, NaN], true]
[(3/4), (9/16), 0, 0, 0, (3/4), (3/4), (3/4), 0, 0, [(3/4), 0], [(3/4), 0], [(3/4), 0], true]
[(-1/2), (1/4), 3.141592653589793, 3.141592653589793, 3.141592653589793, (-1/2), (-1/2), (-1/2), 0, 0, [(-1/2), 0], [(-1/2), 0], [(1/2), 3.141592653589793], true]
[1180591620717411303424, 1393796574908163946345982392040522594123776, 0, 0, 0, 1180591620717411303424, 1180591620717411303424, 1180591620717411303424, 0, 0, [1180591620717411303424, 0], [1180591620717411303424, 0], [1180591620717411303424, 0], true]
[-1180591620717411303424, 1393796574908163946345982392040522594123776, 3.141592653589793, 3.141592653589793, 3.141592653589793, -1180591620717411303424, -1180591620717411303424, -1180591620717411303424, 0, 0, [-1180591620717411303424, 0], [-1180591620717411303424, 0], [1180591620717411303424, 3.141592653589793], true]
`},
	{"numeric-sign-bignum-float-abs", `
[0, 5, -5, 2**70, -(2**70)].each { |x| p [x.zero?, x.positive?, x.negative?] }
p [(-0.0).abs, (-0.0).magnitude, -2.5.abs, (0.0/0.0).abs.nan?, -Float::INFINITY.abs]
`, `[true, false, false]
[false, true, false]
[false, false, true]
[false, true, false]
[false, false, true]
[0.0, 0.0, 2.5, true, -Infinity]
`},
	{"to-enum-keywords", `
def m(*a, k: 0)
  return to_enum(:m, *a, k: k) unless block_given?
  yield [a, k]
end
p m(1, k: 2).to_a
p enum_for(:m, k: 3).to_a
p to_enum(:m, 4).to_a
p to_enum(:m, {x: 1}).to_a
`, `[[[1], 2]]
[[[], 3]]
[[[4], 0]]
[[[{x: 1}], 0]]
`},
	{"positional-hash-not-keywords", `
def m(*a, **k) = [a, k]
def o(a, b = 1, **k) = [a, b, k]
def r(a, k: 0) = [a, k]
h = {y: 2}
p m({x: 1}), m(x: 1), m(h), m(**h), m(1, h), m(1, **h)
p o({x: 1}), o(1, {x: 1}), o(1, x: 1), o(1, 2, **h)
p r({x: 1}), r(1, k: 3)
p((r(1, {k: 3}) rescue $!.class))
def fw(*a, **k, &b) = m(*a, **k, &b)
p fw({x: 1}), fw(x: 1), fw(1, h)
`, `[[{x: 1}], {}]
[[], {x: 1}]
[[{y: 2}], {}]
[[], {y: 2}]
[[1, {y: 2}], {}]
[[1], {y: 2}]
[{x: 1}, 1, {}]
[1, {x: 1}, {}]
[1, 1, {x: 1}]
[1, 2, {y: 2}]
[{x: 1}, 0]
[1, 3]
ArgumentError
[[{x: 1}], {}]
[[], {x: 1}]
[[1, {y: 2}], {}]
`},
	{"require-to-path", `
o = Object.new
def o.to_path = "zz_no_such_feature_x"
def e; yield; rescue LoadError, TypeError => x; p [x.class, x.message]; end
e { require o }
e { load o }
e { require 1 }
`, `[LoadError, "cannot load such file -- zz_no_such_feature_x"]
[LoadError, "cannot load such file -- zz_no_such_feature_x"]
[TypeError, "no implicit conversion of Integer into String"]
`},
	{"positional-hash-through-new-send", `
class Rep
  def initialize(io = :out, options = {}) = (@a = [io, options])
  attr_reader :a
end
class Sub < Rep; end
class Sup < Rep
  def initialize(io, options = {}, **kw) = (super(io, options); @k = kw)
end
o = {io: :x}
p Rep.new(o[:io], o).a, Sub.new(nil, o).a, Rep.new(o).a, Sup.new(1, o).a
p Rep.send(:new, 1, o).a, Rep.method(:new).call(1, o).a, Rep.public_send(:new, o).a
def pi(options) = options
p send(:pi, o), __send__("pi", o)
`, `[:x, {io: :x}]
[nil, {io: :x}]
[{io: :x}, {}]
[1, {io: :x}]
[1, {io: :x}]
[1, {io: :x}]
[{io: :x}, {}]
{io: :x}
{io: :x}
`},
	{"thread-handle-interrupt", `
def e; yield; rescue ArgumentError, TypeError => x; p [x.class, x.message]; end
p Thread.handle_interrupt(Exception => :never) { 42 }
p Thread.handle_interrupt(RuntimeError => :on_blocking, Exception => :immediate) { |*a| a }
e { Thread.handle_interrupt(Exception => :never) }
e { Thread.handle_interrupt(Exception => :sometimes) { 1 } }
e { Thread.handle_interrupt(1) { 1 } }
e { Thread.handle_interrupt(1 => :never) { 1 } }
p Thread.pending_interrupt?, Thread.current.pending_interrupt?, Thread.pending_interrupt?(RuntimeError)
`, `42
[nil]
[ArgumentError, "block is needed."]
[ArgumentError, "unknown mask signature"]
[TypeError, "no implicit conversion of Integer into Hash"]
false
false
false
`},
	{"singleton-class-class-methods", `
class Base
  def self.hello(n) = "hello #{n} from #{self.inspect.start_with?('#<Class:#<') ? 'singleton' : name}"
end
Sub = Class.new(Base)
o = Sub.new
p o.singleton_class.hello(1)
p o.singleton_class.superclass == Sub
p o.singleton_class.respond_to?(:hello)
b = Base.new
p b.singleton_class.hello(2)
p o.singleton_class.singleton_class.superclass == Sub.singleton_class
module M; end
class A; include M; end
class B < A; end
p A.singleton_class.superclass, B.singleton_class.superclass, B.superclass, B.new.singleton_class.superclass, BasicObject.singleton_class.superclass, BasicObject.superclass
`, `"hello 1 from singleton"
true
true
"hello 2 from singleton"
true
#<Class:Object>
#<Class:A>
A
B
Class
nil
`},
	{"hash-key", `
h = {a: 1, b: 2, c: 1, d: 1.0}
p h.key(1), h.key(2), h.key(3), h.key(1.0), {x: nil}.key(nil), {}.key(1)
class HH < Hash; end
hh = HH.new; hh["s"] = :v
p hh.key(:v)
`, `:a
:b
nil
:a
:x
nil
"s"
`},
	{"redefined-nil-p-in-condition", `
class Q
  def initialize(v) = @v = v
  def nil? = @v.nil?
end
def chk(r) = r.nil? ? "IS NULL" : "= x"
p Q.new(nil).nil?, Q.new(1).nil?, chk(Q.new(nil)), chk(Q.new(2)), [Q.new(nil)].map(&:nil?), Q.new(nil).send(:nil?)
p [Q.new(nil), nil, 1].count(&:nil?)
def unl(r)
  unless r.nil? then "set" else "unset" end
end
def bare_if(r)
  x = 0
  if r.nil?
    x = 1
  end
  x
end
p unl(Q.new(nil)), unl(nil), bare_if(Q.new(nil)), bare_if(5), (Q.new(nil).nil? ? :y : :n), (nil.nil? ? :y : :n)
`, `true
false
"IS NULL"
"= x"
[true]
true
2
"unset"
"unset"
1
0
:y
:y
`},
	{"enumerator-block-self", `
class Foo
  def go; Enumerator.new { |y| y << self.class; y.yield name }.to_a; end
  def lz; Enumerator::Lazy.new([1, 2]) { |y, v| y << [v, self.class] }.to_a; end
  def name; "foo"; end
end
p Foo.new.go, Foo.new.lz
`, `[Foo, "foo"]
[[1, Foo], [2, Foo]]
`},
	{"block-given-in-returned-lambda", `
def wrap(&block)
  -> r do
    yield r if block_given?
  end
end
def wrap2
  proc { |r| yield r if block_given? }
end
def call_it(&b) = b.call(5)
p call_it(&wrap { |x| x * 2 }), wrap.call(1), call_it(&wrap2 { |x| x + 1 })
def run(&b) = [1, 2].map(&b)
p run(&wrap { |x| -x })
def deep(&block)
  l = -> r { [1].each { yield r } ; block_given? }
  l.call(3)
end
p deep { |v| p [:deep, v] }
`, `10
nil
6
[-1, -2]
[:deep, 3]
true
`},
	{"array-plus-to-ary", `
class A; def to_ary = [9]; end
class B
  def respond_to_missing?(m, p = false) = m == :to_ary || super
  def method_missing(m, *a) = m == :to_ary ? [8] : super
end
class C; def to_ary = 1; end
p [1] + A.new, [1] + B.new
p(([1] + Object.new rescue [$!.class, $!.message]), ([1] + C.new rescue [$!.class, $!.message]), ([1] + nil rescue [$!.class, $!.message]))
`, `[1, 9]
[1, 8]
[TypeError, "no implicit conversion of Object into Array"]
[TypeError, "can't convert C into Array (C#to_ary gives Integer)"]
[TypeError, "no implicit conversion of nil into Array"]
`},
	{"enumerator-next-size", `
e = [1, 2, 3].each
out = [e.next, e.peek, e.next, e.next]
out << (begin; e.next; rescue StopIteration => x; [x.class, x.message, x.result]; end)
out << e.rewind.next
g = Enumerator.new { |y| y << 1; y.yield 2, 3; :fin }
out << [g.next, g.next, (begin; g.next; rescue StopIteration => x; x.result; end)]
out << [[1, 2, 3].each.size, {a: 1}.each.size, (1..4).each.size, 5.times.size, [1, 2].map.size, [1, 2].each_with_index.size]
out << [Enumerator.new(7) { }.size, Enumerator.new(-> { 9 }) { }.size, Enumerator.new { }.size, Object.new.to_enum(:foo).size]
out << [1, 2].to_enum(:each) { 42 }.size
out << [[1, 2].each.with_index.to_a, loop { break :out }]
z = [4, 5].each
out << loop { out << z.next }
p out
`, `[1, 2, 2, 3, [StopIteration, "iteration reached an end", [1, 2, 3]], 1, [1, [2, 3], :fin], [3, 1, 4, 5, 2, 2], [7, 9, nil, nil], 42, [[[1, 0], [2, 1]], :out], 4, 5, [4, 5]]
`},
	{"string-subclass-to-str", `
class S < String
  def gsub(*args, &block) = to_str.gsub(*args, &block)
end
s = S.new("a\nb")
p [s.to_str.class, s.to_s.class, s.to_str.equal?(s), s.to_str == s, s.gsub("\n", "")]
x = "plain"
p [x.to_s.equal?(x), x.to_str.equal?(x)]
y = "sing"
def y.hi = 1
p [y.to_s.equal?(y), S.new("é".b).to_s.encoding == Encoding::BINARY, String.new("é".b).encoding == Encoding::BINARY]
`, `[String, String, false, true, "ab"]
[true, true]
[true, true, true]
`},
	{"string-bytesplice", `
out = []
s = +"hello world"; out << s.bytesplice(0, 5, "HEY").dup
s = +"hello"; out << s.bytesplice(1..2, "XYZ").dup
s = +"hello"; out << s.bytesplice(1, 2, "abcdef", 2, 3).dup
s = +"hello"; out << s.bytesplice(1...3, "abcdef", 0..1).dup
s = +"héllo"
out << (begin; s.bytesplice(2, 1, "x"); rescue IndexError => e; e.message; end)
out << s.bytesplice(1, 2, "e").dup
out << (begin; (+"abc").bytesplice(5, 1, "x"); rescue IndexError => e; e.message; end)
out << (begin; (+"abc").bytesplice(5..6, "x"); rescue RangeError => e; e.message; end)
out << (begin; (+"abc").bytesplice(0, -1, "x"); rescue IndexError => e; e.message; end)
out << (begin; (+"abc").bytesplice(0, 1, "x", 1); rescue ArgumentError => e; e.message; end)
out << (begin; "abc".freeze.bytesplice(0, 1, "x"); rescue FrozenError => e; e.class; end)
s = +"abc"; out << s.bytesplice(-1, 5, "Z").equal?(s) << s
b = "\xff\xfe".b; b.bytesplice(1, 1, "\x80".b); out << [b.getbyte(0), b.getbyte(1), b.bytesize]
p out
`, `["HEY world", "hXYZlo", "hcdelo", "hablo", "offset 2 does not land on character boundary", "hello", "index 5 out of string", "5..6 out of range", "negative length -1", "wrong number of arguments (given 4, expected 2, 3, or 5)", FrozenError, true, "abZ", [255, 128, 2]]
`},
	{"format-named-references", `
out = []
out << ("Dry %{name} x" % { name: 1 })
out << format("%<n>05d|%{name}|%<f>.2f|%%|%<s>-4s|", n: 3, name: "z", f: 1.5, s: "ab")
out << format("[%5{x}][%-5{x}]", x: "ab")
out << format("%{a}", Hash.new("dflt"))
out << format("%{a}%{a}", a: "100%")
out << (begin; format("%{nope}", a: 1); rescue KeyError => e; [e.class, e.message]; end)
out << format("%<a>s and %<b>p", a: :sym, b: "q")
out << ("plain %s" % "x")
p out
`, `["Dry 1 x", "00003|z|1.50|%|ab  |", "[   ab][ab   ]", "dflt", "100%100%", [KeyError, "key{nope} not found"], "sym and \"q\"", "plain x"]
`},
	// `private :m` of an inherited method stands for it (MRI's ZSUPER): the
	// super in its aliased body starts after its owner (ActiveSupport's
	// ERBUtil html_escape looped)
	{"visibility-zsuper", `
module Orig
  def esc(s) = "orig(#{s})"
  module_function :esc
end
module Ext
  def esc(s) = s.end_with?("!") ? s : super(s)
  alias unwrapped_esc esc
  def esc(s) = unwrapped_esc(s) + "!"
end
module ExtPriv
  include Ext
  private :unwrapped_esc, :esc
end
Orig.prepend ExtPriv
Orig.singleton_class.prepend Ext
p Orig.esc("a")
class C
  include Orig
  def t = esc("b")
end
p C.new.t
p Orig.singleton_class.ancestors.first(3)
p((C.new.esc("x") rescue $!.class))
class P
  private def sec = :s
  def via = sec
end
class Q < P
  public :sec
end
class R < P
  def sec = [:r, super]
end
class S < R
  public :sec
end
p Q.new.sec, (P.new.sec rescue $!.class), S.new.sec, (R.new.sec rescue $!.class), S.new.via
p Q.public_method_defined?(:sec), P.private_method_defined?(:sec)
`, `"orig(a)!"
"orig(b)!"
[Ext, #<Class:Orig>, Module]
NoMethodError
:s
NoMethodError
[:r, :s]
[:r, :s]
[:r, :s]
true
true
`},
	// a module included or prepended into a module reaches the classes that
	// already include it (MRI 3, mruby fix_include_module): lexxy prepends to
	// ActionText::TagHelper after the view classes include it
	{"include-prepend-propagates", `
module A
  def a = :a
end
class V
  include A
end
module P
  def pp = :p
  def a = [:p, super]
end
A.prepend(P)
p V.new.pp, V.new.a, V.ancestors.take_while { |m| m != Object }
module I
  def ii = :i
end
A.include(I)
p V.new.ii, V.ancestors.take_while { |m| m != Object }
module K
  include A
end
class W
  include K
end
module J
  def jj = :j
end
A.include(J)
module Q
  def a = [:q, super]
end
A.prepend(Q)
p W.new.jj, W.new.a, V.new.a
module A
  def later = :later
end
module J
  def later2 = :later2
end
p V.new.later, W.new.later2
`, `:p
[:p, :a]
[V, P, A]
:i
[V, P, A, I]
:j
[:q, [:p, :a]]
[:q, [:p, :a]]
:later
:later2
`},
	// pack/unpack M (quoted-printable), as the mail gem encodes headers
	{"pack-quoted-printable", `
p ["héllo = wörld\tx\n" * 3].pack("M"), ["a" * 80].pack("M"), ["x"].pack("M2"), ["abc"].pack("M0")
p ["trail \nx"].pack("M"), [12].pack("M"), ["a" * 10].pack("M5")
p "h=C3=A9llo=\n".unpack("M")[0].bytesize, "a=\r\nb=3".unpack("M"), "x=ZZy".unpack1("M"), "h=C3=A9".unpack1("M").encoding == Encoding::BINARY
`, `"h=C3=A9llo =3D w=C3=B6rld\tx\nh=C3=A9llo =3D w=C3=B6rld\tx\nh=C3=A9llo =3D w=C3=B6rld\tx\n"
"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa=\naaaaaaa=\n"
"x=\n"
"abc=\n"
"trail =\n\nx=\n"
"12=\n"
"aaaaaa=\naaaa=\n"
6
["ab=3"]
"x=ZZy"
true
`},
	// Rational#round/floor/ceil/truncate with digits and half: (ActiveSupport's
	// TimeWithZone#to_datetime rounds a Rational)
	{"rational-rounding", `
r = Rational(7, 2)
n = Rational(-7, 2)
p [r.round, n.round, r.round(half: :even), Rational(5, 2).round(half: :even), r.round(half: :down), n.round(half: :down)]
p [r.floor, n.floor, r.ceil, n.ceil, r.truncate, n.truncate]
x = Rational(12345, 1000)
p [x.round(2), x.floor(1), x.ceil(1), x.truncate(2), x.round(-1), Rational(155, 1).round(-1), x.round(0).class, x.round(1).class]
p [Rational(1, 3).round(3), Rational(-25, 10).round, (Rational(1, 2).round(half: :bad) rescue $!.message)]
p [Rational(5, 2).round(half: "even"), (Rational(1, 2).round(half: 3) rescue $!.message)]
`, `[4, -4, 4, 2, 3, -3]
[3, -4, 4, -3, 3, -3]
[(247/20), (123/10), (62/5), (617/50), 10, 160, Integer, Rational]
[(333/1000), -3, "invalid rounding mode: bad"]
[2, "invalid rounding mode: 3"]
`},
	// Proc#parameters of lambdas and procs, compiled ones included (Dentaku
	// counts a custom function's operands from them)
	{"proc-parameters", `
f = ->(value, decimals = 2) { value }
p f.arity, f.parameters
g = ->(a, *r, k:, o: 1, **kw, &b) { a }
p g.arity, g.parameters
h = proc { |x, y| x }
p h.arity, h.parameters, proc { |*| }.parameters, lambda { }.parameters
def m(&blk) = blk
p m { |q, (r, s), t = 1| }.parameters
`, `-2
[[:req, :value], [:opt, :decimals]]
-3
[[:req, :a], [:rest, :r], [:keyreq, :k], [:key, :o], [:keyrest, :kw], [:block, :b]]
2
[[:opt, :x], [:opt, :y]]
[[:rest, :*]]
[]
[[:opt, :q], [:opt], [:opt, :t]]
`},
	// Range#each over #succ values (simple_calendar's Date ranges)
	{"range-each-succ", `
class Day
  include Comparable
  attr_reader :n
  def initialize(n) = @n = n
  def succ = Day.new(n + 1)
  def <=>(o) = n <=> o.n
  def inspect = "D#{n}"
end
p (Day.new(1)..Day.new(3)).to_a, (Day.new(1)...Day.new(3)).map(&:n), (Day.new(3)..Day.new(1)).to_a
p (Day.new(1)..Day.new(3)).each.first(2), (Day.new(1)..).first(3)
p (1..3.5).to_a, (1...3.0).to_a
out = []
(Day.new(1)..Day.new(9)).each { |d| out << d.n; break if d.n == 2 }
p out
p (begin; (1.5..3).each { }; rescue TypeError => e; e.message; end)
p (1..10).first(3), (1...3).first(5), (1..).first(2), (1..10).last(3), (1...10).last(2), ("a".."e").first(2), ("a".."e").last(2)
p (Day.new(1)..Day.new(5)).last(2), (1..3).first(0), (begin; (1..3).first(-1); rescue ArgumentError => e; e.message; end)
p (begin; (..3).first; rescue RangeError => e; e.message; end), (begin; (1..).last(2); rescue RangeError => e; e.message; end)
`, `[D1, D2, D3]
[1, 2]
[]
[D1, D2]
[D1, D2, D3]
[1, 2, 3]
[1, 2]
[1, 2]
"can't iterate from Float"
[1, 2, 3]
[1, 2]
[1, 2]
[8, 9, 10]
[8, 9]
["a", "b"]
["d", "e"]
[D4, D5]
[]
"negative array size (or size too big)"
"cannot get the first element of beginless range"
"cannot get the last element of endless range"
`},
	// String.new: binary without a string, encoding: and capacity: (rack's
	// multipart buffers)
	{"string-new-encoding", `
e = ->(s) { s.encoding.to_s }
p e[String.new], e[String.new("x")], e[String.new(capacity: 10)], e[String.new("x", encoding: "BINARY")], e[String.new(encoding: "UTF-8")], e[Class.new(String).new]
p String.new("abc", capacity: 100), (String.new(foo: 1) rescue $!.message), e["é".b.then { |b| String.new(b) }]
`, `"ASCII-8BIT"
"UTF-8"
"ASCII-8BIT"
"ASCII-8BIT"
"UTF-8"
"ASCII-8BIT"
"abc"
"unknown keyword: :foo"
"ASCII-8BIT"
`},
	// Random is MRI's Mersenne Twister: seeds (a leading-zero guard word
	// dropped), Integer/Float/Range/Bignum limits, inclusive Float ranges,
	// Kernel#rand's conversions, and Array#shuffle/#sample's draws with
	// random:, so a seeded sequence (Minitest's --seed test order) is MRI's
	{"random-mt", `
srand(1234); p [rand(100), rand, [1,2,3,4,5,6,7,8].shuffle, rand(2**70)]
r = Random.new(1234); p [r.rand(100), r.rand, (1..8).to_a.shuffle(random: Random.new(1234)), [1,2,3,4,5].sample(random: Random.new(5))]
p Random.new(1234).bytes(4).unpack1("H*"), Random.new(2**40+3).rand(1000)
p [2**32+5, 2**32, 2**64+1, -7, 0, 2**127+9, -(2**40), 2**64-1].map { |s| Random.new(s).rand(1_000_000) }
p Random.new(3).bytes(5).unpack1("H*"), Random.new(9).rand(2**70), Random.new(9).rand(1.5), Random.new(9).rand(2..9), Random.new(9).rand(1.0..2.0), Random.new(9).rand(1.0...2.0), Random.new(4).rand(2**64..2**65)
srand(5); p [1,2,3,4,5,6].sample, [1,2,3,4,5,6].sample(2), [1,2,3,4,5,6].sample(3), (1..24).to_a.sample(5), (1..30).to_a.sample(20).first(3), (1..3000).to_a.sample(7), (1..3000).to_a.sample(11).first(3), [1,2].sample(random: Random.new(1))
srand(7); p rand(1.5), rand(-5), rand(0), rand(3..3), rand(3...3), rand(2.5..3.5), Random.rand(10), Random.rand(1.5), Random.seed == srand(9), Random.seed
p((Random.rand(0) rescue [$!.class, $!.message]), (Random.new.rand(-1) rescue $!.message), (Random.rand(1..0) rescue $!.message), (rand(1..) rescue $!.class), (Random.rand("x") rescue $!.class))
r = Random.new(42); r.rand; d = r.dup; p d.rand == r.rand, Random.new(5) == Random.new(5), Random.new(5) == Random.new(6), Random.new(42).seed, Random.random_number(10).class, Random.new(1).random_number(0).class
a = (1..10).to_a; srand(3); a.shuffle!; p a, a.shuffle(random: Object.new.tap { |o| def o.rand(n) = 0 })
p Random.new_seed.class, Random.new_seed > 2**64, Random.urandom(3).bytesize, Random.bytes(2).encoding
`, `[47, 0.49766366647264926, [8, 3, 4, 2, 1, 7, 5, 6], 761416372467482632222]
[47, 0.49766366647264926, [3, 2, 7, 1, 5, 6, 4, 8], 4]
"2f6b0731"
974
[425029, 788429, 373237, 585903, 985772, 713653, 531841, 417406]
"6a17018d98"
1150421251846460594814
0.015561230828549932
8
1.0103741582400307
1.0103741538856998
35060277558149343671
4
[6, 1]
[2, 1, 3]
[8, 18, 19, 9, 15]
[16, 19, 24]
[975, 2055, 2819, 2002, 901, 2729, 1718]
[2588, 2849, 773]
2
0
4
0.7799187922401146
3
nil
2.938409225078817
7
0.6833773699923178
true
9
[ArgumentError, "invalid argument - 0"]
"invalid argument - -1"
"invalid argument - 1..0"
Errno::EDOM
TypeError
true
true
false
42
Integer
Float
[6, 5, 2, 3, 10, 7, 8, 1, 4, 9]
[5, 2, 3, 10, 7, 8, 1, 4, 9, 6]
Integer
true
3
#<Encoding:BINARY (ASCII-8BIT)>
`},
	// Exception#backtrace_locations: the raised backtrace as Locations
	// (Rails' error page and log read the application trace from it), nil
	// for one not raised or raised with a given backtrace, kept by
	// set_backtrace; ErrorHighlight.spot (Rails' Location#spot) answers nil
	{"backtrace-locations", `
def foo = raise("x")
e = begin; foo; rescue => e; e; end
l = e.backtrace_locations
p l.class, l.size == e.backtrace.size, l.map(&:to_s) == e.backtrace, l[0].lineno, l[0].base_label, e.backtrace[0].start_with?(l[0].path + ":2:")
p l.equal?(e.backtrace_locations), l[0].class
p RuntimeError.new.backtrace_locations
e2 = RuntimeError.new; e2.set_backtrace(["a:1"]); p e2.backtrace_locations
e3 = begin; raise "y"; rescue => x; x.set_backtrace(["b:2"]); x; end
p e3.backtrace_locations.map(&:lineno), e3.backtrace
e4 = begin; raise RuntimeError, "z", ["c:3"]; rescue => x; x; end
p e4.backtrace_locations, e4.backtrace
p ErrorHighlight.spot(e3, backtrace_location: e.backtrace_locations[0]).class
p((ErrorHighlight.spot(1) rescue $!.class))
`, `Array
true
true
2
"foo"
true
true
Thread::Backtrace::Location
nil
nil
[9]
["b:2"]
nil
["c:3"]
NilClass
TypeError
`},
	// Exception#cause: $! at raise, cause: (rack re-raises a form error with
	// it), circular causes, and hidden from instance_variables
	{"raise-cause", `
x = begin; begin; raise "a"; rescue; raise "b"; end; rescue => e; e; end
p x.instance_variables, x.cause&.message
z = begin; raise x; rescue => e; e; end
p z.cause.message
w = begin; begin; raise "q"; rescue; raise x; end; rescue => e; e; end
p w.cause.message
v = begin; begin; raise "q"; rescue; raise "c", cause: nil; end; rescue => e; e; end
p v.cause
t = begin; raise TypeError, "m", cause: x; rescue => e; e; end
p [t.class, t.message, t.cause.message]
u = begin; raise ArgumentError.new("n"), cause: x; rescue => e; e; end
p [u.message, u.cause.message]
p((begin; raise(cause: x); rescue ArgumentError => e; e.message; end))
a = RuntimeError.new("A"); b = RuntimeError.new("B")
p((begin; begin; raise a, cause: b; rescue => e; raise b, cause: a; end; rescue => f; [f.class, f.message]; end))
p((begin; raise "s"; rescue => e; e.cause; end))
`, `[]
"a"
"a"
"a"
nil
[TypeError, "m", "b"]
["n", "b"]
"only cause is given with no arguments"
[ArgumentError, "circular causes"]
nil
`},
	// Struct's methods live on Struct, so a superclass of the struct class
	// overrides them (Faraday::Options#[] memoizes defaults); the rest of Struct
	{"struct-methods", `
class Opts < Struct
  def [](key)
    v = super
    v.nil? ? (self[key] = "memo-#{key}") : v
  end
end
O = Opts.new(:a, :b) do
  def a = self[:a]
end
o = O.new
p o.a, o[:b], o.b, o.to_a, O.instance_method(:[]).owner, Struct.instance_method(:[]).owner
P = Struct.new(:x, :y)
pt = P.new(1, [2, {k: 3}])
p pt, pt.to_h, pt.to_h { |k, v| [k.to_s, v] }, pt.members, P.members, pt.size, pt.values, pt.values_at(1, 0)
p pt == P.new(1, [2, {k: 3}]), pt.eql?(P.new(1, [2, {k: 3}])), pt.hash == P.new(1, [2, {k: 3}]).hash, pt.dig(:y, 1, :k)
p pt[-1], pt["x"], (pt[:z] rescue [$!.class, $!.message]), (pt[5] rescue [$!.class, $!.message]), (begin; pt[:z] = 1; rescue NameError => e; e.class; end)
r = []; pt.each_pair { |k, v| r << k }; p r, pt.each.to_a.size
case pt
in [a, b] then p [:arr, a]
end
p pt.deconstruct_keys([:x]), pt.deconstruct_keys(nil)
K = Struct.new(:m, keyword_init: true); p K.new(m: 1), K.keyword_init?
p Struct.new(:q).new(1).inspect
`, `"memo-a"
"memo-b"
"memo-b"
["memo-a", "memo-b"]
Opts
Struct
#<struct P x=1, y=[2, {k: 3}]>
{x: 1, y: [2, {k: 3}]}
{"x" => 1, "y" => [2, {k: 3}]}
[:x, :y]
[:x, :y]
2
[1, [2, {k: 3}]]
[[2, {k: 3}], 1]
true
true
true
3
[2, {k: 3}]
1
[NameError, "no member 'z' in struct"]
[IndexError, "offset 5 too large for struct(size:2)"]
NameError
[:x, :y]
2
[:arr, 1]
{x: 1}
{x: 1, y: [2, {k: 3}]}
#<struct K m=1>
true
"#<struct q=1>"
`},
	// character indexing of a broken UTF-8 string (an invalid byte is one
	// character, kept) and of a binary one (bytes): rubyzip finds the EOCD so
	{"string-broken-utf8-index", `
class String; def bytes = (0...bytesize).map { |i| getbyte(i) }; end unless "".respond_to?(:bytes)
x = "PK\x05\x06\x00\x93\x00\x80\x00é!"
p x.bytesize, x.size, x.slice(0..-1).bytesize, x[2..].bytesize, x[5, 3].bytes, x[-2..].bytes
p x.index("\x00", 5), x.rindex("\x00"), x.index("é"), x.rindex("PK"), x.reverse.bytes
b = x.b
p b.rindex("\x00"), b.index("\xC3".b), b.reverse.bytesize, b[9, 2].bytes
y = x.dup; y[5] = "Z"; p y.bytes
y = x.dup; y[9..9] = "e"; p y.bytes
z = b.dup; z[9] = "\x01"; p z.bytes, z.bytesize
w = "héllo wörld"; w[1, 4] = "ELL"; p w, w.index("w"), w.rindex("l"), w[-3..], w.reverse
`, `12
11
12
10
[147, 0, 128]
[195, 169, 33]
6
8
9
0
[33, 195, 169, 0, 128, 0, 147, 0, 6, 5, 75, 80]
8
9
12
[195, 169]
[80, 75, 5, 6, 0, 90, 0, 128, 0, 195, 169, 33]
[80, 75, 5, 6, 0, 147, 0, 128, 0, 101, 33]
[80, 75, 5, 6, 0, 147, 0, 128, 0, 1, 169, 33]
12
"hELL wörld"
5
8
"rld"
"dlröw LLEh"
`},
	// Single-byte encodings (Windows-1250 bank exports): force_encoding, encode with invalid:/undef:/replace:/fallback:, result encodings of + * <<
	{"string-single-byte", `
s = "\x9A\xE8\x9E \x81x".b.force_encoding("Windows-1250")
p [s.encoding.to_s, s.valid_encoding?, s.size, s[0].encoding.to_s]
p s.encode("UTF-8", invalid: :replace, undef: :replace, replace: "")
p s.encode("UTF-8", undef: :replace)
p((s.encode("UTF-8") rescue [$!.class, $!.message]))
p "šč ž€".encode("Windows-1250").bytes
p(("aЖ".encode("Windows-1250") rescue [$!.class, $!.message]))
p ["aЖ".encode("Windows-1250", undef: :replace).bytes, "aЖ".encode("Windows-1250", fallback: { "Ж" => "Z" })]
p ["a\xFFb".encode("UTF-8", invalid: :replace, replace: "?"), "\x8A".b.encode("UTF-8", "Windows-1250"), "\xE9".b.encode("ISO-8859-2", "ISO-8859-1").bytes]
p [Encoding::UTF_8.inspect, Encoding::BINARY.inspect, Encoding::Windows_1250.inspect, Encoding.find("cp1250").to_s, Encoding::CP1250 == Encoding::Windows_1250]
p [("é".encode("Windows-1250") + "a").encoding.to_s, ("a".b + "b".b).encoding.to_s, ("x" + "\xff".b).encoding.to_s, ("abc" << "x".b).encoding.to_s, ("abc" << "\xff".b).encoding.to_s, ("é".b * 2).encoding.to_s]
`, `["Windows-1250", true, 6, "Windows-1250"]
"ščž x"
"ščž �x"
[Encoding::UndefinedConversionError, "\"\\x81\" from WINDOWS-1250 to UTF-8"]
[154, 232, 32, 158, 128]
[Encoding::UndefinedConversionError, "U+0416 from UTF-8 to WINDOWS-1250"]
[[97, 63], "aZ"]
["a?b", "Š", [233]]
["#<Encoding:UTF-8>", "#<Encoding:BINARY (ASCII-8BIT)>", "#<Encoding:Windows-1250>", "Windows-1250", true]
["Windows-1250", "ASCII-8BIT", "ASCII-8BIT", "UTF-8", "ASCII-8BIT", "ASCII-8BIT"]
`},
	// String methods the port lacked, and to_i with a base, prefixes and Bignums
	{"string-extra-methods", `
p ["aé".bytes, "aé".b.bytes, "aé".codepoints, "héllo".each_codepoint.to_a]
x = []; r = "ab".bytes { |c| x << c }; p [x, r]
s = "abc".dup; s.clear; p [s, s.size]
s = "abcd".dup; s.insert(0, "X"); s.insert(-1, "Y"); s.insert(-3, "é"); s.insert(2, "_"); p s
p(("ab".dup.insert(5, "x") rescue [$!.class, $!.message]))
p ["éa".chr, "".chr, "777".oct, "0x1f".oct, "-0b101".oct, "0o17".oct, "0d19".oct, "12_3".oct, "89".oct, " -17".oct]
s = "ab\r\n".dup; p [s.chop!, (+"é").chop!, "".dup.chop!]
p ["héllo".dup.reverse!, "abc".sum, "abc".sum(4), "abc".dedup.frozen?]
s = "ab".dup; s.append_as_bytes("é", 0x41, 256 + 66); p [s.bytes, s.encoding.to_s]
p ["aaabbbccc".tr_s("ab", "xy"), "hello".tr_s("el", "*"), "hello".tr_s("^l", "*")]
p "éx🇷🇸👨‍👩‍👧\r\nk".grapheme_clusters
p ["é".unicode_normalize, "é".unicode_normalize(:nfd).codepoints, "ﬁ".unicode_normalize(:nfkc), "é".unicode_normalized?, "é".unicode_normalized?]
p [("a".b.unicode_normalize rescue $!.message), ("a".unicode_normalize(:x) rescue $!.message)]
p ["0x1A".to_i(0), "1A".to_i(16), "0b11".to_i(16), "z".to_i(36), "1__2".to_i, "_12".to_i, "99999999999999999999".to_i, "-0x10".to_i(16), "017".to_i(0), "0_8".to_i(0), "4611686018427387904".to_i, ("1".to_i(1) rescue $!.message)]
`, `[[97, 195, 169], [97, 195, 169], [97, 233], [104, 233, 108, 108, 111]]
[[97, 98], "ab"]
["", 0]
"Xa_bcédY"
[IndexError, "index 5 out of string"]
["é", "", 511, 31, -5, 15, 19, 83, 0, -15]
["ab", "", nil]
["olléh", 294, 6, true]
[[97, 98, 195, 169, 65, 66], "UTF-8"]
["xyccc", "h*o", "*ll*"]
["é", "x", "🇷🇸", "👨‍👩‍👧", "\r\n", "k"]
["é", [101, 769], "fi", true, false]
["Unicode Normalization not appropriate for ASCII-8BIT", "Invalid normalization form x."]
[26, 26, 2833, 35, 1, 0, 99999999999999999999, -16, 15, 0, 4611686018427387904, "invalid radix 1"]
`},
	// Enumerator::Lazy#compact (Ferrum's browser binary lookup) and #tap_each
	{"lazy-compact-tap-each", `
p [1, nil, 2].lazy.compact.to_a, [1, nil].lazy.compact.class
x = []
p [1, 2].lazy.tap_each { |v| x << v }.map { _1 * 2 }.to_a, x
p [nil, 3, nil, 4].lazy.compact.first(1)
`, `[1, 2]
Enumerator::Lazy
[2, 4]
[1, 2]
[3]
`},
	{"object-id-stable", `
o = Object.new
a = o.object_id
100000.times { Object.new }
GC.start
p a == o.object_id
`, `true
`},
	{"string-each-char-enum", `
p "ab".each_char.class
p "ab".each_char.inject(0) { |v, c| v + c.ord }
`, `Enumerator
195
`},
	{"enum-chain", `
e = [1, 2].chain([3], 4..5)
p e.class, e.to_a, e.size, e.inspect
p e.map { |x| x * 2 }, e.chunk_while { |a, b| b == a + 1 }.to_a
p ([1].each + [2]).to_a, ([1].each + [2]).class
p [[1, 2]].chain([[3, 4]]).map { |a, b| b }
p [1].chain.to_a, [].chain([]).size
p [1].chain([2].each_slice(1)).to_a
`, `Enumerator::Chain
[1, 2, 3, 4, 5]
5
"#<Enumerator::Chain: [[1, 2], [3], 4..5]>"
[2, 4, 6, 8, 10]
[[1, 2, 3, 4, 5]]
[1, 2]
Enumerator::Chain
[2, 4]
[1]
0
[1, [2]]
`},
	{"enum-chunk", `
a = [1, 2, 4, 9, 10, 11, 12, 15, 16, 19, 20, 21]
p a.chunk_while { |i, j| i + 1 == j }.to_a
p a.slice_when { |i, j| i + 1 != j }.to_a
p [3, 1, 4, 1, 5, 9, 2, 6].chunk(&:odd?).to_a
p [1, 2, nil, 3, :x].chunk { |x| x.nil? ? nil : (x == :x ? :_alone : true) }.to_a
p %w[a b # c d # e].slice_before("#").to_a, %w[a b # c].slice_after("#").to_a
p [1, 6, 2, 8].slice_before(&:even?).to_a, [1, 6, 2, 8].slice_after(&:even?).to_a
p (1..10).chunk_while { |a, b| b == a + 1 }.first(1), [].chunk_while { true }.to_a
p [1, 2].each_slice(1).chunk_while { |a, b| a == b }.map { |x| x }
p((([1].chunk { :_x }.to_a) rescue [$!.class, $!.message]))
p(([1].chunk_while rescue [$!.class, $!.message]))
p [1].chunk.class
`, `[[1, 2], [4], [9, 10, 11, 12], [15, 16], [19, 20, 21]]
[[1, 2], [4], [9, 10, 11, 12], [15, 16], [19, 20, 21]]
[[true, [3, 1]], [false, [4]], [true, [1, 5, 9]], [false, [2, 6]]]
[[true, [1, 2]], [true, [3]], [:_alone, [:x]]]
[["a", "b"], ["#", "c", "d"], ["#", "e"]]
[["a", "b", "#"], ["c"]]
[[1], [6], [2], [8]]
[[1, 6], [2], [8]]
[[1, 2, 3, 4, 5, 6, 7, 8, 9, 10]]
[]
[[[1]], [[2]]]
[RuntimeError, "symbols beginning with an underscore are reserved"]
[ArgumentError, "tried to create Proc object without a block"]
Enumerator
`},
	{"range-size", `
p((1..4).size, (1...4).size, (1..).size, (3..1).size, (1..3.5).size, (1...3.0).size, (1...3.5).size, (1..Float::INFINITY).size)
p((0..2**70).size, (1..3r).size, (1...0.5).size, (-2**70..3).size, (1..0.99999999999999999).size)
[("a".."c"), (1.5..3), (nil..3), (o = Object.new; o..o)].each { |r| begin; p r.size; rescue => e; p [e.class, e.message]; end }
`, `4
3
Infinity
0
3
2
3
Infinity
1180591620717411303425
3
0
1180591620717411303428
1
nil
[TypeError, "can't iterate from Float"]
[TypeError, "can't iterate from NilClass"]
[TypeError, "can't iterate from Object"]
`},
	{"struct-keyword-init", `
E = Struct.new(:id, :name, :rules, keyword_init: true)
e = E.new(id: "rs", name: "N", rules: [{ code: "P", rate: 1.0 }])
p e.id, e.name, e.rules.size, e.to_a.size, E.members, E.keyword_init?
p E.new(id: 1).to_a
p((E.new(1) rescue [$!.class, $!.message]))
p((E.new(id: 1, zz: 2, yy: 3) rescue [$!.class, $!.message]))
F = Struct.new(:a, :b)
p F.keyword_init?, F.new(a: 1, b: 2).to_a, F.new(1, 2).to_a, F.new({ a: 1 }).to_a
p((F.new(a: 1, c: 2) rescue [$!.class, $!.message]))
G = Struct.new(:a, :b, keyword_init: false)
p G.keyword_init?, G.new(a: 1, b: 2).to_a
H = Struct.new(:x) do
  def double = x * 2
end
p H.new(4).double
p((Struct.new(:a, zz: 1) rescue [$!.class, $!.message]))
p e.inspect.start_with?('#<struct E id="rs", name="N", rules=['), F.new(1, "x").to_s, Struct.new(:q).new(2).inspect
`, `"rs"
"N"
1
3
[:id, :name, :rules]
true
[1, nil, nil]
[ArgumentError, "wrong number of arguments (given 1, expected 0)"]
[ArgumentError, "unknown keywords: zz, yy"]
nil
[1, 2]
[1, 2]
[{a: 1}, nil]
[ArgumentError, "unknown keywords: c"]
false
[{a: 1, b: 2}, nil]
8
[ArgumentError, "unknown keyword: :zz"]
true
"#<struct F a=1, b=\"x\">"
"#<struct q=2>"
`},
	{"system-call-error", `
p Errno::ENOENT::Errno, Errno::ENOENT.new.message, Errno::ENOENT.new("x").errno
p Errno::ENOENT.new("x", "y").message, Errno::EACCES.new("f").message
e = SystemCallError.new("zz", 2)
p e.class, e.message, e.errno
p SystemCallError.new("zz").message, SystemCallError.new("zz").errno
p SystemCallError.new(nil, 2).message, SystemCallError.new(2).class
p SystemCallError.new("m", 2, "open").message
p Errno::EWOULDBLOCK.equal?(Errno::EAGAIN)
p SystemCallError === Errno::ENOENT.new, Errno::ENOENT === SystemCallError.new("q", 2), Errno::EACCES === Errno::ENOENT.new
p((SystemCallError.new rescue $!.message))
p((Errno::ENOENT.new(1, 2, 3) rescue $!.message))
begin
  raise Errno::ENOENT, "path"
rescue SystemCallError => ex
  p [ex.class, ex.message, ex.errno]
end
`, `2
"No such file or directory"
2
"No such file or directory @ y - x"
"Permission denied - f"
Errno::ENOENT
"No such file or directory - zz"
2
"unknown error - zz"
nil
"No such file or directory"
Errno::ENOENT
"No such file or directory @ open - m"
true
true
true
false
"wrong number of arguments (given 0, expected 1..3)"
"wrong number of arguments (given 3, expected 0..2)"
[Errno::ENOENT, "No such file or directory - path", 2]
`},
	{"numeric-eq-coerce", `
class Num
  attr_reader :v
  def initialize(v) = @v = v
  def ==(o) = o.is_a?(Num) ? v == o.v : v == o
  def coerce(o) = [Num.new(o), self]
  def <=>(o) = v <=> (o.is_a?(Num) ? o.v : o)
  include Comparable
end
n = Num.new(10)
p 10 == n, 10.0 == n, 11 == n, (2**70) == Num.new(2**70)
p 5 < n, 5.0 < n, 20 > n, 10 <= n, 10.0 >= n, 5 <=> n, 5.0 <=> n
p((5 < Object.new rescue [$!.class, $!.message]))
p((5.0 < Object.new rescue [$!.class, $!.message]))
p 10.eql?(n), 10.equal?(n)
class Bad; def coerce(o) = raise(TypeError, "nope"); end
class Nilc; def coerce(o) = nil; end
class Odd; def coerce(o) = [Odd.new, self]; def <(o) = nil; def <=>(o) = nil; end
[Bad.new, Nilc.new, Odd.new, 1r, true, nil, :s].each do |y|
  r = [5, 5.0].map { |x| begin; (x < y).inspect; rescue => e; "#{e.class}: #{e.message}"; end }
  c = [5, 5.0].map { |x| begin; (x <=> y).inspect; rescue => e; "#{e.class}: #{e.message}"; end }
  p [y.class, r, c]
end
`, `true
true
false
true
true
true
true
true
true
-1
-1
[ArgumentError, "comparison of Integer with Object failed: coercion was not possible"]
[ArgumentError, "comparison of Float with Object failed: coercion was not possible"]
false
false
[Bad, ["TypeError: nope", "TypeError: nope"], ["TypeError: nope", "TypeError: nope"]]
[Nilc, ["ArgumentError: comparison of Integer with Nilc failed: coercion was not possible", "ArgumentError: comparison of Float with Nilc failed: coercion was not possible"], ["nil", "nil"]]
[Odd, ["ArgumentError: comparison of Integer with Odd failed: comparator returned nil", "ArgumentError: comparison of Float with Odd failed: comparator returned nil"], ["nil", "nil"]]
[Rational, ["false", "false"], ["1", "1"]]
[TrueClass, ["ArgumentError: comparison of Integer with true failed: coercion was not possible", "ArgumentError: comparison of Float with true failed: coercion was not possible"], ["nil", "nil"]]
[NilClass, ["ArgumentError: comparison of Integer with nil failed: coercion was not possible", "ArgumentError: comparison of Float with nil failed: coercion was not possible"], ["nil", "nil"]]
[Symbol, ["ArgumentError: comparison of Integer with :s failed: coercion was not possible", "ArgumentError: comparison of Float with :s failed: coercion was not possible"], ["nil", "nil"]]
`},
	{"kernel-lambda-return", `
module LC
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
`, `nil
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
	// block_given? in a block kept for later, run as Rails runs callbacks: it
	// asks about the method the block is written in, which has returned
	{"block-given-instance-exec", `
def keep(*, &b) = b
def m(x = 1, **o, &b) = keep(o) { block_given? }
def y = keep { [block_given?, yield] }
def n(&b) = keep { [1].map { block_given? }.first }
def live(&b) = instance_exec(1) { [block_given?, [1].map { block_given? }.first] }
p instance_exec(&m {}), instance_exec(1, &m {}), instance_exec(&m), instance_eval(&m {})
p instance_exec(&y { 2 }), instance_exec(&n {}), instance_exec(&n), live {}, live
p String.class_eval(&m {}), String.class_exec(1, &m), instance_exec { block_given? }
class Q; p block_given?, [1].map { block_given? }; end
`, "true\ntrue\nfalse\ntrue\n[true, 2]\ntrue\nfalse\n[true, true]\n[false, false]\ntrue\nfalse\nfalse\nfalse\n[false]\n"},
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
	// String#== with a non-String asks an object with to_str (its ==, the
	// argument first), String#<=> compares with to_str or inverts o <=> s
	// (ActionController: media_type != Mime::Type)
	{"string-eq-to-str", `
class T; def to_str = "x"; def ==(o) = (o == "x"); end
class U; def ==(o) = true; end
class V; def <=>(o) = 1; end
p "x" == T.new, "x" != T.new, "y" == T.new, "x" == U.new, "x".eql?(T.new)
p ("x" <=> T.new), ("y" <=> T.new), ("x" <=> V.new), ("x" <=> 1)
p ["a", "x"].include?(T.new), ["x"].index(T.new)
`, "true\nfalse\nfalse\nfalse\nfalse\n0\n1\n-1\nnil\ntrue\n0\n"},
	// ActiveJob's chain: perform_now(...) -> ruby2_keywords
	// job_or_instantiate(*args) -> new(*args) -> ruby2_keywords
	// initialize(*arguments); perform(*@arguments) passes the flagged Hash
	// as keywords
	{"ruby2-keywords-chain", `
class J
  def self.perform_now(...) = job_or_instantiate(...).perform_now
  def self.job_or_instantiate(*args, &_) = args.first.is_a?(self) ? args.first : new(*args)
  class << self; ruby2_keywords(:job_or_instantiate); end
  def initialize(*arguments); @arguments = arguments; end
  ruby2_keywords(:initialize)
  def perform_now = perform(*@arguments)
  def perform(a:, b: 2) = [a, b]
end
p Hash.ruby2_keywords_hash?(J.new(a: 1).instance_variable_get(:@arguments).last)
p J.new(a: 1).perform_now
p J.perform_now(a: 1, b: 3)
`, "true\n[1, 2]\n[1, 3]\n"},
	// a define_method body marked ruby2_keywords (Capybara::DSL's
	// delegators): keywords splatted on stay keywords
	{"ruby2-keywords-define-method", `
class Node
  def all(*args, wait: 1, **opts) = [args, wait, opts]
end
class Sess
  def initialize = @n = Node.new
  [:all].each do |m|
    define_method(m) { |*args, &b| @n.send(m, *args, &b) }
    ruby2_keywords m
  end
end
module DSL
  [:all].each do |m|
    define_method(m) { |*args, &b| Sess.new.send(m, *args, &b) }
    ruby2_keywords m
  end
end
class Object; include DSL; end
o = {visible: true}
p all(:x, **o, connected: false, wait: 0)
p all(:y)
`, "[[:x], 0, {visible: true, connected: false}]\n[[:y], 1, {}]\n"},
	// Capybara 3.40's delegators: def all(...) = page.method("all").call(...)
	// and def all(...) = current_scope.all(...): the keywords stay keywords
	{"forward-method-call-keywords", `
class Node
  def all(*args, wait: 1, **opts) = [args, wait, opts]
end
class Sess
  def initialize = @n = Node.new
  def cur = @n
  def all(...)
    @t = true
    cur.all(...)
  end
end
class Tst
  def page = Sess.new
  def all(...)
    page.method("all").call(...)
  end
  def go(**o) = all(:x, **o, connected: false, wait: 0)
end
p Tst.new.go(visible: true)
p Tst.new.all(:y)
p Sess.new.method(:all).call(:z, wait: 5)
n = Node.new
p Node.instance_method(:all).bind_call(n, :q, wait: 7), n.method(:all).to_proc.call(:t, wait: 6)
p n.method(:all).call(*[:r, Hash.ruby2_keywords_hash({wait: 8})]), n.method(:all)[:u, wait: 4]
# keywords only, into an optional positional and **options (click_link)
class Node; def click_link(locator = nil, **options) = [locator, options]; end
class Sess; def click_link(...) = cur.click_link(...); end
class Tst; def click_link(...) = page.method("click_link").call(...); end
p Tst.new.click_link(href: "/x"), Tst.new.click_link("L", href: "/x"), Tst.new.click_link
`, "[[:x], 0, {visible: true, connected: false}]\n[[:y], 1, {}]\n[[:z], 5, {}]\n[[:q], 7, {}]\n[[:t], 6, {}]\n[[:r], 8, {}]\n[[:u], 4, {}]\n[nil, {href: \"/x\"}]\n[\"L\", {href: \"/x\"}]\n[nil, {}]\n"},
	// $! is restored when a rescue clause ends: an exception raised later
	// does not get the handled one as its cause (each Puma request's
	// RoutingError chained onto the previous one)
	{"errinfo-restored", `
def handled
  begin
    raise "a"
  rescue => e
    e.message
  end
end
handled
p $!
def later = (raise "b" rescue $!)
p later.cause
x = [1].map { begin; raise "c"; rescue; 1; end }
p $!, (raise "d" rescue $!).cause
begin
  raise "outer"
rescue
  begin; raise "inner"; rescue; end
  p $!.message
end
p $!
`, "nil\nnil\nnil\nnil\n\"outer\"\nnil\n"},
	// a fiber resumed later does not trim the resumer's GC arena: each
	// fiber has its own (a compiled method's string, rooted only there,
	// was freed when a fiber suspended in a bytecode iterator resumed)
	{"fiber-own-arena", `
f = Fiber.new do
  (1..1000).to_a.chunk_while { |a, b| Fiber.yield(Array.new(100) { |i| i.to_s }); true }.to_a
end
f.resume
def junk = 20000.times { "junk" * 2 }
def use(f)
  s = "keep" * 3
  f.resume
  f.resume
  GC.start
  junk
  s + "!"
end
p use(f), use(f)
`, "\"keepkeepkeep!\"\n\"keepkeepkeep!\"\n"},
	// $! belongs to the thread (and fiber): another thread's rescue does
	// not set it, nor become the cause of an exception raised here
	{"errinfo-per-thread", `
q = Queue.new
t = Thread.new do
  begin
    raise "in thread"
  rescue
    q << 1
    sleep 0.05
    $!.message
  end
end
q.pop
p $!
p((raise "main" rescue $!).cause)
p t.value
f = Fiber.new { begin; raise "f"; rescue; Fiber.yield $!.message; end; $!.message rescue :none }
p f.resume, $!
`, "nil\nnil\n\"in thread\"\n\"f\"\nnil\n"},
	// an exception's cause is set at its first raise, nil included: raising
	// it again in another's rescue makes no cycle (Rails' ExceptionWrapper
	// walks the causes)
	{"raise-cause-once", `
def chain(e) = (n = 0; c = e; (n += 1; c = c.cause) while c && n < 50; n)
a = (raise "a" rescue $!)
b = begin; begin; raise a; rescue; raise "b"; end; rescue => x; x; end
c = begin; begin; raise b; rescue; raise a; end; rescue => y; y; end
p c.equal?(a), a.cause, chain(a), chain(b)
`, "true\nnil\n1\n2\n"},
	// Thread#raise: raised in the target thread where it waits (Ferrum
	// raises JavaScript errors in Thread.main), at once in the current one
	{"thread-raise", `
q = Queue.new
t = Thread.new do
  begin
    q.pop
  rescue => e
    [e.class, e.message]
  end
end
Thread.pass until t.status == "sleep"
t.raise ArgumentError, "from main"
p t.value
m = Thread.main
Thread.new { m.raise "to main" }.join rescue p $!.message
begin
  Thread.current.raise IndexError
rescue IndexError => e
  p e.class
end
`, "[ArgumentError, \"from main\"]\n\"to main\"\nIndexError\n"},
	// object_id is MRI's small sequential id (a Rails form's child_index
	// that ends up in an int4 column), stable and never reused after GC
	{"object-id-sequential", `
a = Object.new
ids = Array.new(100) { Object.new.object_id }
GC.start
x = Object.new.object_id
p a.object_id == a.__id__, a.object_id < 2**31, ids.uniq.size, ids.each_cons(2).all? { |m, n| n > m }, x > ids.max, "s".object_id != "s".object_id
`, "true\ntrue\n100\ntrue\ntrue\ntrue\n"},
	// srand seeds the default generator (rand, shuffle, sample) and returns
	// the previous seed, random at start (Minitest's --seed and test order)
	{"srand-reproducible", `
a = srand
b = srand(42)
x = (1..20).to_a.shuffle
y = [rand(100), rand, [1, 2, 3].sample]
srand(42)
p a > 0, b > 0, (1..20).to_a.shuffle == x, [rand(100), rand, [1, 2, 3].sample] == y, srand == 42
`, "true\ntrue\ntrue\ntrue\ntrue\n"},
	// Array#delete returns the deleted element alive although == of the
	// later elements collects garbage after its slot was compacted over
	// (ActiveRecord's merge_target_lists: memory.delete(record))
	{"array-delete-gc", `
class R
  attr_reader :i
  def initialize(i) = @i = "v#{i}"
  def ==(o) = (GC.start; 50.times { "junk#{o}" }; o.is_a?(R) && o.i == @i)
end
class Holder
  def initialize = @arr = (1..6).map { |k| R.new(k) }
  def take(k) = @arr.delete(R.new(k))
  def ids = @arr.map(&:i)
end
h = Holder.new
GC.start
d = h.take(1)
GC.start
200.times { |k| "s#{k}" * 3 }
p d.class, d.i, h.ids
`, "R\n\"v1\"\n[\"v2\", \"v3\", \"v4\", \"v5\", \"v6\"]\n"},
	// instance_exec, class_exec and module_exec pass keywords to the block
	// (Capybara's selector blocks: |locator, href: true, **|)
	{"instance-exec-keywords", `
blk = proc { |locator, href: true, alt: nil, **| [locator, href, alt] }
o = Object.new
opts = {href: "/x", alt: "a"}
p o.instance_exec(nil, **opts, &blk), o.instance_exec(nil, href: "/y", &blk), o.instance_exec(nil, **{}, &blk)
p o.instance_exec(nil, href: "/l", &->(locator, href: true, **) { [locator, href] })
class C; end
p C.class_exec(k: 2) { |k: 0| [self, k] }, C.module_exec(1, k: 3) { |a, k: 0| [a, k] }
p o.instance_exec({a: 1}) { |h| h }
`, "[nil, \"/x\", \"a\"]\n[nil, \"/y\", nil]\n[nil, true, nil]\n[nil, \"/l\"]\n[C, 2]\n[1, 3]\n{a: 1}\n"},
	// Method#super_method and UnboundMethod#super_method: through an
	// included module to the superclass, nil past the top
	{"super-method", `
module M; def x = :m; end
class A; def x = :a; end
class B < A; include M; def x = :b; end
p B.new.method(:x).super_method.owner, B.new.method(:x).super_method.call
p B.new.method(:x).super_method.super_method.owner, B.new.method(:x).super_method.super_method.super_method
p B.instance_method(:x).super_method.owner, B.instance_method(:x).super_method.super_method.owner
p A.instance_method(:x).super_method, M.instance_method(:x).super_method
p B.new.method(:x).unbind.super_method&.owner
`, "M\n:m\nA\nnil\nM\nA\nnil\nnil\nM\n"},
	// after a prepend (a gem patching ActiveRecord's AbstractAdapter at
	// runtime) the class's own methods move to its origin: super_method
	// continues below it, not from the class again
	{"super-method-prepended", `
module Mon; def initialize(...) = super; end
class Ad; include Mon; def initialize(a) = super(); end
module P; def other; end; end
Ad.prepend(P)
chain = ->(m) { r = []; while m && r.size < 5; r << m.owner; m = m.super_method; end; r }
p chain.(Ad.instance_method(:initialize)), chain.(Ad.new(1).method(:initialize))
module Q; def initialize(a) = super; end
Ad.prepend(Q)
p chain.(Ad.instance_method(:initialize)), Ad.new(2).class
`, "[Ad, Mon, BasicObject]\n[Ad, Mon, BasicObject]\n[Q, Ad, Mon, BasicObject]\nAd\n"},
	// a prepend moves the class's methods to its origin: a lookup cached on
	// an iclass in a subclass's chain (super from the subclass, which
	// includes a module) must miss, or super from the moved method finds
	// itself again (PostgreSQLAdapter#initialize after a gem prepends to
	// AbstractAdapter)
	{"prepend-invalidates-subclass-iclass-lookups", `
class Ad
  def initialize(a)
    super()
    @a = a
  end
end
module PgQ; def q; end; end
class Pg < Ad
  include PgQ
  def initialize(a) = super(a)
end
Pg.new(1)
module P; def foo; end; end
Ad.prepend(P)
p Pg.new(2).instance_variables
class Ad; def extra = :e; end
p Pg.new(3).extra
`, "[:@a]\n:e\n"},
	// prepend checks only the class's own prepended modules: a module its
	// superclass prepends is prepended to it again (Rails' UrlHelper and
	// OptimizedUrlHelper patched by one module); include skips it
	// a call site that cached a method sees a module prepended later, also
	// when it is the class's singleton (CurrentAttributes' delegators) or a
	// superclass that changes
	{"call-site-sees-later-prepend", `
class Cur; def v=(x); @v = x; end; def self.v=(x); new.v = x; end; end
class Sub < Cur; end
def set(o) = (o.v = 1)
r = []
2.times { set(Cur.new); set(Sub.new); Cur.v = 2 }
Cur.prepend(Module.new { def v=(x); $log << [:inst, x]; super; end })
Cur.singleton_class.prepend(Module.new { def v=(x); $log << [:cls, x]; super; end })
$log = []
set(Cur.new); set(Sub.new); Cur.v = 3
p $log
`, "[[:inst, 1], [:inst, 1], [:cls, 3], [:inst, 3]]\n"},
	// `return` from a block given to catch returns from the method that
	// wrote it, not from its caller (ActiveSupport::Messages::Codec's
	// catch_and_ignore, nested in MessageVerifier#verified)
	{"return-from-catch-block-returns-from-its-method", `
class Codec
  def catch_and_ignore(t, &b)
    catch(t) { return b.call }
    nil
  end
  def catch_and_raise(t, &b)
    err = catch(t) { return b.call }
    raise ArgumentError, err.inspect
  end
  def verified(m)
    catch_and_ignore(:fmt) { catch_and_raise(:ser) { catch_and_ignore(:content) { m * 2 } } }
  end
  def bad(m) = catch_and_ignore(:fmt) { throw :fmt, :thrown }
end
def resume(c)
  @session = c.verified(21)
  [:after, @session, c.bad(1)]
end
p resume(Codec.new)
p resume(Codec.new)
# return super (zsuper with a defaulted keyword) from a catch block, reached
# through a prepended module's super(message, **options)
class Base0; def decode(e, url_safe: false) = [e, url_safe]; end
class Ver < Base0
  def initialize = (@url_safe = true)
  def decode(e, url_safe: @url_safe)
    catch(:fmt) { return super }
    :fell_through
  end
  def read_message(m, **o) = decode(m)
end
module Rot
  def read_message(m, on_rotation: nil, **o)
    thrown, err = catch(:rot) { return super(m, **o) }
    [:rot, thrown, err]
  end
end
Ver.prepend(Rot)
def find(v) = (s = v.read_message(:m, purpose: "x"); [:found, s])
p find(Ver.new), find(Ver.new)
# ... called from a lambda (ActiveSupport::Callbacks' make_lambda): the
# return ends catch_and_ignore, not the lambda
def resume2(c) = (@s2 = c.verified(5); [:set, @s2])
cb = lambda { |t| t.send(:resume2, Codec.new) }
p cb.call(self), @s2
# a return inside a lambda still ends the lambda
def in_lambda = (l = lambda { [1].each { return :from_lambda }; :no }; [l.call, :after])
p in_lambda
`, "[:after, 42, nil]\n[:after, 42, nil]\n[:found, [:m, true]]\n[:found, [:m, true]]\n[:set, 10]\n10\n[:from_lambda, :after]\n"},
	// a return through an ensure whose body rescues or has its own ensure,
	// keywords vs a positional Hash in a lambda, **obj#to_hash, break from a
	// block re-entered recursively
	{"ensure-pending-return-kwargs-and-break", `
def f2
  begin
    return :expected
  ensure
    begin
      raise "ignored"
    rescue
      nil
    end
  end
  :wrong_fallthrough
end
p f2
def f3
  begin
    return :outer
  ensure
    begin; :x; ensure; @e1 = 1; end
    @e2 = 2
  end
end
p [f3, @e1, @e2]
def wrapper
  yield
rescue Exception
  :swallowed
end
def caller_m
  wrapper { return :returned }
  :after
end
p caller_m
f = lambda { |a = nil, k: 1| [a, k] }
p f.call({ x: 2 })
g = lambda { |a, k: 1| [a, k] }
p((g.call(k: 2) rescue $!.class))
class KwObj; def to_hash; { a: 1 }; end; end
def target(a: 0); a; end
p target(**KwObj.new)
def rec(n, &b)
  if n == 0
    b.call(0)
  else
    rec(n - 1, &b)
    b.call(n)
  end
end
def test_rec
  rec(1) { |x| break :ok if x == 1 }
end
p test_rec
`, ":expected\n[:outer, 1, 2]\n:returned\n[{x: 2}, 1]\nArgumentError\n1\n:ok\n"},
	// Thread.report_on_exception: true by default, a new thread takes it
	{"thread-report-on-exception", `
p Thread.report_on_exception, Thread.new { Thread.current.report_on_exception }.value
Thread.report_on_exception = false
t = Thread.new { raise "quiet" }
p t.report_on_exception, (t.join rescue $!.message)
`, "true\ntrue\nfalse\n\"quiet\"\n"},
	// Array keys: structural keys looked up without a copy, elements with
	// their own #hash hashed once; mutated, nested and recursive keys
	{"array-hash-keys", `
class CK
  attr_reader :v
  def initialize(v)
    @v = v
  end
  def hash = [CK, v].hash
  def eql?(o) = o.is_a?(CK) && v == o.v
end
h = {}
h[[:a, "s", 1]] = 1
h[[CK.new(1), "q"]] = 2
h[[[1, 2], [:x]]] = 3
h[["sql", [CK.new(7), CK.new(8)]]] = 4
k = [:a, "s", 1]
p h[k], h[[CK.new(1), "q"]], h[[[1, 2], [:x]]], h[["sql", [CK.new(7), CK.new(8)]]], h[["sql", [CK.new(8), CK.new(7)]]]
m = [1, 2]
h2 = { m => :m }
m << 3
p h2[[1, 2]], h2[[1, 2, 3]], h2.to_a.to_h[[1, 2, 3]]
r = [1]
r << r
h3 = { r => :rec }
p h3[r]
p [CK.new(1), [String, :s]].hash == [CK.new(1), [String, :s]].hash
s = "key"
h4 = { [s] => 1 }
s << "x"
p h4[["key"]], h4.keys
p h.size, h.key?([:a, "s", 1]), h.delete([CK.new(1), "q"]), h.size
`, `1
2
3
4
nil
nil
nil
:m
:rec
true
nil
[["keyx"]]
4
true
2
3
`},
	// `[x, y].hash` hashes the elements without the Array while Array#hash
	// is the builtin (compiled: AotAryLitHash; VM: opArrayHash), as Rails'
	// #hash methods do
	{"array-literal-hash-rails-style", `
class Pt
  attr_reader :x, :y
  def initialize(x, y)
    @x = x
    @y = y
  end
  def hash = [self.class, x, y].hash
  def eql?(o) = o.is_a?(Pt) && x == o.x && y == o.y
end
class Ty; def hash = [self.class, :t].hash; def eql?(o) = o.class == Ty; end
class Wrap
  def initialize(t) = @t = t
  def hash = [self.class, @t, "s", 1.5, nil].hash
end
p Pt.new(1, 2).hash == [Pt, 1, 2].hash
p Pt.new(1, 2).hash == Pt.new(1, 2).hash
p Pt.new(1, 2).hash == Pt.new(2, 1).hash
p Wrap.new(Ty.new).hash == Wrap.new(Ty.new).hash
h = { Pt.new(1, 2) => :a, [Ty.new, 3] => :b }
p h[Pt.new(1, 2)], h[[Ty.new, 3]]
def lit(a, b) = [a, b].hash
p lit(1, 2) == [1, 2].hash
class Array
  alias_method :orig_hash, :hash
  def hash = 42
end
p lit(1, 2), Pt.new(1, 2).hash
class Array
  alias_method :hash, :orig_hash
end
p lit(1, 2) == [1, 2].hash
`, `true
true
false
true
:a
:b
true
42
42
true
`},
	// class variables are lexical: a class_eval block does not change them
	{"cvar-lexical-class-eval", `
class CA; @@x = :from_a; end
class CB; @@x = :from_b; end
class CA
  CB.class_eval { def get_x = @@x }
  p CB.class_eval { @@x }
end
class CB; def own = @@x; end
p [CB.new.get_x, CB.new.own]
class CB; class << self; def sx = @@x; end; end
p CB.sx
`, `:from_a
[:from_a, :from_b]
:from_b
`},
	// compiled sites answer builtin Go methods inline (aotBuiltin0/1), and a
	// case/when clause calls === directly, ignoring visibility
	{"compiled-builtins-inline", `
class Eq
  def initialize(v); @v = v; end
  attr_reader :v
  def ==(o); o.is_a?(Eq) && o.v == v; end
end
class PrivEqq
  private def ===(x); x == :hit; end
end
class Boom
  def ==(o); raise ArgumentError, "boom"; end
end
class NotMe
  def !; :custom_not; end
end
class MyHash < Hash
  def [](k); "sub:#{k}"; end
end
def kase(x)
  case x
  when :a then 1
  when Integer then 2
  when "str" then 3
  when 1.0..2.0 then 4
  when ->(s) { s == "are" } then 5
  when nil then 6
  when Eq.new(7) then 7
  else 0
  end
end
p [kase(:a), kase(5), kase("str"), kase(1.5), kase("are"), kase(nil), kase(Eq.new(7)), kase(Eq.new(8)), kase(false)]
pe = PrivEqq.new
p(case :hit when pe then :priv_ok else :no end)
begin
  case 1 when Boom.new then :x end
rescue ArgumentError => e
  p [:raised, e.message]
end
p [!Object.new, !nil, !false, !true, !NotMe.new, !BasicObject.new]
p [Object.new.nil?, nil.nil?]
p [1.class, "s".class, :s.class, nil.class, Eq.new(1).class]
o = Object.new
p [o == o, o == Object.new, o.equal?(o), Eq.new(1) == Eq.new(1)]
p ["s".is_a?(String), "s".is_a?(Comparable), 1.is_a?(String)]
begin
  "s".is_a?(3)
rescue TypeError => e
  p [:typeerror, e.message]
end
p [Integer === 3, Comparable === "x", String === 3]
h = Hash.new(:dflt); h[:a] = 1
hp = Hash.new { |hh, k| hh[k] = k.to_s * 2 }
p [h[:a], h[:zz], hp[:ab], hp.size, MyHash.new[:q], {1 => 2}[1], {"k" => 3}["k"]]
p [h.key?(:a), h.key?(:b), {}.empty?, [].empty?, "".empty?, [1].empty?, "x".empty?]
p ["ab" == "ab", "ab" == "ac", "ab" == :ab]
class Object; def ===(x); :patched_eqq; end; end
p(case 9 when Object.new then :patched else :not_patched end)
`, `[1, 2, 3, 4, 5, 6, 7, 0, 0]
:priv_ok
[:raised, "boom"]
[false, true, true, false, :custom_not, false]
[false, true]
[Integer, String, Symbol, NilClass, Eq]
[true, false, true, true]
[true, true, false]
[:typeerror, "class or module required"]
[true, true, false]
[1, :dflt, "abab", 1, "sub:q", 2, 3]
[true, false, true, true, true, false, false]
[true, false, false]
:patched
`},
	// compiled code calls audited Go iterators frameless with a compiled
	// block (framelessCall.blk); a bytecode block keeps the frame vmBreak needs
	{"frameless-go-iterator-with-block", `
def run_each(arr, &b) = arr.each(&b)
def test_break_via_block
  seen = []
  res = run_each([1, 2, 3]) do |x|
    seen << x
    break :stopped if x == 1
  end
  [res, seen]
end
p test_break_via_block
def cbreak = [[1, 2, 3].each { |x| break x * 5 if x == 2 }, 4.times.to_a]
p cbreak
out = []
[1, 2].tap { |a| a.each { |x| x.then { |v| out << v * 10 } } }
p out
res = nil
1.tap { |x| GC.start; res = x + 41 }
p res
f1 = Fiber.new { [1, 2].map { |x| Fiber.yield(x); x * 10 } }
f2 = Fiber.new { [3, 4].map { |x| Fiber.yield(x); x * 100 } }
p [f1.resume, f2.resume, f1.resume, f2.resume, f1.resume, f2.resume]
def outer_m
  1.tap { |x| return [block_given?, __method__, yield] }
end
p outer_m { :caller_blk }
class IE; def initialize; @v = 7; end; end
p IE.new.instance_exec(3) { |a| @v + a }
p catch(:done) { 1.tap { throw :done, :ok }; :bad }
def nx = [1, 2, 3].map { |x| next x * 2 if x.odd?; x }
p nx
p({a: 1, b: 2}.each_with_object([]) { |(k, v), acc| acc << k << v })
p [3, 1, 2].sort_by { -_1 }, (1..4).select(&:even?), 3.times.map { it }
def err_in_block
  [1].each { raise "boom" }
rescue => e
  p e.message
end
err_in_block
p [1, 2].each { |x| GC.start; [x].map { |y| y } }
`, `[:stopped, [1]]
[10, [0, 1, 2, 3]]
[10, 20]
42
[1, 3, 2, 4, [10, 20], [300, 400]]
[true, :outer_m, :caller_blk]
10
:ok
[2, 2, 6]
[:a, 1, :b, 2]
[3, 2, 1]
[2, 4]
[0, 1, 2]
"boom"
[1, 2]
`},
	// splat and ... sends pass the elements in the argument buffer; **rest
	// takes a call's own literal keyword Hash uncopied, never the caller's
	{"splat-forward-and-owned-kwrest", `
class SP
  def n(a, b = :d, *r, k: 0, **o, &blk) = [a, b, r, k, o, blk&.call]
  def m(...) = n(...)
  def s(x) = n(*x)
  def sk(x, h) = n(*x, **h)
  def kr(**o) = (o[:z] = 1; o)
  def mut(a) = (a << 9; n(*a))
end
sp = SP.new
p sp.m(1)
p sp.m(1, 2, 3, k: 4, q: 5) { :b }
p sp.s([1, 2])
p sp.s(nil) rescue p $!.class
o = Object.new; def o.to_a = [7, 8]
p sp.s(o)
p sp.s(5)
arr = [1, 2]; p sp.sk(arr, {k: 3}); p arr
p sp.sk([1], {})
h = {a: 1}; p sp.kr(**h); p h
p sp.kr(a: 1, b: 2)
p sp.mut([1])
class SP2
  def pos(*a) = (a.last[:z] = 1; a)
  def kw(k: 0, **o) = (o[:z] = 2; [k, o])
  def fw(...) = pos(...)
  def g(*a, **h) = [pos(*a, **h), kw(*a, **h), h]
  def gs(**h) = send(:pos, **h)
end
s2 = SP2.new
h = {k: 1}
p s2.g(**h); p h
p s2.fw(1, b: 2)
p s2.gs(**h); p h
class PrivMM
  def method_missing(m, *args)
    args.last[:mutated] = 1
    [m, args]
  end
  private
  def secret(a: 1) = a
end
h = { a: 2 }
a = []
p PrivMM.new.secret(*a, **h)
p h
p PrivMM.new.secret(a: 3)
`, `[1, :d, [], 0, {}, nil]
[1, 2, [3], 4, {q: 5}, :b]
[1, 2, [], 0, {}, nil]
ArgumentError
[7, 8, [], 0, {}, nil]
[5, :d, [], 0, {}, nil]
[1, 2, [], 3, {}, nil]
[1, 2]
[1, :d, [], 0, {}, nil]
{a: 1, z: 1}
{a: 1}
{a: 1, b: 2, z: 1}
[1, 9, [], 0, {}, nil]
[[{k: 1, z: 1}], [1, {z: 2}], {k: 1}]
{k: 1}
[1, {b: 2, z: 1}]
[{k: 1, z: 1}]
{k: 1}
[:secret, [{a: 2, mutated: 1}]]
{a: 2}
[:secret, [{a: 3, mutated: 1}]]
`},
	// define_method bodies called directly from compiled code: super, return,
	// blocks, keywords, alias, arity, __method__
	{"define-method-body-calls", `
class DB0; def greet(x) = "base #{x}"; end
class DM < DB0
  define_method(:greet) { |x| "dm " + super(x) }
  define_method(:early) { |x| [1, 2].each { |i| return i * x if i == 2 }; :no }
  define_method(:blk) { |&b| b ? b.call(5) : :none }
  define_method(:kw) { |a, k: 1, **o| [a, k, o] }
  define_method(:who) { __method__ }
  alias_method :greet2, :greet
end
d = DM.new
p d.greet(1), d.greet2(2), d.early(3), d.blk { |v| v + 1 }, d.blk, d.kw(1, k: 2, z: 3), d.kw({a: 1})
p((d.greet rescue $!.class), d.who)
`, "\"dm base 1\"\n\"dm base 2\"\n6\n6\n:none\n[1, 2, {z: 3}]\n[{a: 1}, 1, {}]\nArgumentError\n:who\n"},
	// define_method of a forwarded block (return), __callee__ in a body, a
	// raise after a GC that collected the previous exception
	{"define-method-forwarded-block-and-exc-after-gc", `
class C
  def self.def_it(name, &blk)
    define_method(name, &blk)
  end
  def_it(:f) do |x|
    return x + 10 if x > 0
    0
  end
  define_method(:dm_name) { [__method__, __callee__] }
  alias_method :dm_alias, :dm_name
end
def outer_caller(c) = [c.dm_name]
p C.new.f(5), C.new.f(-1), outer_caller(C.new)
a = Array.new(70_000) { |i| "x#{i}" }
begin
  raise "first"
rescue => e
end
a = nil
GC.start
begin
  raise "second"
rescue => e
  puts e.message
end
`, "15\n0\n[[:dm_name, :dm_name]]\nsecond\n"},
	// Kernel#then without a block is an Enumerator, as in MRI
	{"then-without-block", `
p 1.then.class, 1.then { |x| x + 1 }
`, "Enumerator\n2\n"},
	// GC.stat has MRI's :time (ms in GC) and the collection counts
	{"gc-stat-time-and-counts", `
n = GC.stat(:major_gc_count)
GC.start
p GC.stat(:time).is_a?(Integer), GC.stat[:major_gc_count] > n, GC.stat.key?(:minor_gc_count)
`, "true\ntrue\ntrue\n"},
	{"prepend-module-also-prepended-to-superclass", `
module M; def f = [:m, *super]; end
class A; def f = [:a]; end
class B < A; def f = [:b, *super]; end
A.prepend(M); B.prepend(M); B.prepend(M)
p B.new.f, B.ancestors.take(4)
module I; end
class C; include I; end
class D < C; include I; end
p D.ancestors.take(4)
`, "[:m, :b, :m, :a]\n[M, B, M, A]\n[D, C, I, Object]\n"},
	// a Struct's or Data's #hash is Go code, and a hash key or an Array's
	// hash must use it (Arel's attribute nodes are Structs: Rails' where
	// clauses hashed by identity)
	{"struct-data-hash-keys", `
St = Struct.new(:a, :b)
D = Data.define(:x)
class Tbl; def initialize(n) = @n = n; def hash = @n.hash; def eql?(o) = true; end
p({St.new(1, "b") => :ok}[St.new(1, "b")], {[St.new(1, 2)] => :ok}[[St.new(1, 2)]])
p [St.new(1, Tbl.new("x"))].hash == [St.new(1, Tbl.new("x"))].hash, {D.new(x: 1) => :ok}[D.new(x: 1)]
p({St.new(1, 2) => :ok}.key?(St.new(1, 3)))
`, ":ok\n:ok\ntrue\n:ok\nfalse\n"},
	{"data-value-methods", `
D = Data.define(:x, :y)
a = D.new(x: 1, y: "s"); b = D.new(1, "s")
p a == b, a.eql?(b), a.hash == b.hash, a == D.new(x: 1.0, y: "s"), a.eql?(D.new(x: 1.0, y: "s"))
p a, a.with(y: "t").to_h, a.with.equal?(a), a.deconstruct, a.deconstruct_keys([:y, :z]), a.deconstruct_keys(nil)
p Data.define(:v).new(v: 2)
`, "true\ntrue\ntrue\ntrue\nfalse\n#<data D x=1, y=\"s\">\n{x: 1, y: \"t\"}\ntrue\n[1, \"s\"]\n{y: \"s\"}\n{x: 1, y: \"s\"}\n#<data v=2>\n"},
	// hash patterns: the compiler checks keys through __pat_values and
	// takes **rest through __except
	{"hash-patterns", `
D = Data.define(:x, :y)
S2 = Struct.new(:p, :q)
p(case({x: 1, y: 2}); in {x: Integer => v}; v; end)
p(case({x: 1, y: 2, z: 3}); in {x: 1, **rest}; rest; end)
p(case D.new(x: 1, y: "s"); in D(x:, y:); [x, y]; end)
p(case S2.new(1, 2); in {p: 1, q:}; q; end)
p(case({x: 1}); in {y:}; :no; in {x:}; x; end)
o = Object.new
def o.deconstruct_keys(k) = 1
p(begin; case o; in {a:}; end; rescue TypeError => e; e.message; end)
`, "1\n{y: 2, z: 3}\n[1, \"s\"]\n2\n1\n\"deconstruct_keys must return Hash\"\n"},
	// ActiveJob 8.1's own shape: initialize(...) forwards with super(...)
	// to an included module's ruby2_keywords initialize(*arguments)
	{"ruby2-keywords-super-forward", `
module Core
  def initialize(*arguments); @arguments = arguments; end
  ruby2_keywords(:initialize)
end
module Enq
  private
    def job_or_instantiate(*args, &) = args.first.is_a?(self) ? args.first : new(*args)
    ruby2_keywords(:job_or_instantiate)
end
module Exe
  def perform_now(...) = job_or_instantiate(...).perform_now
end
class J
  include Core
  extend Enq, Exe
  def initialize(...)
    super(...)
    @r = 0
  end
  def perform_now = perform(*@arguments)
end
class K < J
  def perform(a:, b: 2) = [a, b]
end
class L < J
  def perform(activity:, project_id:, user_id:, date:, user_name:, description:, source: "web", ip_address: nil, api_token_id: nil, changeset: nil)
    [activity, source, changeset]
  end
end
p Hash.ruby2_keywords_hash?(K.new(a: 1).instance_variable_get(:@arguments).last)
p K.new(a: 1).perform_now
p K.perform_now(a: 1, b: 3)
p L.perform_now(activity: 1, project_id: 2, user_id: 3, date: 4, user_name: 5, description: 6, source: "api", changeset: {"n" => [1, 2]})
# through Go (the arity check before the method's entry)
h = Hash.ruby2_keywords_hash({activity: 1, project_id: 2, user_id: 3, date: 4, user_name: 5, description: 6})
p L.new.public_send(:perform, *[h]), L.new.method(:perform).call(*[h]), K.new.send(:perform, *[Hash.ruby2_keywords_hash({a: 9})])
`, "true\n[1, 2]\n[1, 3]\n[1, \"api\", {\"n\" => [1, 2]}]\n[1, \"web\", nil]\n[1, \"web\", nil]\n[9, 2]\n"},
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
	// a `recv.m(*ary)` site (opSplatSend) is polymorphic and its length
	// varies; a minor GC that frees the primary entry's class (a singleton
	// class here, like an ActiveRecord relation's `extending`) clears only
	// the primary, so an old polymorphic entry for another length must not
	// be invoked (it passed a stale register: reorder(nil) got [nil])
	{"splat-site-argc-after-minor-gc", `
module Paged; end
class Rel; def m(*a) = a; end
class Other; def m(*a) = a; end
def go(r, a) = r.m(*a)
def tmp_call = go(Rel.new.extend(Paged), [:y])
def junk(i) = [i, "s#{i}"]
def churn
  i = 0
  while i < 400_000
    junk(i)
    i += 1
  end
end
GC.begin_nursery if GC.respond_to?(:begin_nursery)
r = []
3.times do
  go(Rel.new, [:x])
  tmp_call
  churn
  go(Other.new, [])
  r << go(Rel.new, [])
end
p r
`, `[[], [], []]
`},
	// `[x, y].hash` hashes the registers without an Array (opArrayHash):
	// equal to the Array's #hash, element #hash and eql? honoured, and a
	// redefined Array#hash is called once the site sees it
	{"array-literal-hash", `
class K
  def initialize(v) = (@v = v)
  def hash = @v.hash
  def eql?(o) = o.is_a?(K) && @v == o.v
  attr_reader :v
end
def h(a, b) = [a, b].hash
def h3(a, b, c) = [a, b, c].hash
r = []
2.times do
  r << (h(1, "x") == [1, "x"].hash)
  r << (h(1, "x") == h(1, "x".dup))
  r << (h(1, "x") != h("x", 1))
  r << (h3(K.new(1), :s, 2.5) == h3(K.new(1), :s, 2.5))
  r << (h3(K.new(1), :s, 2.5) != h3(K.new(2), :s, 2.5))
  r << (h(nil, [1, [2]]) == [nil, [1, [2]]].hash)
end
p r.all?
class Array
  def hash = 42
end
p [h(1, 2), h3(1, 2, 3)]
`, `true
[42, 42]
`},
	// clone of an object whose singleton class pure made for instance_exec
	// (and left empty) behaves as MRI's, which made none; a singleton with
	// methods or extended modules is still copied
	{"clone-after-instance-exec", `
module M; def mm = :mm; end
class Rel; def initialize = (@a = 1); attr_reader :a; end
r = Rel.new
r.instance_exec { @b = 2 }
c = r.clone
p [c.class, c.a, c.instance_variable_get(:@b), c.singleton_methods, c.singleton_class.superclass]
def c.only_c = 1
p [c.respond_to?(:only_c), r.respond_to?(:only_c)]
r.instance_exec { def own = :own }
r.extend(M)
d = r.clone
p [d.own, d.mm, d.singleton_methods.sort]
f = Rel.new.freeze
f.instance_eval { }
p f.clone.frozen?
`, `[Rel, 1, 2, [], Rel]
[true, false]
[:own, :mm, [:mm, :own]]
true
`},
	// Symbol#to_proc is one Proc per symbol, as MRI's, and stays usable
	// across collections
	{"symbol-to-proc-cached", `
def m(&b) = b
a = :upcase.to_proc
GC.begin_nursery if GC.respond_to?(:begin_nursery)
i = 0
while i < 200_000
  [i, "x#{i}"]
  i += 1
end
GC.start
p [a.equal?(:upcase.to_proc), m(&:upcase).equal?(a), %w[a b].map(&:upcase), a.call("q"), :downcase.to_proc.equal?(a)]
`, `[true, true, ["A", "B"], "Q", false]
`},
	// a frame's lazy block stands for its other block literals once their
	// calls return; a kept block (an &b param stored, define_method, a
	// Proc from Go) is a Proc of its own that later blocks leave alone
	{"lazy-block-reuse-across-literals", `
$kept = []
def keep(&b) = ($kept << b; b.call)
def run(x) = yield(x)
def m(n)
  r = []
  r << run(1) { |v| v + n }
  r << [1, 2].map { |v| v * n }
  r << keep { :k1 }
  r << run(2) { |v| v - n }
  r << [3].each_with_object([]) { |v, acc| acc << v + n }
  r << keep { :k2 }
  r << run(3) { |v| [v, n] }
  r
end
p m(10)
p m(20)
p $kept.map(&:call)
p $kept.map(&:object_id).uniq.size
def nested(n)
  run(1) { |a| run(2) { |b| [a, b, n] } } + run(3) { |c| [c] }
end
p nested(5)
def strict_mix
  f = run(1) { |a, b| [a, b] }
  g = run([1, 2]) { |a, b| [a, b] }
  l = lambda { |a| a }
  [f, g, l.call(7), run(4) { |a, b| [a, b] }]
end
p strict_mix
`, `[11, [10, 20], :k1, -8, [13], :k2, [3, 10]]
[21, [20, 40], :k1, -18, [23], :k2, [3, 20]]
[:k1, :k2, :k1, :k2]
4
[1, 2, 5, 3]
[[1, nil], [1, 2], 7, [4, nil]]
`},
	// argument forwarding (`def m(...) = t.m(...)`, `(*a, **k, &b)`) sends
	// the elements without an Array or Hash (opFwdSend): positional, keyword
	// and block arguments arrive as written, ruby2_keywords hashes stay
	// keywords, argument errors are the callee's
	{"argument-forwarding", `
class T
  def m(*a, **k, &b) = [a, k, b&.call]
  def two(x, y = 2) = [x, y]
  def kw(a, b: 1) = [a, b]
  def blk = yield
  ruby2_keywords def r2(*a) = a
end
class D
  def initialize = (@t = T.new)
  def m(...) = @t.m(...)
  def two(...) = @t.two(...)
  def kw(...) = @t.kw(...)
  def blk(...) = @t.blk(...)
  def expl(*a, **k, &b) = @t.m(*a, **k, &b)
  def noblk(*a, **k) = @t.m(*a, **k)
  def own(*a, &b) = mine(*a, &b)
  def mine(*a) = [:mine, a, block_given?]
  def r2(...) = @t.r2(...)
end
d = D.new
2.times do
  p d.m
  p d.m(1, 2)
  p d.m(1, k: 3) { :b }
  p d.m(*[1, 2, 3]) { :c }
  p d.two(5)
  p d.two(5, 6)
  p (d.two rescue $!.message)
  p (d.two(1, 2, 3) rescue $!.message)
  p d.kw(1)
  p d.kw(1, b: 9)
  p (d.kw(1, c: 2) rescue $!.class)
  p d.blk { :yielded }
  p d.expl(1, x: 2) { 3 }
  p d.expl(*%w[a b c d e f g h i j k l m n])
  p d.noblk(4)
  p d.own(7) { }
  p d.own
  p d.r2(1, z: 2)
end
`, `[[], {}, nil]
[[1, 2], {}, nil]
[[1], {k: 3}, :b]
[[1, 2, 3], {}, :c]
[5, 2]
[5, 6]
"wrong number of arguments (given 0, expected 1..2)"
"wrong number of arguments (given 3, expected 1..2)"
[1, 1]
[1, 9]
ArgumentError
:yielded
[[1], {x: 2}, 3]
[["a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n"], {}, nil]
[[4], {}, nil]
[:mine, [7], true]
[:mine, [], false]
[1, {z: 2}]
[[], {}, nil]
[[1, 2], {}, nil]
[[1], {k: 3}, :b]
[[1, 2, 3], {}, :c]
[5, 2]
[5, 6]
"wrong number of arguments (given 0, expected 1..2)"
"wrong number of arguments (given 3, expected 1..2)"
[1, 1]
[1, 9]
ArgumentError
:yielded
[[1], {x: 2}, 3]
[["a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n"], {}, nil]
[[4], {}, nil]
[:mine, [7], true]
[:mine, [], false]
[1, {z: 2}]
`},
	// an anonymous **rest (`**`, `...`) given no keywords is a shared empty
	// Hash only forwarding reads (copies of it); named keywords beside it,
	// super and Go callees see their own Hashes
	{"anonymous-kwrest", `
def g(*a, **k) = (k[:seen] = true; [a, k])
def f(**) = g(**)
def h(a: 1, **) = [a, g(**)]
def r(b:, **) = [b, g(**)]
class P; def m(*a, **k) = (k[:p] = 1; [a, k]); end
class C < P
  def m(**) = super
  def n(...) = method(:m).call(...)
end
2.times do
  p f
  p f(x: 1)
  p h
  p h(a: 2, z: 3)
  p (r rescue $!.message)
  p r(b: 5)
  p C.new.m
  p C.new.m(q: 1)
  p C.new.n(w: 2)
  p({}.merge(**{}))
end
`, `[[], {seen: true}]
[[], {x: 1, seen: true}]
[1, [[], {seen: true}]]
[2, [[], {z: 3, seen: true}]]
"missing keyword: :b"
[5, [[], {seen: true}]]
[[], {p: 1}]
[[], {q: 1, p: 1}]
[[], {w: 2, p: 1}]
{}
[[], {seen: true}]
[[], {x: 1, seen: true}]
[1, [[], {seen: true}]]
[2, [[], {z: 3, seen: true}]]
"missing keyword: :b"
[5, [[], {seen: true}]]
[[], {p: 1}]
[[], {q: 1, p: 1}]
[[], {w: 2, p: 1}]
{}
`},
	// an anonymous *rest (`*`, `...`) filled by no arguments is a shared
	// empty Array only forwarding reads (copies of it)
	{"anonymous-rest", `
def g(*a) = (a << :g; a)
def f(*) = g(*)
def f2(*) = g(*, 1)
def f3(x = 0, *) = [x, g(*)]
class P; def m(*a) = (a << :p; a); def n(*a) = (a << :n; a); end
class C < P
  def m(*) = super
  def n(*) = super(*)
end
def blk = [1].map { |*| g }
2.times do
  p [f, f(1), f2, f2(2), f3, f3(1, 2)]
  p [C.new.m, C.new.m(3), C.new.n, C.new.n(4), blk]
end
`, `[[:g], [1, :g], [1, :g], [2, 1, :g], [0, [:g]], [1, [2, :g]]]
[[:p], [3, :p], [:n], [4, :n], [[:g]]]
[[:g], [1, :g], [1, :g], [2, 1, :g], [0, [:g]], [1, [2, :g]]]
[[:p], [3, :p], [:n], [4, :n], [[:g]]]
`},
	// an item packed from a multi-value yield is a copy, not the yielding
	// frame's registers (the nursery GC reused such a buffer under another
	// Array: Campfire rendered wrong objects); the same for Struct#values_at
	// and sort_by!, which shared another object's buffer
	{"hash-each-with-object-kept-pairs", `
kept = { a: 1, b: 2, c: 3 }.each_with_object([]) { |pair, acc| acc << pair }
kept[0] << :more
200.times { |i| { x: i }.each_with_object([]) { |(k, v), acc| acc << v } }
p kept
p({ a: 1, b: 2 }.each_with_object({}) { |(k, v), h| h[v] = k })
p [1, 2] | [2, 3], ["a", "b"] | ["b", "c"], [1.0, 1] | [1], [:a] | []
`, `[[:a, 1, :more], [:b, 2], [:c, 3]]
{1 => :a, 2 => :b}
[1, 2, 3]
["a", "b", "c"]
[1.0, 1]
[:a]
`},
	{"packed-yield-items-copied", `
class Pairs
  include Enumerable
  def each
    yield 1, 2
    yield 3, 4
    yield 5, 6
  end
end
pr = Pairs.new
r = []
r << pr.each_with_object([]) { |item, acc| acc << item }
r << pr.to_h
r << pr.first(2)
r << pr.count([3, 4])
r << pr.to_enum.with_index.map { |item, i| [item, i] }
r << pr.to_enum.with_object([]) { |item, acc| acc << item }
r << pr.lazy.drop_while { |a, b| a < 3 }.to_a
r << pr.lazy.select { |a, b| a > 1 }.to_a
S2 = Struct.new(:a, :b, :c)
s = S2.new(1, 2, 3)
v = s.values_at(0, 2)
v[0] = :changed
r << s.to_a
a = [3, 1, 2]
a.sort_by! { |x| x }
r << a
p r
`, `[[[1, 2], [3, 4], [5, 6]], {1 => 2, 3 => 4, 5 => 6}, [[1, 2], [3, 4]], 1, [[[1, 2], 0], [[3, 4], 1], [[5, 6], 2]], [[1, 2], [3, 4], [5, 6]], [[3, 4], [5, 6]], [[3, 4], [5, 6]], [1, 2, 3], [1, 2, 3]]
`},
	// Method#parameters names a block without keywords (lexxy reads
	// ActionText::Editor#editor_tag's &block)
	{"parameters-block-layout", `
class E
  def editor_tag(options = {}, &block); end
  def h(a, &b); b; end
  def k(&b); end
  def g(a, *r, k:, o: 1, **kw, &b); end
  def kw(x:, **); end
  def anon(*, **, &); end
  def fwd(...); end
  def local(a); x = 1; x; end
end
p %i[editor_tag h k g kw anon fwd local].map { |m| E.instance_method(m).parameters }
p ->(x, &b) {}.parameters, proc { |x, &b| }.parameters
`, `[[[:opt, :options], [:block, :block]], [[:req, :a], [:block, :b]], [[:block, :b]], [[:req, :a], [:rest, :r], [:keyreq, :k], [:key, :o], [:keyrest, :kw], [:block, :b]], [[:keyreq, :x], [:keyrest, :**]], [[:rest, :*], [:keyrest, :**], [:block, :&]], [[:rest, :*], [:keyrest, :**], [:block, :&]], [[:req, :a]]]
[[:req, :x], [:block, :b]]
[[:opt, :x], [:block, :b]]
`},
	// make_shareable sends #freeze before walking the object
	// (ActiveModel::Name memoizes in its freeze)
	{"make-shareable-sends-freeze", `
class N
  def initialize; @a = [+"x"]; end
  def keys; @keys ||= [+"k"]; end
  def freeze; keys; super; end
end
class Bad
  def freeze; self; end
end
n = Ractor.make_shareable(N.new)
e = begin; Ractor.make_shareable(Bad.new); rescue => ex; [ex.class, ex.message]; end
p [n.frozen?, n.keys, n.keys.frozen?, n.keys[0].frozen?, Ractor.shareable?(n), e]
`, `[true, ["k"], true, true, true, [Ractor::Error, "#freeze does not freeze object correctly"]]
`},
	// ObjectSpace::WeakMap iteration (Rails 8.2 caches)
	{"weakmap-each", `
k1, k2 = "a", "b"
w = ObjectSpace::WeakMap.new
w[k1] = 1
w[k2] = 2
r = []
w.each_value { |v| r << v }
w.each_key { |k| r << k }
w.each_pair { |k, v| r << [k, v]; w.delete(k) }
p r.sort_by(&:to_s), w.size
`, `[1, 2, ["a", 1], ["b", 2], "a", "b"]
0
`},
	// Enumerator#with_object (Rails' Request#headers walk)
	{"enumerator-with-object", `
r = [1, 2, 3].each.with_object([]) { |x, acc| acc << x * 2 }
h = {a: 1}.each.with_object({}) { |(k, v), acc| acc[v] = k }
e = [1, 2].each.with_object(+"")
p [r, h, e.class, e.each { |x, s| s << x.to_s }]
`, `[[2, 4, 6], {1 => :a}, Enumerator, "12"]
`},
	// attr_* return the names they define (Rails: private attr_reader :x)
	{"attr-returns-names", `
class S
  p attr_reader(:a, :b), attr_writer(:w), attr_accessor(:c, :d)
  private attr_reader :x
  p private_instance_methods(false)
end
`, `[:a, :b]
[:w=]
[:c, :c=, :d, :d=]
[:x]
`},
	// String#upcase/downcase options (Campfire folds case in SQL with
	// downcase(:fold))
	{"string-case-options", `
s = "ÄBc Straße İI"
r = [s.downcase(:fold), "Игорь".downcase(:fold), "ÄBc".downcase(:ascii), "äbc".upcase(:ascii), "iI".upcase(:turkic), "Iİ".downcase(:turkic)]
e = [("x".upcase(:fold) rescue $!.message), ("x".downcase(:bogus) rescue $!.message)]
t = +"ABC"; t.downcase!(:fold); u = +"abc"; v = u.downcase!(:ascii)
p r + e + [t, v]
`, `["äbc strasse i̇i", "игорь", "Äbc", "äBC", "İI", "ıi", "option :fold only allowed for downcasing", "invalid option", "abc", nil]
`},
	// mrbgems methods that need a C helper of mruby's: Array#combination
	// and kin (__combination_init/next), Hash#< and kin (__value_eq)
	{"array-combination-hash-compare", `
a = [1, 2, 3]
p [a.combination(2).to_a, a.permutation(2).to_a, a.repeated_combination(2).to_a.size, a.repeated_permutation(2).to_a.size, a.combination(0).to_a, a.combination(4).to_a, a.permutation.to_a.size]
h = {a: 1, b: [2]}
p [{a: 1} <= h, {a: 1} < h, h < h, h <= h, h > {a: 1}, h >= {b: [2]}, {a: 2} <= h, {c: 1} <= h]
`, `[[[1, 2], [1, 3], [2, 3]], [[1, 2], [1, 3], [2, 1], [2, 3], [3, 1], [3, 2]], 6, 9, [[]], [], 6]
[true, true, false, true, true, true, false, false]
`},
	// Range#overlap? (mruby-range-ext's, on the __empty_range helper);
	// Rails aliases it at load time
	{"range-overlap", `
r = [(1..5).overlap?(4..6), (1..5).overlap?(7..9), (1...5).overlap?(5..6), (1..).overlap?(..0), (1..5).overlap?(3...3), ("a".."c").overlap?("b".."d")]
e = ((1..2).overlap?(1) rescue $!.class)
class Range; alias :overlaps? :overlap?; end
p r + [e, (1..2).overlaps?(2..3)]
`, `[true, false, false, false, false, true, TypeError, true]
`},
	// Module#set_temporary_name until a constant names the module
	{"set-temporary-name", `
m = Module.new
m.set_temporary_name("fake<name>")
r = [m.name, m.inspect]
e = [(m.set_temporary_name("Foo") rescue $!.message), (m.set_temporary_name("") rescue $!.message)]
Named = m
r << m.name << (m.set_temporary_name("x") rescue $!.message)
c = Class.new.set_temporary_name("tmp")
c.set_temporary_name(nil)
p r + e + [c.name]
`, `["fake<name>", "fake<name>", "Named", "can't change permanent name", "the temporary name must not be a constant path to avoid confusion", "empty class/module name", nil]
`},
	// Ruby 4.0's shareable Procs (Rails main defines constants with them)
	{"ractor-shareable-proc", `
l = Ractor.shareable_lambda { |x| x * 2 }
pr = Ractor.shareable_proc { |x| x }
r = [l.lambda?, l.call(3), pr.lambda?, Ractor.shareable_proc(self: 1) { 1 }.call]
e1 = begin; Ractor.shareable_proc(foo: 1) { }; rescue ArgumentError => e; e.message; end
e2 = begin; Ractor.shareable_proc; rescue ArgumentError => e; e.message; end
e3 = begin; Ractor.shareable_proc(self: Object.new) { }; rescue Ractor::IsolationError => e; e.class; end
# a lambda passed with & stays one: its return is local (net-imap)
lam = Ractor.shareable_proc(&->(v) { return v * 3 if v; :none })
p r + [e1, e2, e3, lam.lambda?, lam.call(2), lam.call(nil)]
`, `[true, 6, false, 1, "unknown keyword: :foo", "tried to create Proc object without a block", Ractor::IsolationError, true, 6, :none]
`},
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
	// super in a block goes up from the method it is written in, whatever self and
	// class instance_eval, instance_exec or define_method run the block with
	{"super-in-instance-eval", `
class A; def m(*x) = [:A, *x]; def n(*x)=[:An,*x]; end
class B < A
  def m(*x) = instance_eval { super(*x) }
  define_method(:n) { |*x| [1].map { |y| instance_exec(y) { |z| super(*x, z) } } }
end
class C < A
  def m(x) = instance_exec { [1].each { return super }; 0 }
  def n(*r); r = 1..3; super; end
end
class D < A
  define_method(:m) { |x| instance_eval { [self.class, super(x)] } }
  def n(x) = [2].map { |y| tap { break super(y) } }
end
class E < B; alias q m; def m(*x) = [:E, instance_eval { q(*x) }]; end
p B.new.m(1), B.new.n(2), C.new.m(3), C.new.n(9), D.new.m(4), D.new.n(5), E.new.m(6)
class G < A; def m(*r); r = nil; super; end; def n(a, *r, b); r = [7]; a = 0; super; end; end
p G.new.m(1), G.new.n(1, 2, 3)
class H < A; def self.x = instance_exec { define_method(:m) { |*a| super(*a) } }; x; end
p H.new.m(1)
module M; def m(*x) = instance_eval { [:M, super(*x)] }; end
class I < A; prepend M; def m(*x) = [:I, *instance_eval { super(*x) }]; end
p I.new.m(1)
S = Class.new(A) { def m(*x) = [1, 2].each_with_object([]) { |i, acc| instance_exec { acc << super(*x) } } }
p S.new.m(0)
o = A.new; def o.m(*x) = instance_eval { super(*x) } ; p o.m(1)
`, `[:A, 1]
[[:An, 2, 1]]
[:A, 3]
[:An, 1, 2, 3]
[D, [:A, 4]]
[[:An, 2]]
[:E, [:A, 6]]
[:A]
[:An, 0, 7, 3]
[:A, 1]
[:M, [:I, :A, 1]]
[[:A, 0], [:A, 0]]
[:A, 1]
`},
	// what the code generator of mruby d64ef91 needs: Hash#__empty?, the NOP a redo
	// jumps to, *rest assigned something else before a bare super, |a=1, *b|
	{"bytecode-of-mruby-d64ef91", `
def t(name)
  r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end
  puts "#{name} => #{r}"
end
class A; def m(*x) = [:A, *x]; end
class B < A
  def m(*x) = instance_eval { super(*x) }
end
class B2 < A
  def m(x) = instance_exec { super }
end
class B3 < A
  def m(*r); r = 1..3; super; end
end
def rk(h) = (return 1, **h)
def blk1 = yield([1, 2])
def rd; n=0; r=[]; [1].each { begin; n+=1; redo if n<3; r<<n; ensure; r<<:e; end }; r; end
t("super instance_eval") { B.new.m(1) }
t("zsuper instance_exec") { B2.new.m(1) }
t("zsuper reassigned rest") { B3.new.m(9) }
t("empty dsplat") { rk({}) }
t("dsplat") { [1, **{a: 1}] }
t("blk opt+rest") { blk1 { |a=1, *b| [a,b] } }
t("redo ensure") { rd }

n=0;r=[]
[1].each { begin; n+=1; redo if n<3; r<<n; ensure; r<<:e; end }
p r
`, `super instance_eval => [:A, 1]
zsuper instance_exec => [:A, 1]
zsuper reassigned rest => [:A, 1, 2, 3]
empty dsplat => [1]
dsplat => [1, {a: 1}]
blk opt+rest => [[1, 2], []]
redo ensure => [:e, :e, 3, :e]
[:e, :e, 3, :e]
`},
	// an #each that yields several values: MRI packs them for most methods
	{"enum-yield-values", `
class P2; include Enumerable; def each; yield 3,1; yield 1,2; self; end; end
%i[group_by sort_by min_by max_by partition minmax_by map flat_map select filter reject find detect find_index sum uniq to_h filter_map take_while drop_while count any? all? none? one?].each do |m|
  next if m.end_with?("0") || %i[to_set sort min max].include?(m)
  got = []
  {l1: ->(x){got << [x]; x}, l2: ->(x,y){got << [x,y]; y}, lo: ->(x,y=9){got << [x,y];y}, ls: ->(*x){got << x;x}, lr: ->(x,*y){got << [x,y];x}, p1: proc{|x|got << [x]; x}, p2: proc{|x,y| got << [x,y]; y}, ps: proc{|*x|got << x; x}, p1c: proc{|x,|got << [x]; x}}.each do |n,b|
    got.clear
    begin; P2.new.send(m,&b); rescue Exception => e; got << e.class; end
    puts "#{m} #{n} #{got.inspect}"
  end
end
`, `group_by l1 [[[3, 1]], [[1, 2]]]
group_by l2 [[3, 1], [1, 2]]
group_by lo [[3, 1], [1, 2]]
group_by ls [[[3, 1]], [[1, 2]]]
group_by lr [[3, [1]], [1, [2]]]
group_by p1 [[[3, 1]], [[1, 2]]]
group_by p2 [[3, 1], [1, 2]]
group_by ps [[[3, 1]], [[1, 2]]]
group_by p1c [[3], [1]]
sort_by l1 [[[3, 1]], [[1, 2]]]
sort_by l2 [[3, 1], [1, 2]]
sort_by lo [[3, 1], [1, 2]]
sort_by ls [[[3, 1]], [[1, 2]]]
sort_by lr [[3, [1]], [1, [2]]]
sort_by p1 [[[3, 1]], [[1, 2]]]
sort_by p2 [[3, 1], [1, 2]]
sort_by ps [[[3, 1]], [[1, 2]]]
sort_by p1c [[3], [1]]
min_by l1 [[[3, 1]], [[1, 2]]]
min_by l2 [[3, 1], [1, 2]]
min_by lo [[3, 1], [1, 2]]
min_by ls [[[3, 1]], [[1, 2]]]
min_by lr [[3, [1]], [1, [2]]]
min_by p1 [[[3, 1]], [[1, 2]]]
min_by p2 [[3, 1], [1, 2]]
min_by ps [[[3, 1]], [[1, 2]]]
min_by p1c [[3], [1]]
max_by l1 [[[3, 1]], [[1, 2]]]
max_by l2 [[3, 1], [1, 2]]
max_by lo [[3, 1], [1, 2]]
max_by ls [[[3, 1]], [[1, 2]]]
max_by lr [[3, [1]], [1, [2]]]
max_by p1 [[[3, 1]], [[1, 2]]]
max_by p2 [[3, 1], [1, 2]]
max_by ps [[[3, 1]], [[1, 2]]]
max_by p1c [[3], [1]]
partition l1 [[[3, 1]], [[1, 2]]]
partition l2 [[3, 1], [1, 2]]
partition lo [[3, 1], [1, 2]]
partition ls [[[3, 1]], [[1, 2]]]
partition lr [[3, [1]], [1, [2]]]
partition p1 [[[3, 1]], [[1, 2]]]
partition p2 [[3, 1], [1, 2]]
partition ps [[[3, 1]], [[1, 2]]]
partition p1c [[3], [1]]
minmax_by l1 [[[3, 1]], [[1, 2]]]
minmax_by l2 [[3, 1], [1, 2]]
minmax_by lo [[3, 1], [1, 2]]
minmax_by ls [[[3, 1]], [[1, 2]]]
minmax_by lr [[3, [1]], [1, [2]]]
minmax_by p1 [[[3, 1]], [[1, 2]]]
minmax_by p2 [[3, 1], [1, 2]]
minmax_by ps [[[3, 1]], [[1, 2]]]
minmax_by p1c [[3], [1]]
map l1 [ArgumentError]
map l2 [[3, 1], [1, 2]]
map lo [[3, 1], [1, 2]]
map ls [[3, 1], [1, 2]]
map lr [[3, [1]], [1, [2]]]
map p1 [[3], [1]]
map p2 [[3, 1], [1, 2]]
map ps [[3, 1], [1, 2]]
map p1c [[3], [1]]
flat_map l1 [ArgumentError]
flat_map l2 [[3, 1], [1, 2]]
flat_map lo [[3, 1], [1, 2]]
flat_map ls [[3, 1], [1, 2]]
flat_map lr [[3, [1]], [1, [2]]]
flat_map p1 [[3], [1]]
flat_map p2 [[3, 1], [1, 2]]
flat_map ps [[3, 1], [1, 2]]
flat_map p1c [[3], [1]]
select l1 [[[3, 1]], [[1, 2]]]
select l2 [[3, 1], [1, 2]]
select lo [[3, 1], [1, 2]]
select ls [[[3, 1]], [[1, 2]]]
select lr [[3, [1]], [1, [2]]]
select p1 [[[3, 1]], [[1, 2]]]
select p2 [[3, 1], [1, 2]]
select ps [[[3, 1]], [[1, 2]]]
select p1c [[3], [1]]
filter l1 [[[3, 1]], [[1, 2]]]
filter l2 [[3, 1], [1, 2]]
filter lo [[3, 1], [1, 2]]
filter ls [[[3, 1]], [[1, 2]]]
filter lr [[3, [1]], [1, [2]]]
filter p1 [[[3, 1]], [[1, 2]]]
filter p2 [[3, 1], [1, 2]]
filter ps [[[3, 1]], [[1, 2]]]
filter p1c [[3], [1]]
reject l1 [[[3, 1]], [[1, 2]]]
reject l2 [[3, 1], [1, 2]]
reject lo [[3, 1], [1, 2]]
reject ls [[[3, 1]], [[1, 2]]]
reject lr [[3, [1]], [1, [2]]]
reject p1 [[[3, 1]], [[1, 2]]]
reject p2 [[3, 1], [1, 2]]
reject ps [[[3, 1]], [[1, 2]]]
reject p1c [[3], [1]]
find l1 [[[3, 1]]]
find l2 [[3, 1]]
find lo [[3, 1]]
find ls [[[3, 1]]]
find lr [[3, [1]]]
find p1 [[[3, 1]]]
find p2 [[3, 1]]
find ps [[[3, 1]]]
find p1c [[3]]
detect l1 [[[3, 1]]]
detect l2 [[3, 1]]
detect lo [[3, 1]]
detect ls [[[3, 1]]]
detect lr [[3, [1]]]
detect p1 [[[3, 1]]]
detect p2 [[3, 1]]
detect ps [[[3, 1]]]
detect p1c [[3]]
find_index l1 [ArgumentError]
find_index l2 [[3, 1]]
find_index lo [[3, 1]]
find_index ls [[3, 1]]
find_index lr [[3, [1]]]
find_index p1 [[3]]
find_index p2 [[3, 1]]
find_index ps [[3, 1]]
find_index p1c [[3]]
sum l1 [[[3, 1]], TypeError]
sum l2 [ArgumentError]
sum lo [[[3, 1], 9], [[1, 2], 9]]
sum ls [[[3, 1]], TypeError]
sum lr [[[3, 1], []], TypeError]
sum p1 [[[3, 1]], TypeError]
sum p2 [[3, 1], [1, 2]]
sum ps [[[3, 1]], TypeError]
sum p1c [[3], [1]]
uniq l1 [ArgumentError]
uniq l2 [[3, 1], [1, 2]]
uniq lo [[3, 1], [1, 2]]
uniq ls [[3, 1], [1, 2]]
uniq lr [[3, [1]], [1, [2]]]
uniq p1 [[3], [1]]
uniq p2 [[3, 1], [1, 2]]
uniq ps [[3, 1], [1, 2]]
uniq p1c [[3], [1]]
to_h l1 [ArgumentError]
to_h l2 [[3, 1], TypeError]
to_h lo [[3, 1], TypeError]
to_h ls [[3, 1], [1, 2]]
to_h lr [[3, [1]], TypeError]
to_h p1 [[3], TypeError]
to_h p2 [[3, 1], TypeError]
to_h ps [[3, 1], [1, 2]]
to_h p1c [[3], TypeError]
filter_map l1 [ArgumentError]
filter_map l2 [[3, 1], [1, 2]]
filter_map lo [[3, 1], [1, 2]]
filter_map ls [[3, 1], [1, 2]]
filter_map lr [[3, [1]], [1, [2]]]
filter_map p1 [[3], [1]]
filter_map p2 [[3, 1], [1, 2]]
filter_map ps [[3, 1], [1, 2]]
filter_map p1c [[3], [1]]
take_while l1 [ArgumentError]
take_while l2 [[3, 1], [1, 2]]
take_while lo [[3, 1], [1, 2]]
take_while ls [[3, 1], [1, 2]]
take_while lr [[3, [1]], [1, [2]]]
take_while p1 [[3], [1]]
take_while p2 [[3, 1], [1, 2]]
take_while ps [[3, 1], [1, 2]]
take_while p1c [[3], [1]]
drop_while l1 [[[3, 1]], [[1, 2]]]
drop_while l2 [[3, 1], [1, 2]]
drop_while lo [[3, 1], [1, 2]]
drop_while ls [[[3, 1]], [[1, 2]]]
drop_while lr [[3, [1]], [1, [2]]]
drop_while p1 [[[3, 1]], [[1, 2]]]
drop_while p2 [[3, 1], [1, 2]]
drop_while ps [[[3, 1]], [[1, 2]]]
drop_while p1c [[3], [1]]
count l1 [ArgumentError]
count l2 [[3, 1], [1, 2]]
count lo [[3, 1], [1, 2]]
count ls [[3, 1], [1, 2]]
count lr [[3, [1]], [1, [2]]]
count p1 [[3], [1]]
count p2 [[3, 1], [1, 2]]
count ps [[3, 1], [1, 2]]
count p1c [[3], [1]]
any? l1 [ArgumentError]
any? l2 [[3, 1]]
any? lo [[3, 1]]
any? ls [[3, 1]]
any? lr [[3, [1]]]
any? p1 [[3]]
any? p2 [[3, 1]]
any? ps [[3, 1]]
any? p1c [[3]]
all? l1 [ArgumentError]
all? l2 [[3, 1], [1, 2]]
all? lo [[3, 1], [1, 2]]
all? ls [[3, 1], [1, 2]]
all? lr [[3, [1]], [1, [2]]]
all? p1 [[3], [1]]
all? p2 [[3, 1], [1, 2]]
all? ps [[3, 1], [1, 2]]
all? p1c [[3], [1]]
none? l1 [ArgumentError]
none? l2 [[3, 1]]
none? lo [[3, 1]]
none? ls [[3, 1]]
none? lr [[3, [1]]]
none? p1 [[3]]
none? p2 [[3, 1]]
none? ps [[3, 1]]
none? p1c [[3]]
one? l1 [ArgumentError]
one? l2 [[3, 1], [1, 2]]
one? lo [[3, 1], [1, 2]]
one? ls [[3, 1], [1, 2]]
one? lr [[3, [1]], [1, [2]]]
one? p1 [[3], [1]]
one? p2 [[3, 1], [1, 2]]
one? ps [[3, 1], [1, 2]]
one? p1c [[3], [1]]
`},
	{"mri-differences-2026-12", `
def t(n); r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end; puts "#{n}: #{r}"; end
class PE; include Enumerable; def each; yield 3,1; yield 1,2; self; end; def pm(x)=1; private :pm; end
t(:group_by){PE.new.group_by{|x|x}}
t(:group_by2){PE.new.group_by{|x,y|y}}
t(:sort_by){PE.new.sort_by{|x|x}}
t(:sort_by2){PE.new.sort_by{|x,y|y}}
t(:min_by){PE.new.min_by{|x|x}}
t(:max_by){PE.new.max_by{|x|x}}
t(:minmax_by){PE.new.minmax_by{|x|x}}
t(:partition){PE.new.partition{|x|x==3}}
t(:hgroup){ {a: 1}.group_by{|x|x}}
t(:hmin){ {a: 2,b: 1}.min_by{|k,v|v}}
t(:inject){[1,2].inject(:puts)}
t(:inject2){[1,2].inject(:nope)}
t(:chomp){"a\r\n".chomp("\n")}
t(:chomp2){["a\r".chomp("\n"),"a\n\r".chomp("\n"),"a\n\n".chomp(""),"a\r\n\r\n".chomp(""),"a\n\r\n".chomp(""),"ab".chomp("b")]}
t(:para){"a\r\n\r\nb\n\n\nc".each_line("").to_a}
t(:para2){"a\r\n\r\nb\n\n\nc".each_line("",chomp: true).to_a}
t(:excnil){RuntimeError.new(nil)}
t(:excempty){RuntimeError.new("")}
t(:excnl){RuntimeError.new("a\nb")}
t(:excnone){RuntimeError.new}
t(:excsame){RuntimeError.new("RuntimeError")}
t(:excsym){[RuntimeError.new(:a).message, RuntimeError.new(:a), RuntimeError.new(4).message, RuntimeError.new([1]).inspect]}
t(:hash){ {"+": 4, "a": 1, "a b": 2, "a?": 1, "a=": 2, "[]": 3, "@a": 1, "A": 2, "nil": 3, "!": 1} }
t(:incl){Class.new{include 1}}
t(:ext){Object.new.extend(1)}
t(:prep){Class.new{prepend 1}}
t(:step3){[1.0.step(by: 0.3, to: 2.2).to_a, (0.0..1.0).step(0.1).to_a, (0.0...1.0).step(0.1).to_a.size]}
t(:cycle){[[1].cycle.size, [].cycle.size, [1,2].cycle(3).size, [1].cycle(-1).size]}
t(:upto){(2**62-2).upto(2**62+1).to_a}
t(:upto2){a=[];(2**62-2).upto(2**62+1){|x|a<<x};a}
t(:upto3){a=[];(2**62).upto(2**62+1){|x|a<<x};a}
t(:upto4){a=[];(2**62-2).upto(2**62-1){|x|a<<x};a}
t(:upto5){a=[];(2**62-2).upto(Float::INFINITY){|x|a<<x; break if a.size>3};a}
t(:upto6){a=[];(2**63-2).upto(2**63+1){|x|a<<x};a}
t(:upto7){a=[];(2**63).upto(1){|x|a<<x};a}
t(:downto){a=[];(-2**62+1).downto(-2**62-2){|x|a<<x};a}
t(:downto2){a=[];(-2**62+1).downto(-2**62){|x|a<<x};a}
t(:range){a=[];(2**62-2..).each{|x|a<<x; break if a.size>3};a}
t(:range2){a=[];(2**62-2..2**62+1).each{|x|a<<x};a}
class IV; def initialize; @a=1;@b=2;@c=3;end; private def instance_variables_to_inspect = [:@b,:@zz,:@a]; end
t(:iv){IV.new.inspect.partition(' ')[2]}
class IV2; def initialize; @a=1;end; private def instance_variables_to_inspect = []; end
t(:iv2){IV2.new.inspect.partition(' ')[2]}
class IV3; def initialize; @a=1;end; private def instance_variables_to_inspect = nil; end
t(:iv3){IV3.new.inspect.partition(' ')[2]}
class IV4; def initialize; @a=1;end; private def instance_variables_to_inspect = 3; end
t(:iv4){IV4.new.inspect.partition(' ')[2]}
class AL; def a;end; alias b a; end
t(:orig){[AL.instance_method(:b).original_name, AL.new.method(:b).original_name, AL.instance_method(:a).original_name, AL.instance_method(:b).name]}
class Pb; private def z(*)=1; end
t(:ps){begin; Pb.new.public_send(:z,1,a: 2); rescue NoMethodError=>e; [e.args,e.name]; end}
t(:empty){h={}; [1,**h]}
t(:empty2){h={a: 1}; [1,**h]}
t(:blk){[proc{|a=1,*b|[a,b]}.call([5,6]), proc{|a=1,b=2,*c|[a,b,c]}.call([5,6]), proc{|a,*b|[a,b]}.call([5,6]), proc{|*a,b|[a,b]}.call([5,6]), proc{|a=1,*b,c|[a,b,c]}.call([5,6]), proc{|a=1,*b,k: 2|[a,b,k]}.call([5,6])]}
`, `group_by: {[3, 1] => [[3, 1]], [1, 2] => [[1, 2]]}
group_by2: {1 => [[3, 1]], 2 => [[1, 2]]}
sort_by: [[1, 2], [3, 1]]
sort_by2: [[3, 1], [1, 2]]
min_by: [1, 2]
max_by: [3, 1]
minmax_by: [[1, 2], [3, 1]]
partition: [[], [[3, 1], [1, 2]]]
hgroup: {[:a, 1] => [[:a, 1]]}
hmin: [:b, 1]
inject: NoMethodError: private method 'puts' called for an instance of Integer
inject2: NoMethodError: undefined method 'nope' for an instance of Integer
chomp: "a"
chomp2: ["a", "a\n", "a", "a", "a", "a"]
para: ["a\r\n\r\n", "b\n\n", "c"]
para2: ["a", "b", "c"]
excnil: #<RuntimeError: RuntimeError>
excempty: RuntimeError
excnl: #<RuntimeError:"a\nb">
excnone: #<RuntimeError: RuntimeError>
excsame: #<RuntimeError: RuntimeError>
excsym: ["a", #<RuntimeError: a>, "4", "#<RuntimeError: [1]>"]
hash: {"+": 4, a: 1, "a b": 2, a?: 1, "a=": 2, "[]": 3, "@a": 1, A: 2, nil: 3, "!": 1}
incl: TypeError: wrong argument type Integer (expected Module)
ext: TypeError: wrong argument type Integer (expected Module)
prep: TypeError: wrong argument type Integer (expected Module)
step3: [[1.0, 1.3, 1.6, 1.9, 2.2], [0.0, 0.1, 0.2, 0.30000000000000004, 0.4, 0.5, 0.6000000000000001, 0.7000000000000001, 0.8, 0.9, 1.0], 10]
cycle: [Infinity, 0, 6, 0]
upto: [4611686018427387902, 4611686018427387903, 4611686018427387904, 4611686018427387905]
upto2: [4611686018427387902, 4611686018427387903, 4611686018427387904, 4611686018427387905]
upto3: [4611686018427387904, 4611686018427387905]
upto4: [4611686018427387902, 4611686018427387903]
upto5: [4611686018427387902, 4611686018427387903, 4611686018427387904, 4611686018427387905]
upto6: [9223372036854775806, 9223372036854775807, 9223372036854775808, 9223372036854775809]
upto7: []
downto: [-4611686018427387903, -4611686018427387904, -4611686018427387905, -4611686018427387906]
downto2: [-4611686018427387903, -4611686018427387904]
range: [4611686018427387902, 4611686018427387903, 4611686018427387904, 4611686018427387905]
range2: [4611686018427387902, 4611686018427387903, 4611686018427387904, 4611686018427387905]
iv: "@a=1, @b=2>"
iv2: ""
iv3: "@a=1>"
iv4: TypeError: Expected #instance_variables_to_inspect to return an Array or nil, but it returned Integer
orig: [:a, :a, :a, :b]
ps: [[1, {a: 2}], :z]
empty: [1]
empty2: [1, {a: 1}]
blk: [[[5, 6], []], [5, 6, []], [5, [6]], [[5], 6], [5, [], 6], [[5, 6], [], 2]]
`},
	{"paragraphs-and-messages", `
["a\r\n\r\n\r\nb", "a\n\r\nb\r\n\nc", "\n\na\n\n", "\r\n\r\na", "a\n\n\n", "a\r\n", "a\r\n\r\n\n\nb\n", "\n", "a\n\n\r\n\nb"].each { |s| p [s.each_line("").to_a, s.each_line("", chomp: true).to_a] }
e = RuntimeError.new(m = "x"); p e.message.equal?(m)
class E2 < StandardError; def to_s = "tt\n"; end
class E3 < StandardError; def to_s = ""; end
p E2.new, E3.new
p({"+": 1, "@a": 1, "$a": 1, "a=": 1, "a?": 1, A: 1, "[]": 1, "": 1})
`, `[["a\r\n\r\n", "b"], ["a", "b"]]
[["a\n\r\n", "b\r\n\n", "c"], ["a", "b", "c"]]
[["\n\n", "a\n\n"], ["", "a"]]
[["\r\n\r\n", "a"], ["", "a"]]
[["a\n\n"], ["a"]]
[["a\r\n"], ["a\r\n"]]
[["a\r\n\r\n", "b\n"], ["a", "b\n"]]
[["\n"], ["\n"]]
[["a\n\n", "b"], ["a", "b"]]
true
#<E2:"tt\n">
E3
{"+": 1, "@a": 1, "$a": 1, "a=": 1, a?: 1, A: 1, "[]": 1, "": 1}
`},
	// the __helpers mrblib calls (mrblib_helpers.go)
	{"mrblib-c-helpers", `
s = [0.1, 0.2, 0.3]
p s.sum, s.each.sum, s.each_slice(1).sum { |a,| a }, [1, 2**62, 0.5].each.sum, [3, 0.1r].each.sum
p (0.0..1.0).step(0.25).to_a, (0.0...1.0).step(0.25).to_a, (1.0..).step(0.5).first(3), (1.0..2.0).step(Float::INFINITY).to_a
p 1.0.step(3.0, 0.5).to_a, 3.0.step(1.0, -0.5).to_a, 1.0.step(by: 0.5).first(3), 1.0.step(2.0, Float::INFINITY).to_a
a = [1, 2, 3, 4, 5, 6]; a.keep_if(&:even?); p a
a = [1, 2, 3, 4]; begin; a.delete_if { |x| raise "x" if x == 3; true }; rescue => e; end; p a
p({a: 1, b: [2]}.hash == {b: [2], a: 1}.hash, {a: 1}.hash == {a: 2}.hash)
p "aéb".each_char.to_a, "a,b,,c".each_line(",").to_a, [1, 2].cycle.size, [].cycle.size, [1].cycle(3).size
`, `0.6
0.6
0.6
4.611686018427388e+18
(31/10)
[0.0, 0.25, 0.5, 0.75, 1.0]
[0.0, 0.25, 0.5, 0.75]
[1.0, 1.5, 2.0]
[1.0]
[1.0, 1.5, 2.0, 2.5, 3.0]
[3.0, 2.5, 2.0, 1.5, 1.0]
[1.0, 1.5, 2.0]
[1.0]
[2, 4, 6]
[3, 4]
true
false
["a", "é", "b"]
["a,", "b,", ",", "c"]
Infinity
0
3
`},
	// a missing method called as a variable is an undefined local; super with another self
	{"vcall-and-super-self", `
class Q; def a = zzz; def b = zzz(); def c = self.zzz; end
class R; def method_missing(m, *) = m == :qq ? 7 : super; def respond_to_missing?(*) = true; def a = qq; def b = rr; def c = rr(); end
class N; def x = inner_missing; def inner_missing = other_thing; end
def dflt(a = bbb) = a
[-> { ccc }, -> { ccc() }, -> { self.ccc }, -> { dflt }, -> { Q.new.a }, -> { Q.new.b }, -> { Q.new.c }, -> { R.new.a }, -> { R.new.b }, -> { R.new.c }, -> { N.new.x }].each { |l|
  begin; p l.call; rescue NameError => e; p [e.class, e.message, e.name]; end
}
module M; def k(o) = o.instance_eval { super() }; def b(*a) = [1].map { super() }; end
class P1; def m(*a) = [:p1, a]; def k(*) = :pk; end
class C1 < P1
  def m(*a) = -> { super }
  def k(o, *a) = o.instance_eval { super() }
  def two(o) = [1].map { o.instance_exec { [2].map { m2 { super() } } } }
end
class I1 < P1; include M; end
class String; def m2 = yield; end
module N2; define_method(:q) { |*a| super(*a) }; end
D = Class.new(P1) { define_method(:m) { |*a| super(*a) } }
[-> { Object.new.instance_exec(&C1.new.m(1)) }, -> { C1.new.m(1).call }, -> { C1.new.k("s") }, -> { C1.new.k(C1.new) }, -> { C1.new.k(D.new) },
 -> { I1.new.k("s") }, -> { I1.new.k(I1.new) }, -> { D.new.m(4) }, -> { C1.new.two("s") },
 -> { M.instance_method(:b).bind_call("s") }, -> { N2.instance_method(:q).bind_call("s") }].each { |l|
  begin; p l.call; rescue NoMethodError, TypeError => e; p [e.class, e.message]; end
}
`, `[NameError, "undefined local variable or method 'ccc' for main", :ccc]
[NoMethodError, "undefined method 'ccc' for main", :ccc]
[NoMethodError, "undefined method 'ccc' for main", :ccc]
[NameError, "undefined local variable or method 'bbb' for main", :bbb]
[NameError, "undefined local variable or method 'zzz' for an instance of Q", :zzz]
[NoMethodError, "undefined method 'zzz' for an instance of Q", :zzz]
[NoMethodError, "undefined method 'zzz' for an instance of Q", :zzz]
7
[NameError, "undefined local variable or method 'rr' for an instance of R", :rr]
[NoMethodError, "undefined method 'rr' for an instance of R", :rr]
[NameError, "undefined local variable or method 'other_thing' for an instance of N", :other_thing]
[TypeError, "self has wrong type to call super in this context: Object (expected C1)"]
[:p1, [1]]
[TypeError, "self has wrong type to call super in this context: String (expected C1)"]
:pk
[TypeError, "self has wrong type to call super in this context: D (expected C1)"]
[TypeError, "self has wrong type to call super in this context: String (expected I1)"]
:pk
[:p1, [4]]
[TypeError, "self has wrong type to call super in this context: String (expected C1)"]
["s"]
[NoMethodError, "super: no superclass method 'q' for an instance of String"]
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
		ruby = filepath.Join(home, ".local/share/mise/installs/ruby/4.1/bin/ruby")
	}
	if _, err := os.Stat(ruby); err != nil {
		t.Skipf("MRI 4.1 not found at %s (set RUBY)", ruby)
	}
	ours := map[string]bool{
		"interpolated-string-source-encoding": true, // calls a function of oruby's own
		"vcall-and-super-self":                true, // MRI names a module's super by the class after it
	}
	for _, tc := range runTests {
		if ours[tc.name] {
			continue
		}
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
// exit gives its status quietly; an exit in a handler sets the status; an
// error in a handler is reported as an uncaught one is.
func TestProgramExit(t *testing.T) {
	for _, tc := range []struct {
		src, out, errHas string
		code             int
	}{
		{`at_exit { puts "ae1" }; at_exit { puts "ae2" }; raise "boom"`, "ae2\nae1\n", "boom (RuntimeError)", 1},
		{`at_exit { puts "ae" }; exit 4`, "ae\n", "", 4},
		{"x = 41\nat_exit { puts x + 1 }\nputs \"main\"", "main\n42\n", "", 0},
		// finalizers run at exit after the at_exit handlers, with the object's
		// id (Ferrum stops Chrome so); an undefined one does not
		{"o = Object.new; ObjectSpace.define_finalizer(o, proc { |id| puts \"fin #{id == o.object_id}\" })\nx = Object.new; ObjectSpace.define_finalizer(x) { puts \"never\" }; ObjectSpace.undefine_finalizer(x)\nat_exit { puts \"ae\" }; puts \"main\"", "main\nae\nfin true\n", "", 0},
		{`at_exit { exit 7 }; puts "main"`, "main\n", "", 7},
		// an error in a handler is printed with its backtrace (MRI:
		// "ae.rb:1:in 'Object#f': late (ArgumentError)", then
		// "\tfrom ae.rb:2:in 'block in <main>'")
		{"def f = raise(ArgumentError, \"late\")\nat_exit { f }\nputs \"main\"", "main\n", ": late (ArgumentError)\n\tfrom ", 1},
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
	if bt.Type() != MrbTTArray || len(bt.ary().slice()) < 2 || !strings.Contains(bt.ary().slice()[0].String(), "t.rb:1") {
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
			if got := ir.decoded(mrb).insns[4].op(); got != opMovePair {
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
	if op := irMove.decoded(mrb).insns[1].op(); op != OpRETURN {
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
	if op := irTrue.decoded(mrb).insns[0].op(); op != OpRETTRUE {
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
	if op := irJump.decoded(mrb).insns[2].op(); op != OpLOADFALSE {
		t.Fatalf("jumped target coalesced unexpectedly: %v", op)
	}
	v, err = mrb.RunIrep(irJump)
	if err != nil || !v.IsNil() {
		t.Fatalf("irJump = (%v, %v), want nil", v, err)
	}
}

// TestProcBinding: Proc#binding is the frame the block was made in, its
// locals readable and writable through the Binding (MRI 4.1's output).
// Interpreted only: a compiled block has no bytecode, so its binding has
// its self and no locals.
func TestProcBinding(t *testing.T) {
	got, err := run(t, `class Counter
  def make
    total = 10
    tag = :c
    blk = proc { |x| inner = x }
    [blk, blk.binding]
  end
end
blk, b = Counter.new.make
p b.receiver.class, b.local_variables.sort, b.local_variable_get(:total), b.local_variable_defined?(:inner)
b.local_variable_set(:total, 11)
p b.local_variable_get(:total)
def outer_m(&blk) = blk.binding
y = 5
bb = outer_m { y + 1 }
p bb.local_variable_get(:y), bb.receiver.equal?(self)
p method(:puts).to_proc.binding.class
`)
	want := `Counter
[:blk, :tag, :total]
10
false
11
5
true
Binding
`
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}

// TestKernelConversionHelpers: Kernel.__responds?, __cname and __to_int, the
// helpers the Ruby libraries shared with the cgo build call (io_methods.rb),
// answer as the cgo build's core_ext/00_convert.rb (bin/oruby's output).
func TestKernelConversionHelpers(t *testing.T) {
	got, err := run(t, `class RTM; def respond_to_missing?(m, p = false) = m == :to_path; end
b = BasicObject.new
p Kernel.__responds?(1, :+), Kernel.__responds?(RTM.new, :to_path), Kernel.__responds?(RTM.new, :x), Kernel.__responds?(b, :__id__), Kernel.__responds?(b, :zz)
p Kernel.__cname(nil), Kernel.__cname(1), Kernel.__cname(b)
p Kernel.__to_int(5), Kernel.__to_int(5.9), Kernel.__to_int(-2.5), Kernel.__to_int(2**70)
p((Kernel.__to_int("x") rescue [$!.class, $!.message]))
p((Kernel.__to_int(Float::NAN) rescue [$!.class, $!.message]))
`)
	want := `true
true
false
true
false
"nil"
Integer
BasicObject
5
5
-2
1180591620717411303424
[TypeError, "no implicit conversion of String into Integer"]
[FloatDomainError, "NaN"]
`
	if err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}
}
