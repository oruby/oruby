package core_ext

import (
	"testing"

	"github.com/oruby/oruby"
)

func TestFastIterEdgeCases(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	tests := []struct {
		name string
		code string
	}{
		{
			name: "array_basic_iterators",
			code: `
a = [1, 2, 3, 4, 5]
sum = 0
r = a.each { |x| sum += x }
raise "each ret" unless r.equal?(a) && sum == 15
raise "each 0" unless begin; c = 0; a.each { c += 1 }; c; end == 5
raise "map" unless a.map { |x| x * 2 } == [2, 4, 6, 8, 10]
raise "select" unless a.select { |x| x.even? } == [2, 4]
raise "reject" unless a.reject { |x| x.even? } == [1, 3, 5]
raise "partition" unless a.partition { |x| x.even? } == [[2, 4], [1, 3, 5]]
raise "find" unless a.find { |x| x > 3 } == 4
raise "find nil" unless a.find { |x| x > 99 }.nil?
raise "count" unless a.count { |x| x >= 3 } == 3
raise "any?" unless a.any? { |x| x == 4 } && !a.any? { |x| x == 9 }
raise "all?" unless a.all? { |x| x > 0 } && !a.all? { |x| x < 5 }
raise "none?" unless a.none? { |x| x < 0 } && !a.none? { |x| x == 1 }
ewi = []
a.each_with_index { |x, i| ewi << [x, i] }
raise "ewi" unless ewi == [[1, 0], [2, 1], [3, 2], [4, 3], [5, 4]]
ewo = a.each_with_object([]) { |x, acc| acc << x * 10 }
raise "ewo" unless ewo == [10, 20, 30, 40, 50]
slices = []
a.each_slice(2) { |s| slices << s }
raise "each_slice" unless slices == [[1, 2], [3, 4], [5]]
cons = []
a.each_cons(3) { |c| cons << c }
raise "each_cons" unless cons == [[1, 2, 3], [2, 3, 4], [3, 4, 5]]
raise "inject 0" unless a.inject { |m, x| m + x } == 15
raise "inject init" unless a.inject(10) { |m, x| m + x } == 25
true
`,
		},
		{
			name: "integer_and_range_iterators",
			code: `
t = []
5.times { |i| t << i }
raise "times" unless t == [0, 1, 2, 3, 4]
u = []
2.upto(5) { |i| u << i }
raise "upto" unless u == [2, 3, 4, 5]
d = []
5.downto(2) { |i| d << i }
raise "downto" unless d == [5, 4, 3, 2]
re = []
(1..4).each { |i| re << i }
raise "range each" unless re == [1, 2, 3, 4]
raise "range map" unless (1...5).map { |i| i * i } == [1, 4, 9, 16]
raise "range select" unless (1..6).select { |i| i.even? } == [2, 4, 6]
raise "range reject" unless (1..6).reject { |i| i.even? } == [1, 3, 5]
raise "range partition" unless (1..4).partition { |i| i.odd? } == [[1, 3], [2, 4]]
raise "range find" unless (1..10).find { |i| i == 7 } == 7
raise "range any" unless (1..5).any? { |i| i == 5 }
raise "range all" unless (1..5).all? { |i| i > 0 }
raise "range none" unless (1..5).none? { |i| i < 0 }
rewi = []
(10..12).each_with_index { |x, i| rewi << [x, i] }
raise "range ewi" unless rewi == [[10, 0], [11, 1], [12, 2]]
raise "range ewo" unless (1..3).each_with_object([]) { |x, o| o << x + 1 } == [2, 3, 4]
rs = []
(1..5).each_slice(2) { |s| rs << s }
raise "range slice" unless rs == [[1, 2], [3, 4], [5]]
true
`,
		},
		{
			name: "hash_iterators",
			code: `
h = { a: 1, b: 2, c: 3 }
pairs = []
h.each { |k, v| pairs << [k, v] }
raise "hash each 2" unless pairs == [[:a, 1], [:b, 2], [:c, 3]]
pairs1 = []
h.each { |p| pairs1 << p }
raise "hash each 1" unless pairs1 == [[:a, 1], [:b, 2], [:c, 3]]
ks = []
h.each_key { |k| ks << k }
raise "hash each_key" unless ks == [:a, :b, :c]
vs = []
h.each_value { |v| vs << v }
raise "hash each_value" unless vs == [1, 2, 3]
raise "hash select" unless h.select { |k, v| v >= 2 } == { b: 2, c: 3 }
raise "hash reject" unless h.reject { |k, v| v >= 2 } == { a: 1 }
true
`,
		},
		{
			name: "signatures_and_lambdas",
			code: `
raise "destructure" unless [[1, 2], [3, 4]].map { |a, b| a + b } == [3, 7]
raise "trailing comma" unless [[1, 2], [3, 4]].map { |a,| a } == [1, 3]
raise "opt arg" unless [1, 2].map { |a, b = 10| a + b } == [11, 12]
raise "rest arg" unless [1, 2].map { |*a| a } == [[1], [2]]
raise "array elem 1arg" unless [[1, 2], [3, 4]].map { |a| a } == [[1, 2], [3, 4]]
l1 = ->(x) { x * 2 }
out = []
[1, 2, 3].each(&l1)
[1, 2, 3].each { |x| out << x }
raise "lambda ok" unless out == [1, 2, 3]
err = nil
begin
  [1, 2].each(&->(x, y) { x + y })
rescue ArgumentError => e
  err = e
end
raise "lambda arity" unless err
true
`,
		},
		{
			name: "control_flow",
			code: `
raise "break" unless [1, 2, 3].each { |x| break x * 10 if x == 2 } == 20
raise "break nil" unless [1, 2, 3].each { |x| break if x == 2 }.nil?
raise "next" unless [1, 2, 3, 4].map { |x| next 0 if x.even?; x } == [1, 0, 3, 0]
raise "next nil" unless [1, 2].map { |x| next if x == 1; x } == [nil, 2]
raise "times break" unless 10.times { |i| break i if i == 4 } == 4
def ret_in_each
  [1, 2, 3].each { |x| return x * 100 if x == 2 }
  0
end
raise "return" unless ret_in_each == 200
redone = false
seen = []
[1, 2, 3].each do |x|
  seen << x
  if x == 2 && !redone
    redone = true
    redo
  end
end
raise "redo" unless seen == [1, 2, 2, 3]
res = [1, 2, 3].map do |x|
  begin
    raise "boom" if x == 2
    x
  rescue RuntimeError
    -1
  end
end
raise "rescue" unless res == [1, -1, 3]
ens = []
[1, 2, 3].each do |x|
  begin
    ens << [:b, x]
    break if x == 2
  ensure
    ens << [:e, x]
  end
end
raise "ensure" unless ens == [[:b, 1], [:e, 1], [:b, 2], [:e, 2]]
uncaught = false
begin
  [1, 2, 3].each { |x| raise "out" if x == 2 }
rescue RuntimeError => e
  uncaught = e.message == "out"
end
raise "uncaught" unless uncaught
true
`,
		},
		{
			name: "closures_and_local_reset",
			code: `
procs = []
[10, 20, 30].each { |x| procs << -> { x } }
raise "closure" unless procs.map(&:call) == [10, 20, 30]

seen = []
[1, 2, 3].each do |x|
  y ||= x
  seen << y
  y = 999
end
raise "local reset" unless seen == [1, 2, 3]

hprocs = []
{ a: 1, b: 2 }.each { |k, v| hprocs << -> { [k, v] } }
raise "hash closure" unless hprocs.map(&:call) == [[:a, 1], [:b, 2]]
true
`,
		},
		{
			name: "receiver_mutation_and_gc",
			code: `
a = ["x" * 10, "y" * 10, "z" * 10]
res = a.map do |x|
  s = x.dup
  x = nil
  GC.start
  s.upcase
end
raise "map gc" unless res == ["XXXXXXXXXX", "YYYYYYYYYY", "ZZZZZZZZZZ"]

a2 = ["one".dup, "two".dup, "three".dup]
sel = a2.select do |x|
  keep = x.length == 3
  x = nil
  GC.start
  keep
end
raise "select gc" unless sel == ["one", "two"]

a3 = [1, 2]
vis = []
a3.each do |x|
  vis << x
  a3 << 3 if x == 1
end
raise "mutate push" unless vis == [1, 2, 3]

a4 = ["aa".dup, "bb".dup]
fnd = a4.find do |x|
  ok = x == "bb"
  x = nil
  GC.start
  ok
end
raise "find gc" unless fnd == "bb"

a5 = ["p".dup, "q".dup, "r".dup]
inj = a5.inject("".dup) do |m, x|
  m = m + x
  x = nil
  GC.start
  m
end
raise "inject gc" unless inj == "pqr"
true
`,
		},
		{
			name: "own_each_and_huge_slices",
			code: `
own = [1, 2]
def own.each; yield 9; end
raise "own each_slice to_a" unless own.each_slice(1).to_a == [[9]]
raise "own each_slice map" unless own.each_slice(1).map { |x| x } == [[9]]
raise "own each_slice first" unless own.each_slice(1).map(&:first) == [9]
raise "own each to_a" unless own.to_enum.to_a == [9]
raise "own with_index" unless own.to_enum.with_index.to_a == [[9, 0]]
sub = Class.new(Array) { def each; yield 7; end }
raise "subclass" unless sub[1, 2].each_slice(1).to_a == [[7]]
[10**6, 10**15, 2**61].each do |n|
  r = []
  { a: 1 }.each_slice(n) { |x| r << x }
  raise "hash slice #{n}" unless r == [[[:a, 1]]]
  raise "slice #{n}" unless [1, 2].each_slice(n).to_a == [[1, 2]] && (1..2).each_slice(n).map(&:last) == [2]
end
h = (0...1500).to_h { |i| [i, i] }
raise "large slices" unless h.each_slice(1100).map(&:size) == [1100, 400]
true
`,
		},
		{
			name: "enumerators",
			code: `
a = %w[a b c]
raise "to_a" unless a.each.to_a == a && !a.each.to_a.equal?(a) && 3.times.to_a == [0, 1, 2] && (1..3).each.to_a == [1, 2, 3]
raise "slice" unless a.each_slice(2).to_a == [%w[a b], %w[c]] && (1..5).each_slice(2).to_a == [[1, 2], [3, 4], [5]]
raise "cons" unless a.each_cons(2).to_a == [%w[a b], %w[b c]] && (1..4).each_cons(3).to_a == [[1, 2, 3], [2, 3, 4]] && a.each_cons(4).to_a == []
raise "map" unless a.each.map { |x| x * 2 } == %w[aa bb cc] && 3.times.map { |x| x + 1 } == [1, 2, 3]
raise "slice map" unless a.each_slice(2).map(&:last) == %w[b c] && (1..5).each_slice(2).map(&:first) == [1, 3, 5]
raise "slice map blk" unless a.each_slice(2).map { |x, y| [y, x] } == [%w[b a], [nil, "c"]]
raise "cons map" unless (1..4).each_cons(2).map(&:sum) == [3, 5, 7]
raise "map wi" unless a.map.with_index(1) { |x, i| x * i } == %w[a bb ccc] && (5..6).map.with_index { |x, i| [x, i] } == [[5, 0], [6, 1]]
raise "each wi" unless a.each.with_index { |x, i| }.equal?(a)
raise "wi destructured" unless [[1, 2]].map.with_index { |(x, y), i| [x, y, i] } == [[1, 2, 0]]
raise "wi large" unless [1, 2].map.with_index(2**62 - 1) { |x, i| i } == [2**62 - 1, 2**62]
raise "wi symbol" unless [1, 2].map.with_index(5, &:+) == [6, 8]
e = a.each
e.next
raise "stepped" unless e.to_a == a && e.next == "b" && e.map { |x| x } == a && e.next == "c"
class Enumerator
  alias test_each each
  def each(*) = yield(:own)
end
own = [a.each.to_a, a.each.map { |x| x }]
class Enumerator
  alias each test_each
end
raise "own Enumerator#each" unless own == [[:own], [:own]]
true
`,
		},
		{
			name: "struct_accessors",
			code: `
s = Struct.new(:x, :y)
v = s.new(1, 2)
raise "get" unless [v.x, v.y] == [1, 2]
v.y = "n"
raise "set" unless v.y == "n" && v.dup.tap { |d| d.y = 0 }.y == 0 && v.y == "n"
v.freeze
raise "frozen" unless begin; v.x = 3; rescue FrozenError; :frozen; end == :frozen
sub = Class.new(s) { def x = super * 2; def y=(o); super(o + 1); end }
w = sub.new(3, 4)
w.y = 1
raise "super" unless [w.x, w.y] == [6, 2]
raise "arity" unless begin; w.y(1); rescue ArgumentError; :arity; end == :arity
o = Struct.new(:m, :n) { alias_method :m, :size; attr_writer :n }
u = o.new(8, 9)
u.n = 5
raise "own accessors" unless [u.m, u.n, u.size, u.to_a] == [2, 9, 2, [8, 9]]
true
`,
		},
		{
			name: "source_changed_by_the_block",
			code: `
own = [1, 2]
def own.each; yield 9; end
r = []
own.each_cons(1) { |x| r << x }
raise "own each_cons" unless r == [[9]] && own.each_cons(1).to_a == [[9]] && own.each_cons(1).map(&:first) == [9]
a = [1, 2, 3]
r = []
a.each_cons(2) { |w| r << w.dup; a[1] = 9; w[0] = :mine }
raise "each_cons window #{r}" unless r == [[1, 2], [2, 3]]
own = Class.new(Array) { def each; yield 9; end }[1, 2]
f = -> { [own.select { |x| x > 1 }, own.reject { |x| x > 1 }] }
raise "own select" unless f.() == [[2], [1]] && Fiber.new(&f).resume == [[2], [1]]
a = [1, 2, 3]
raise "each_cons map" unless a.each_cons(2).map { |w| a[1] = 9; w.sum } == [3, 5]
a = [0]
r = []
a.each_slice(2) { |w| r << w; a << 5 if a.size < 3 }
raise "each_slice growing #{r}" unless r == [[0], [5], [5]]
true
`,
		},
		{
			name: "hash_changed_by_the_block",
			code: `
key = Class.new do
  attr_reader :i
  def initialize(i) = @i = i
  def hash
    $hashed << @i
    raise "hash" if $hash_raises
    @i.hash
  end
  def eql?(o) = @i == o.i
end
$hashed = []
$hash_raises = false
[3, 40].each do |n|
  h = (1..n).to_h { |i| [key.new(i), i] }
  $hashed = []
  h.each { |k, v| h[k] = -v }
  raise "one #hash a store: #{$hashed}" unless $hashed == (1..n).to_a && h.values == (1..n).map { |i| -i }
  $hashed = []
  r = []
  h.each { |k, v| r << v; h[k] = 0 if v == -1 }
  raise "none to go on: #{$hashed}" unless $hashed == [1]
  $hashed = []
  Fiber.new { h.each { |k, v| h[k] = v }; h.each_value { }; h.each_key { } }.resume
  raise "in a Fiber: #{$hashed}" unless $hashed == (1..n).to_a
  raise "values" unless r == (1..n).map { |i| -i }
  ks = h.keys
  h.delete(ks[0])
  r = []
  h.each { |k, v| r << k.i; h.delete(ks[2]) if k.i == 2; h[ks[1]] = :new }
  raise "deleted #{r}" unless r == [2, *(4..n)]
  raise "stored" unless h[ks[1]] == :new && h.size == n - 2
  h.each { |k, v| h.clear }
  raise "cleared" unless h.empty?
end
h = { a: 1, b: 2 }
raise "add" unless begin; h.each { h[:c] = 3 }; rescue => e; e.message; end == "can't add a new key into hash during iteration"
h.each { |k, v| h.merge!(b: 5) }
raise "merge!" unless h == { a: 1, b: 5 }
def no_block = yield
raise "yield" unless begin; no_block; rescue LocalJumpError => e; e.message; end == "no block given (yield)"
true
`,
		},
		{
			name: "nested_and_recursive",
			code: `
def rec_sum(ary, depth)
  return 0 if depth == 0
  s = 0
  ary.each { |x| s += x + rec_sum([1], depth - 1) }
  s
end
raise "rec_sum" unless rec_sum([10, 20], 2) == 32
pairs = []
[1, 2].each { |a| [3, 4].each { |b| pairs << [a, b] } }
raise "nested" unless pairs == [[1, 3], [1, 4], [2, 3], [2, 4]]
true
`,
		},
		{
			name: "empty_and_fixnum_limits",
			code: `
raise "empty each" unless [].each { raise "no" } == []
raise "empty map" unless [].map { raise "no" } == []
raise "empty select" unless [].select { raise "no" } == []
raise "empty reject" unless [].reject { raise "no" } == []
raise "empty partition" unless [].partition { raise "no" } == [[], []]
raise "empty find" unless [].find { raise "no" }.nil?
raise "empty count" unless [].count { raise "no" } == 0
raise "empty inject" unless [].inject { raise "no" }.nil?
raise "empty inject init" unless [].inject(42) { raise "no" } == 42
raise "empty times" unless 0.times { raise "no" } == 0
raise "neg times" unless -3.times { raise "no" } == -3
max_fix = (1 << 62) - 1
min_fix = -(1 << 62)
u = []
(max_fix - 1).upto(max_fix) { |i| u << i }
raise "upto max" unless u == [max_fix - 1, max_fix]
d = []
(min_fix + 1).downto(min_fix) { |i| d << i }
raise "downto min" unless d == [min_fix + 1, min_fix]
true
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v, err := mrb.Eval(tc.code)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !v.Bool() {
				t.Fatalf("expected true, got %v", v)
			}
		})
	}
}

// TestFastIterInterrupted runs every kind of loop with a TracePoint enabled,
// and with a deadline running, at its second block call: the rest of the loop
// then runs outside the hot VM (oruby_vm_iter_finish_handoff) and must give
// what the undisturbed loop does.
func TestFastIterInterrupted(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	v, err := mrb.Eval(`
$lines = 0
TP = TracePoint.new(:line) { $lines += 1 }
$bad = []
def s(x) = "v#{x}".dup
def hk(i)
  $c += 1
  TP.enable if $c == 2 && $m == 1
  GC.start if $c == 3
  i
end
def t(n)
  r = [0, 1].map do |m|
    $m = m
    $c = 0
    begin
      yield
    ensure
      TP.disable
    end
  end
  $bad << [n, *r] unless r[0] == r[1] && $c > 1
end
def a = [s(1), s(2), s(3), s(4)]
def h = { s(1) => s(5), s(2) => s(6), s(3) => s(7) }
t("each"){r=[];a.each{|x| hk 1; r<<x}; r}
t("times"){r=[];4.times{|x| hk 1; r<<x}; r}
t("upto"){r=[];1.upto(4){|x| hk 1; r<<x}; r}
t("downto"){r=[];4.downto(1){|x| hk 1; r<<x}; r}
t("map"){a.map{|x| hk 1; x+"m"}}
t("select"){a.select{|x| hk 1; r=x>"v1"; x=nil; r}}
t("reject"){a.reject{|x| hk 1; r=x>"v2"; x=nil; r}}
t("partition"){a.partition{|x| hk 1; r=x>"v2"; x=nil; r}}
t("find"){a.find{|x| hk 1; r=x=="v3"; x=nil; r}}
t("find2"){a.find{|x| r=x=="v2"; x=nil; hk 1; r}}
t("count"){a.count{|x| hk 1; x>"v1"}}
t("any"){[a.any?{|x| hk 1; x=="v3"}, a.all?{|x| x<"v3"}, a.none?{|x| x=="v9"}]}
t("all"){a.all?{|x| hk 1; x<"v3"}}
t("none"){a.none?{|x| hk 1; x=="v9"}}
t("ewi"){r=[];a.each_with_index{|x,i| hk 1; r<<[x,i]}; r}
t("ewo"){a.each_with_object([]){|x,o| hk 1; o<<x}}
t("slice"){r=[];a.each_slice(3){|x| hk 1; r<<x}; r}
t("slice1"){r=[];a.each_slice(1){|x| hk 1; r<<x}; r}
t("cons"){r=[];a.each_cons(2){|x| hk 1; r<<x}; r}
t("inject"){a.inject{|m,x| hk 1; m+x}}
t("inject0"){a.inject(s(0)){|m,x| hk 1; m+x}}
t("rmap"){(1..4).map{|x| hk 1; s(x)}}
t("rsel"){(1..4).select{|x| hk 1; x>1}}
t("rrej"){(1...5).reject{|x| hk 1; x>2}}
t("rpart"){(1..4).partition{|x| hk 1; x>2}}
t("rfind"){(1..4).find{|x| hk 1; x==3}}
t("rany"){[(1..4).any?{|x| hk 1; x==9},(1..4).all?{|x| x<9}]}
t("rall"){(1..4).all?{|x| hk 1; x<3}}
t("rewi"){r=[];(1..4).each_with_index{|x,i| hk 1; r<<[x,i]}; r}
t("rewo"){(1..4).each_with_object([]){|x,o| hk 1; o<<s(x)}}
t("rslice"){r=[];(1..7).each_slice(2){|x| hk 1; r<<x}; r}
t("reach"){r=[];(1..4).each{|x| hk 1; r<<x}; r}
t("hash"){r=[];h.each{|k,v| hk 1; r<<k+v}; r}
t("hash1"){r=[];h.each{|k| hk 1; r<<k}; r}
t("hkey"){r=[];h.each_key{|k| hk 1; r<<k}; h.each_value{|k| r<<k}; r}
t("hval"){r=[];h.each_value{|k| hk 1; r<<k}; r}
t("hsel"){h.select{|k,v| hk 1; r=v>"v5"; k=v=nil; r}}
t("hrej"){h.reject{|k,v| hk 1; r=v>"v5"; k=v=nil; r}}
t("smap"){a.each_slice(1).map{|x| hk 1; x+x}}
t("rsmap"){(1..7).each_slice(2).map{|x| hk 1; x+[0]}}
t("mwi"){a.map.with_index(3){|x,i| hk 1; [x,i]}}
t("rmwi"){(1..4).map.with_index(3){|x,i| hk 1; [x,i]}}
t("break"){a.each{|x| hk 1; break x if x=="v3"}}
t("brk hook"){a.each{|x| hk 1; break x if x=="v2"}}
t("raise"){a.map{|x| begin; hk 1; raise "q" if x=="v2"; x; rescue; :r; end}}
def rt; a.each{|x| hk 1; return x if x=="v2"}; end
t("return"){rt}
t("nest"){a.map{|x| (1..3).map{|y| hk 1; x+y.to_s}}}
t("clos"){ps=[]; a.each{|x| hk 1; z=s(x); ps<<->{z<<x}}; ps.map(&:call)}
t("local"){r=[]; 4.times{|i| hk 1; q=i if i==0; r<<q}; r}
raise "the TracePoint never ran" if $lines == 0
$bad.inspect
`)
	if err != nil {
		t.Fatal(err)
	}
	if got := v.String(); got != "[]" {
		t.Errorf("[loop, undisturbed, interrupted]: %s", got)
	}
}

// TestFastIterTwoStates: each state's Enumerators keep their fast paths, and
// their own redefinitions, whatever another state does.
func TestFastIterTwoStates(t *testing.T) {
	first := oruby.MrbOpen()
	defer first.Close()
	second := oruby.MrbOpen()
	if _, err := second.Eval(`class Enumerator; def each(*) = yield(:second); end`); err != nil {
		t.Fatal(err)
	}
	for i, mrb := range []*oruby.MrbState{second, first} {
		v, err := mrb.Eval(`[1, 2].each_slice(1).to_a.inspect`)
		want := []string{"[:second]", "[[1], [2]]"}[i]
		if err != nil || v.String() != want {
			t.Errorf("state %d: %v, %v, want %s", i, v, err, want)
		}
		if i == 0 {
			second.Close()
		}
	}
}

// TestTraceEnabledMidway: a TracePoint enabled while code runs in the hot VM
// moves it to the hooked one without losing the jump or call it is at. Each
// case has a state of its own: once moved, a frame stays in the hooked VM.
func TestTraceEnabledMidway(t *testing.T) {
	run := func(name, code, want string) {
		t.Helper()
		mrb := oruby.MrbOpen()
		defer mrb.Close()
		v, err := mrb.Eval(code)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		} else if got := v.String(); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
	run("rescue clause", `
def f(tp)
  [1].each { tp.enable; raise "q" }
rescue ArgumentError
  "ArgumentError"
rescue RuntimeError
  "RuntimeError"
end
tp = TracePoint.new(:line) { }
begin
  f(tp)
ensure
  tp.disable
end`, "RuntimeError")
	run("rescue modifier", `
tp = TracePoint.new(:line) { }
r = ([1].map { tp.enable; raise "q" } rescue $!.message)
tp.disable
r`, "q")
	run("GC in the handler while an exception is pending", `
tp = TracePoint.new(:line) { 3.times { GC.start; Array.new(3000) { Object.new } } }
r = 20.times.map { |i| begin; [1].each { tp.enable; raise "q#{i}" }; rescue => e; e.message; end }
tp.disable
r = (([1].map { tp.enable; raise "z" }) rescue $!.inspect); tp.disable
r`, "#<RuntimeError: z>")
	// another thread enables it wherever the loop is when it gets its turn
	for i := 0; i < 6; i++ {
		run("from a thread", `
def add(a, b) = a + b
tp = TracePoint.new(:class) { }
on = false
th = Thread.new { sleep 0.001; tp.enable; on = true }
s = i = n = 0
until on && n > 50
  if i.odd? then s = add(s, i) else s = add(s, 1) end
  i = add(i, 1)
  n += 1 if on
end
th.join
tp.disable
want = (i / 2) * (i / 2) + (i + 1) / 2
(s == want).to_s`, "true")
	}
}
