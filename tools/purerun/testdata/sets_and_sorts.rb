# sort_by, Set, Range#===, rotate, transpose and JSON.generate have shortcuts
# for plain values (go-fast.c, gem/json): the answers, the order, the errors
# and what a class of the program's own sees stay Ruby's.
require "json"

class Rnd
  def initialize(seed) = @s = seed
  def n(k)
    @s = (@s * 1103515245 + 12345) & 0x7fffffff
    (@s >> 8) % k
  end
end

class Cmp
  attr_reader :v
  def initialize(v) = @v = v
  def <=>(other) = (@v <=> other.v) * 2.5
end
class BadCmp
  def <=>(other) = "x"
end

t("sort_by mixed") { [1, "a"].sort_by { _1 } }
t("sort_by mixed 2") { ["a", 1].sort_by { _1 } }
t("sort_by nil") { [1, nil].sort_by { _1 } }
t("sort_by arrays nil") { [[1], [nil]].sort_by { _1 } }
t("sort_by NaN") { [1.0, Float::NAN].sort_by { _1 } }
t("sort_by class") { [Object, 1].sort_by { _1 } }
t("sort_by hash mixed") { { a: 1, b: "x" }.sort_by { |_, v| v } }
t("sort_by float <=>") { [3, 1, 2].sort_by { Cmp.new(_1) } }
t("sort_by bad <=>") { [BadCmp.new, BadCmp.new].sort_by { _1 } }
t("sort_by &") { %w[bb a ccc].sort_by(&:size) }
t("sort_by array keys") { [3, 1, 2].sort_by { |x| [x % 2, x] } }
t("sort_by hash") { { b: 1, a: 2 }.sort_by { |k, _| k } }
t("sort_by range") { (1..5).sort_by { -_1 } }
t("sort_by int and float") { [1, 2.5, 2].sort_by { -_1 } }
t("sort_by big") { [2**70, 1, -2**70, 2**62].sort_by { _1 } }
t("sort_by! frozen") { [1, 2].freeze.sort_by! { _1 } }
t("sort_by pair 2") { [[2, :a], [1, :b]].sort_by { |a, _| a } }
t("sort_by pair 1") { [[2, :a], [1, :b]].sort_by { |a| a } }
t("sort_by break") { [3, 1].sort_by { break :out } }
t("sort_by clears") { a = [3, 2, 1]; [a.sort_by { |x| a.clear; x }, a] }
t("sort_by fiber") { Fiber.new { [3, 1, 2].sort_by { -_1 } }.resume }
t("sort_by fiber mixed") { Fiber.new { [3, "a"].sort_by { _1 } }.resume }
t("sort_by raise in <=>") { [1, 2, 3].sort_by { |x| Class.new { define_method(:<=>) { |_| raise "no" } }.new } }
t("sort_by empty") { [[].sort_by { 1 }, [7].sort_by { nil }, {}.sort_by { 1 }] }

[2, 7, 8, 9, 16, 17, 40, 333].each do |n|
  r = Rnd.new(n)
  a = Array.new(n) { r.n(1000) - 500 }.uniq
  t("sorted ints #{n}") { a.sort_by { _1 } == a.sort && a.sort_by { -_1 } == a.sort.reverse }
  t("sorted strings #{n}") { a.map(&:to_s).sort_by { _1 } == a.map(&:to_s).sort }
  t("sorted floats #{n}") { a.sort_by { _1 / 3.0 } == a.sort }
  t("sorted objects #{n}") { a.sort_by { Cmp.new(_1) } == a.sort }
  t("sorted arrays #{n}") { a.sort_by { [_1 / 10, -_1] }.sum { _1 * 3 } }
  t("sorted presorted #{n}") { a.sort.sort_by { _1 } == a.sort }
end

t("rotate") { [[1, 2, 3].rotate, [1, 2, 3].rotate(-1), [1, 2, 3].rotate(7), [1, 2, 3].rotate(-7), [].rotate(3), [1].rotate(0)] }
t("rotate String") { [1].rotate("a") }
t("rotate Float") { [1, 2, 3].rotate(1.9) }
t("rotate subclass") { Class.new(Array).new([1, 2]).rotate.class }
t("rotate copy") { a = [1, 2]; b = a.rotate(0); b << 3; [a, b] }
t("transpose") { [[[1, 2], [3, 4], [5, 6]].transpose, [[], []].transpose, [].transpose, [["a"]].transpose] }
t("transpose size") { [[1], [2, 3]].transpose }
t("transpose size 2") { [[1, 2], [3]].transpose }
t("transpose other") { [1].transpose }
t("transpose to_ary") { o = Object.new; def o.to_ary = [1, 2]; [[3, 4], o].transpose }

t("range ===") { [(1..5) === 3, (1..5) === 5.5, (1...5) === 5, (1..) === 7, (..5) === 7, (1.0..2.0) === 1.5, (1.0...2.0) === 2.0] }
t("range === strings") { [("a".."f") === "c", ("a".."f") === "cc", ("a"..."f") === "f", ("a".."f") === 1, ("a"..) === "b"] }
t("range === others") { [(1..5) === nil, (1..5) === 2**70, (nil..nil) === 1, (1..5) === 3r, (1..2**70) === 5] }
t("range include?") { [(1..5).include?(2.5), (1..5).include?(5), (1...5).member?(5), ("a".."f").include?("cc"), ("a".."zz").include?("cc"), (..3).include?(4)] }
t("range cover?") { [(1..5).cover?(2..3), (1..5).cover?(6), ("a".."f").cover?("cc"), (1..5).cover?(1.5)] }

s = Set[1, 2]
t("set ops") { [s | [3], s + Set[0], s & [2, 1], Set[3, 1, 2] & Set[2, 3], Set[1, 2, 3] - [2], Set[1, 2] ^ Set[2, 3]] }
t("set op hash") { [s | { 3 => 4 }, s & (1..1), s - (2..9)] }
t("set op bad") { s | 3 }
t("set op range") { (s | (4..5)).to_a }
t("set eq") { [s == Set[2, 1], s == { 1 => 1 }, s == Set[1], s.eql?(Set[1, 2]), s == Set[1, 3], Set[1.0] == Set[1]] }
t("set rel") { [Set[1] <= s, s <= Set[1], s >= Set[1], Set[] <= Set[], s < s, s > Set[2], s.intersect?(Set[2, 3]), s.disjoint?(Set[3])] }
t("set rel bad") { Set[1] <= [1] }
t("set include") { [Set[1.0].include?(1), Set["a"].include?("a"), Set[nil].include?(nil), s === 2, Set[[1]].member?([1])] }
t("set keys frozen") { [Set["a"].first.frozen?, Set.new([+"a"]).first.frozen?, (Set[] | [+"b"]).first.frozen?] }
t("set frozen") { Set[1].freeze.merge([2]) }
t("set frozen add") { Set[1].freeze << 2 }
t("set frozen or") { x = Set[1].freeze | [2]; [x, x.frozen?] }
t("set merge") { Set.new([1]).merge([2], [3], Set[4]) }
t("set merge self") { x = Set[1, 2]; x.merge(x) }
t("set merge iterating") { q = Set[1, 2]; q.each { q.merge([9]) } }
t("set merge old iterating") { q = Set[1, 2]; q.each { q.merge([1]) } }
t("set add old iterating") { q = Set[1, 2]; q.each { q << 1; q.add?(2) } }
t("set add iterating") { q = Set[1, 2]; q.each { q << 3 } }
t("set add?") { q = Set[1]; [q.add?(1), q.add?(2), q] }
t("set order") { q = Set[3, 1]; q << 2 << 3; q.delete(3); q << 3; [q, q.to_a, q.size, q.length, q.empty?] }
t("set dup") { q = Set[1]; d = q.dup; d << 2; c = q.clone; c << 3; [q, d, c] }
t("set new block") { Set.new([1, 2]) { _1 * 2 } }
t("set new nil") { [Set.new, Set.new(nil), Set.new(1..3), Set.new({ a: 1 })] }
t("set identity") { a = "x"; q = Set[].compare_by_identity; q << a << a.dup; [q.size, q.include?(a), q.include?("y"), (q | [a.dup]).size, (q - [a]).size, q == Set["x"], (q & [a]).size, q.dup.compare_by_identity?] }

class Upper < Set
  def add(o) = super(o.to_s.upcase)
  alias << add
end
t("set own add") { [Upper.new(["a"]).to_a, (Upper.new(["a"]) | ["b"]).to_a, Upper.new.merge(["c"]).to_a, (Upper.new(["a"]) & ["A"]).to_a, (Upper.new(["a"]) | []).class, (Set[1] | Upper.new(["z"])).to_a] }
class EachArray < Array
  def each = yield(:own)
end
t("sort_by own each") { EachArray[3, 1].sort_by { 1 } }

class Key
  attr_reader :k
  def initialize(k) = @k = k
  def hash = @k.hash
  def eql?(o) = o.is_a?(Key) && @k == o.k
  def inspect = "K#{@k}"
end
t("set own hash") { a = Set.new([1, 2, 1].map { Key.new(_1) }); [a, a | [Key.new(2), Key.new(3)], a & [Key.new(1)], a - [Key.new(1)], a == Set[Key.new(2), Key.new(1)]] }
class NoHash
  def hash = raise("no hash")
end
t("set raising hash") { Set[1] | [NoHash.new] }

4.times do |seed|
  r = Rnd.new(seed + 1)
  gen = [-> { r.n(60) }, -> { "s#{r.n(60)}" }, -> { [r.n(8), "x"] }, -> { r.n(2) == 0 ? r.n(30) : r.n(30).to_f }][seed]
  t("random sets #{seed}") do
    out = []
    30.times do
      a = Array.new(r.n(40)) { gen[] }
      b = Array.new(r.n(40)) { gen[] }
      x, y = Set.new(a), Set.new(b)
      out << [(x | y).to_a == (a | b), (x & y).size == (a & b).size, (x - y).to_a == (a - b).uniq, x == Set.new(a.reverse), x <= (x | y),
              (x | y) >= y, x.intersect?(y) == !(a & b).empty?, x == y, x.size]
    end
    out
  end
end

# JSON
t("json strings") { JSON.generate(["a", "é日", "q\"\\/\n\t\b\f\r", "\u0001\u007f", "<a>&", ""]) }
t("json ascii_only") { JSON.generate(["é日😀", "a"], ascii_only: true) }
t("json us-ascii") { JSON.generate(["a".dup.force_encoding("US-ASCII"), :b, "c".b]) }
t("json euc") { JSON.generate(["日本".encode("EUC-JP"), "é".encode("ISO-8859-1"), "ab".encode("UTF-16LE")]) }
t("json broken") { JSON.generate(["\xff"]) }
t("json broken key") { JSON.generate({ "\xff" => 1 }) }
t("json keys") { JSON.generate({ "a" => 1, b: 2, 3 => 4, nil => 5, 1.5 => 6 }) }
t("json many keys") { JSON.generate((0...40).to_h { ["k#{_1}", _1] }) }
class Deep
  def to_json(state = nil, *) = "\"depth #{state.respond_to?(:depth) ? state.depth : "none"}\""
end
t("json depth") { JSON.generate([Deep.new, [Deep.new, { "a" => Deep.new, "b" => [Deep.new] }, Deep.new], Deep.new]) }
t("json pretty depth") { JSON.pretty_generate({ "a" => [1, Deep.new, { "b" => Deep.new }], "c" => {}, "d" => [] }) }
t("json state depth") { st = JSON::State.new; [st.generate([[1, { "a" => 2 }]]), st.depth] }
class MyString < String
  def to_json(*) = "\"mine\""
end
class MyArray < Array
  def to_json(*) = "\"my array\""
end
class PlainString < String; end
class PlainHash < Hash; end
t("json subclasses") { JSON.generate([MyString.new("x"), MyArray.new, PlainString.new("p"), PlainHash[1, 2]]) }
t("json NaN") { JSON.generate([Float::NAN]) }
t("json floats") { JSON.generate([1.0, 1e20, 1e-7, -0.0, 123456789.123, 2**70]) }

# what a Set lets a block change while #each runs over it
def during
  s = Set[1, 2]
  s.each { yield s }
  s
end
t("during clear") { during { _1.clear } }
t("during replace") { during { _1.replace([5]) } }
t("during reset") { during { _1.reset } }
t("during delete") { during { _1.delete(1) } }
t("during subtract") { during { _1.subtract([1]) } }
t("during identity") { during { _1.compare_by_identity } }
t("during add? new") { during { _1.add?(7) } }
t("during add? old") { during { _1.add?(1) } }
t("during map") { s = Set[1]; s.map { s << 9 } }
t("during or") { during { |s| s | [3] } }
t("after break") { s = Set[1]; s.each { break }; s << 3 }
t("after raise") { s = Set[1]; s.each { raise "x" } rescue 0; s << 3 }
t("own add everywhere") { [Upper.new(["a"]) { _1 }.to_a, Upper["a"].to_a, (Upper.new << "b").to_a, Upper.new.replace(["a"]).to_a, Upper.new.add?("c").to_a, Upper["a", "b"].partition { _1 == "A" }] }
