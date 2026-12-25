# class: Enumerable
class One
  include Enumerable
  def initialize(*xs) = @xs = xs
  def each(&blk)
    return enum_for(:each) unless blk
    @xs.each(&blk)
  end
  def inspect = "One(#{@xs.inspect})"
end

class Two
  include Enumerable
  def initialize(*pairs) = @pairs = pairs
  def each(&blk)
    return enum_for(:each) unless blk
    @pairs.each { |a, b| blk.call(a, b) }
  end
end

class Empty
  include Enumerable
  def each(&blk)
    return enum_for(:each) unless blk
    nil
  end
end

class SubEnum < One; end

class ToInt
  def initialize(n) = @n = n
  def to_int = @n
end

class ToAry
  def initialize(a) = @a = a
  def to_ary = @a
end

ONE = One.new(1, 2, 3, 4)
DUP = One.new(1, 2, 1, 3, 2)
MIX = One.new(1, nil, 2, false, 3)
TWO = Two.new([1, :a], [2, :b], [3, :c])
EMP = Empty.new
STR = One.new("aa", "b", "ccc")
SUB = SubEnum.new(1, 2, 3)

# all?
t("all?: block true and false") { [ONE.all? { |x| x > 0 }, ONE.all? { |x| x > 2 }] }
t("all?: no block") { [ONE.all?, MIX.all?, One.new(true, 1).all?, One.new(false).all?, One.new(nil).all?] }
t("all?: pattern") { [ONE.all?(Integer), ONE.all?(1..3), MIX.all?(Integer)] }
t("all?: empty") { [EMP.all?, EMP.all? { false }, EMP.all?(String)] }
t("all?: two yielded") { [TWO.all? { |a, b| a.is_a?(Integer) && b.is_a?(Symbol) }, TWO.all?] }
t("all?: wrong pattern count") { ONE.all?(1, 2) }

# any?
t("any?: block true and false") { [ONE.any? { |x| x == 3 }, ONE.any? { |x| x == 9 }] }
t("any?: no block") { [ONE.any?, One.new(nil, false).any?, One.new(nil, 1).any?] }
t("any?: pattern") { [ONE.any?(2), MIX.any?(NilClass), ONE.any?(String)] }
t("any?: empty") { [EMP.any?, EMP.any? { true }, EMP.any?(Integer)] }
t("any?: two yielded") { [TWO.any? { |a, b| b == :b }, TWO.any?] }
t("any?: wrong arg count") { ONE.any?(1, 2) }

# chain
t("chain: two enumerables") { One.new(1, 2).chain(One.new(3, 4)).to_a }
t("chain: empty and non-empty") { EMP.chain(ONE).to_a }
t("chain: no args") { ONE.chain.to_a }
t("chain: two yielded") { TWO.chain(One.new(:x)).to_a }
t("chain: size") { [ONE.chain(EMP).size, One.new(1, 2).chain([3, 4]).size] }

# chunk
t("chunk: block") { One.new(1, 3, 2, 4, 5).chunk { |x| x.even? }.to_a }
t("chunk: nil drops") { One.new(1, nil, 2, 3).chunk { |x| x&.even? }.to_a }
t("chunk: empty") { EMP.chunk { |x| x }.to_a }
t("chunk: no block") { One.new(1, 2).chunk.class }
t("chunk: two yielded") { TWO.chunk { |a, b| a < 2 }.to_a }

# chunk_while
t("chunk_while: increasing") { One.new(1, 2, 4, 3, 5).chunk_while { |a, b| a < b }.to_a }
t("chunk_while: empty") { EMP.chunk_while { |a, b| a < b }.to_a }
t("chunk_while: single") { One.new(42).chunk_while { false }.to_a }
t("chunk_while: no block") { ONE.chunk_while }

# collect (alias for map)
t("collect: alias") { ONE.collect { |x| x * 2 } }

# collect_concat (alias for flat_map)
t("collect_concat: alias") { One.new(1, 2).collect_concat { |x| [x, -x] } }

# compact (in missing_methods.txt)
t("compact: missing check") { MIX.compact }

# count
t("count: no arg") { [ONE.count, EMP.count, TWO.count] }
t("count: value") { [DUP.count(1), DUP.count(9), MIX.count(nil)] }
t("count: block") { [ONE.count { |x| x.even? }, EMP.count { true }] }
t("count: two yielded") { TWO.count { |a, b| a >= 2 } }
t("count: too many args") { ONE.count(1, 2) }

# cycle
t("cycle: n times") { One.new(1, 2).cycle(3).to_a }
t("cycle: with block") { r = []; One.new(1, 2).cycle(2) { |x| r << x }; r }
t("cycle: zero and negative") { [ONE.cycle(0).to_a, ONE.cycle(-1).to_a] }
t("cycle: nil infinite take") { One.new(1, 2).cycle(nil).take(5) }
t("cycle: to_int") { One.new(1, 2).cycle(ToInt.new(2)).to_a }
t("cycle: wrong type") { ONE.cycle("x") }
t("cycle: empty") { [EMP.cycle(3).to_a, EMP.cycle.to_a] }
t("cycle: two yielded") { TWO.cycle(1).to_a }

# detect (alias for find)
t("detect: alias") { ONE.detect { |x| x > 2 } }

# drop
t("drop: normal") { [ONE.drop(2), ONE.drop(0), ONE.drop(10)] }
t("drop: empty") { EMP.drop(2) }
t("drop: two yielded") { TWO.drop(1) }
t("drop: negative") { ONE.drop(-1) }
t("drop: to_int") { ONE.drop(ToInt.new(2)) }
t("drop: wrong type") { ONE.drop("2") }

# drop_while
t("drop_while: block") { [ONE.drop_while { |x| x < 3 }, ONE.drop_while { true }, ONE.drop_while { false }] }
t("drop_while: empty") { EMP.drop_while { false } }
t("drop_while: no block") { ONE.drop_while.to_a }
t("drop_while: two yielded") { TWO.drop_while { |a, b| a < 2 } }

# each_cons
t("each_cons: normal") { ONE.each_cons(2).to_a }
t("each_cons: with block") { r = []; ONE.each_cons(3) { |c| r << c }; r }
t("each_cons: size") { [ONE.each_cons(2).size, ONE.each_cons(5).size] }
t("each_cons: n larger than size") { ONE.each_cons(10).to_a }
t("each_cons: zero") { ONE.each_cons(0).to_a }
t("each_cons: negative") { ONE.each_cons(-1).to_a }
t("each_cons: to_int") { ONE.each_cons(ToInt.new(2)).to_a }
t("each_cons: empty") { EMP.each_cons(2).to_a }
t("each_cons: two yielded") { TWO.each_cons(2).to_a }

# each_entry
t("each_entry: one and two and empty") { [ONE.each_entry.to_a, TWO.each_entry.to_a, EMP.each_entry.to_a] }
t("each_entry: with block") { r = []; TWO.each_entry { |x| r << x }; r }
t("each_entry: with args") { r = []; One.new(1, 2).each_entry(:a) { |x| r << x }; r }

# each_slice
t("each_slice: normal") { ONE.each_slice(2).to_a }
t("each_slice: remainder") { One.new(1, 2, 3, 4, 5).each_slice(2).to_a }
t("each_slice: with block") { r = []; ONE.each_slice(2) { |s| r << s }; r }
t("each_slice: size") { [ONE.each_slice(2).size, EMP.each_slice(2).size] }
t("each_slice: zero") { ONE.each_slice(0).to_a }
t("each_slice: negative") { ONE.each_slice(-1).to_a }
t("each_slice: to_int") { ONE.each_slice(ToInt.new(3)).to_a }
t("each_slice: two yielded") { TWO.each_slice(2).to_a }

# each_with_index
t("each_with_index: block") { r = []; One.new(:a, :b).each_with_index { |v, i| r << [v, i] }; r }
t("each_with_index: no block") { One.new(:a, :b).each_with_index.to_a }
t("each_with_index: two yielded") { r = []; TWO.each_with_index { |v, i| r << [v, i] }; r }
t("each_with_index: empty") { EMP.each_with_index.to_a }

# each_with_object
t("each_with_object: block") { ONE.each_with_object([]) { |x, a| a << x * 2 } }
t("each_with_object: no block") { ONE.each_with_object([]).to_a }
t("each_with_object: two yielded") { TWO.each_with_object({}) { |(k, v), h| h[k] = v } }
t("each_with_object: empty") { EMP.each_with_object(:init) { raise "no" } }

# entries (alias for to_a)
t("entries: alias") { ONE.entries }

# filter (alias for select)
t("filter: alias") { ONE.filter { |x| x.even? } }

# filter_map
t("filter_map: block") { ONE.filter_map { |x| x * 10 if x.even? } }
t("filter_map: drops nil and false") { MIX.filter_map { |x| x } }
t("filter_map: no block") { ONE.filter_map.to_a }
t("filter_map: empty") { EMP.filter_map { |x| x } }
t("filter_map: two yielded") { TWO.filter_map { |a, b| b if a > 1 } }

# find
t("find: found and not found") { [ONE.find { |x| x > 2 }, ONE.find { |x| x > 9 }] }
t("find: ifnone proc") { ONE.find(-> { :miss }) { |x| x > 9 } }
t("find: no block") { [ONE.find.to_a, ONE.find.class] }
t("find: empty") { [EMP.find { true }, EMP.find(-> { :e }) { true }] }
t("find: two yielded") { TWO.find { |a, b| b == :b } }
t("find: wrong ifnone") { ONE.find(123) { false } }

# find_all (alias for select)
t("find_all: alias") { ONE.find_all { |x| x > 2 } }

# find_index
t("find_index: value") { [DUP.find_index(2), DUP.find_index(9), MIX.find_index(nil)] }
t("find_index: block") { [ONE.find_index { |x| x > 2 }, ONE.find_index { false }] }
t("find_index: no arg no block") { ONE.find_index.to_a }
t("find_index: empty") { [EMP.find_index(1), EMP.find_index { true }] }
t("find_index: two yielded") { TWO.find_index { |a, b| b == :c } }
t("find_index: too many args") { ONE.find_index(1, 2) }

# first
t("first: no arg") { [ONE.first, EMP.first, TWO.first] }
t("first: n") { [ONE.first(0), ONE.first(2), ONE.first(10), EMP.first(3), TWO.first(2)] }
t("first: negative") { ONE.first(-1) }
t("first: to_int") { ONE.first(ToInt.new(2)) }
t("first: wrong type") { ONE.first("2") }

# flat_map
t("flat_map: normal") { One.new(1, 2).flat_map { |x| [x, x * 10] } }
t("flat_map: nested only one level") { One.new([[1]], [[2]]).flat_map { |x| x } }
t("flat_map: to_ary") { One.new(1).flat_map { ToAry.new([7, 8]) } }
t("flat_map: no block") { ONE.flat_map.to_a }
t("flat_map: empty") { EMP.flat_map { |x| [x] } }
t("flat_map: two yielded") { TWO.flat_map { |a, b| [a, b] } }

# grep
t("grep: pattern") { [ONE.grep(2..3), One.new("a", "b", 1).grep(String), EMP.grep(Object)] }
t("grep: with block") { ONE.grep(2..3) { |x| x * 10 } }
t("grep: regexp") { One.new("foo", "bar", "baz").grep(/^b/) }
t("grep: two yielded") { TWO.grep(Array) }

# grep_v
t("grep_v: pattern") { [ONE.grep_v(2..3), EMP.grep_v(Object)] }
t("grep_v: with block") { ONE.grep_v(2..3) { |x| x * 10 } }
t("grep_v: two yielded") { TWO.grep_v([1, :a]) }

# group_by
t("group_by: block") { ONE.group_by { |x| x % 2 } }
t("group_by: no block") { ONE.group_by.to_a }
t("group_by: empty") { EMP.group_by { |x| x } }
t("group_by: two yielded") { TWO.group_by { |a, b| a.even? } }

# include?
t("include?: found and missing") { [ONE.include?(3), ONE.include?(9), MIX.include?(nil), EMP.include?(1)] }
t("include?: two yielded") { [TWO.include?([2, :b]), TWO.include?(2)] }

# inject
t("inject: symbol") { [ONE.inject(:+), ONE.inject(10, :+)] }
t("inject: block") { [ONE.inject { |s, x| s + x }, ONE.inject(10) { |s, x| s + x }] }
t("inject: empty") { [EMP.inject(:+), EMP.inject(5, :+), EMP.inject { |a, b| a }] }
t("inject: string op") { ONE.inject("+") }
t("inject: two yielded") { TWO.inject([]) { |acc, p| acc << p } }
t("inject: wrong arg count") { ONE.inject(1, :+, 3) }

# lazy
t("lazy: basic") { [ONE.lazy.map { |x| x * 2 }.select { |x| x > 4 }.to_a, ONE.lazy.class] }
t("lazy: empty") { EMP.lazy.map { |x| x }.to_a }

# map
t("map: block") { ONE.map { |x| x + 1 } }
t("map: no block") { ONE.map.to_a }
t("map: empty") { EMP.map { |x| x } }
t("map: two yielded") { TWO.map { |a, b| "#{a}:#{b}" } }
t("map: subclass returns Array") { SUB.map { |x| x }.class }

# max
t("max: basic and n") { [ONE.max, ONE.max(2), ONE.max(0), ONE.max(10), EMP.max, EMP.max(2)] }
t("max: block") { [STR.max { |a, b| a.length <=> b.length }, STR.max(2) { |a, b| a.length <=> b.length }] }
t("max: negative") { ONE.max(-1) }
t("max: to_int") { ONE.max(ToInt.new(2)) }
t("max: two yielded") { One.new([1, 2], [3, 0]).max }

# max_by
t("max_by: basic and n") { [STR.max_by(&:length), STR.max_by(2, &:length), STR.max_by(0, &:length), EMP.max_by(&:length), EMP.max_by(2, &:length)] }
t("max_by: no block") { [ONE.max_by.to_a, ONE.max_by(2).to_a] }
t("max_by: negative") { ONE.max_by(-1) { |x| x } }
t("max_by: two yielded") { TWO.max_by { |a, b| a } }

# member? (alias for include?)
t("member?: alias") { [ONE.member?(2), ONE.member?(9)] }

# min
t("min: basic and n") { [ONE.min, ONE.min(2), ONE.min(0), ONE.min(10), EMP.min, EMP.min(2)] }
t("min: block") { [STR.min { |a, b| a.length <=> b.length }, STR.min(2) { |a, b| a.length <=> b.length }] }
t("min: negative") { ONE.min(-1) }
t("min: to_int") { ONE.min(ToInt.new(2)) }
t("min: two yielded") { One.new([1, 2], [3, 0]).min }

# min_by
t("min_by: basic and n") { [STR.min_by(&:length), STR.min_by(2, &:length), STR.min_by(0, &:length), EMP.min_by(&:length), EMP.min_by(2, &:length)] }
t("min_by: no block") { [ONE.min_by.to_a, ONE.min_by(2).to_a] }
t("min_by: negative") { ONE.min_by(-1) { |x| x } }
t("min_by: two yielded") { TWO.min_by { |a, b| a } }

# minmax
t("minmax: basic") { [ONE.minmax, One.new(5).minmax, EMP.minmax] }
t("minmax: block") { STR.minmax { |a, b| a.length <=> b.length } }
t("minmax: two yielded") { TWO.minmax }

# minmax_by
t("minmax_by: basic") { [STR.minmax_by(&:length), EMP.minmax_by(&:length)] }
t("minmax_by: no block") { ONE.minmax_by.to_a }
t("minmax_by: two yielded") { TWO.minmax_by { |a, b| a } }

# none?
t("none?: block") { [ONE.none? { |x| x > 9 }, ONE.none? { |x| x == 2 }] }
t("none?: no block") { [One.new(nil, false).none?, MIX.none?, EMP.none?] }
t("none?: pattern") { [ONE.none?(String), ONE.none?(Integer)] }
t("none?: two yielded") { TWO.none? { |a, b| a > 9 } }

# one?
t("one?: block") { [ONE.one? { |x| x == 2 }, ONE.one? { |x| x > 2 }, ONE.one? { false }] }
t("one?: no block") { [One.new(nil, 1, false).one?, ONE.one?, EMP.one?] }
t("one?: pattern") { [ONE.one?(2), ONE.one?(Integer)] }
t("one?: two yielded") { TWO.one? { |a, b| b == :b } }

# partition
t("partition: block") { ONE.partition { |x| x.even? } }
t("partition: no block") { ONE.partition.to_a }
t("partition: empty") { EMP.partition { true } }
t("partition: two yielded") { TWO.partition { |a, b| a < 2 } }

# reduce (alias for inject)
t("reduce: alias") { ONE.reduce(0, :+) }

# reject
t("reject: block") { ONE.reject { |x| x.even? } }
t("reject: no block") { ONE.reject.to_a }
t("reject: empty") { EMP.reject { false } }
t("reject: two yielded") { TWO.reject { |a, b| a == 2 } }

# reverse_each
t("reverse_each: block") { r = []; ONE.reverse_each { |x| r << x }; r }
t("reverse_each: no block") { ONE.reverse_each.to_a }
t("reverse_each: empty") { EMP.reverse_each.to_a }
t("reverse_each: two yielded") { r = []; TWO.reverse_each { |a, b| r << [a, b] }; r }

# select
t("select: block") { ONE.select { |x| x.even? } }
t("select: no block") { ONE.select.to_a }
t("select: empty") { EMP.select { true } }
t("select: two yielded") { TWO.select { |a, b| a > 1 } }

# slice_after
t("slice_after: pattern") { One.new(1, 2, 3, 4).slice_after(2).to_a }
t("slice_after: block") { One.new(1, 2, 3, 4).slice_after { |x| x.even? }.to_a }
t("slice_after: empty") { EMP.slice_after(1).to_a }
t("slice_after: wrong arg count") { ONE.slice_after(1, 2) }
t("slice_after: both arg and block") { ONE.slice_after(1) { true } }

# slice_before
t("slice_before: pattern") { One.new(1, 2, 3, 4).slice_before(3).to_a }
t("slice_before: block") { One.new(1, 2, 3, 4).slice_before { |x| x.even? }.to_a }
t("slice_before: empty") { EMP.slice_before(1).to_a }
t("slice_before: wrong arg count") { ONE.slice_before }

# slice_when
t("slice_when: block") { One.new(1, 2, 4, 3, 5).slice_when { |a, b| a > b }.to_a }
t("slice_when: empty") { EMP.slice_when { false }.to_a }
t("slice_when: single") { One.new(1).slice_when { true }.to_a }
t("slice_when: no block") { ONE.slice_when }

# sort
t("sort: basic") { [One.new(3, 1, 2).sort, EMP.sort] }
t("sort: block") { STR.sort { |a, b| a.length <=> b.length } }
t("sort: two yielded") { Two.new([2, :b], [1, :a]).sort }
t("sort: incompatible") { One.new(1, "a").sort }

# sort_by
t("sort_by: block") { [STR.sort_by(&:length), EMP.sort_by(&:length)] }
t("sort_by: no block") { ONE.sort_by.to_a }
t("sort_by: two yielded") { Two.new([2, :b], [1, :a]).sort_by { |a, b| a } }

# sum
t("sum: basic and init") { [ONE.sum, ONE.sum(10), EMP.sum, EMP.sum(5)] }
t("sum: block") { [ONE.sum { |x| x * 2 }, One.new("a", "b").sum("") { |s| s.upcase }] }
t("sum: two yielded") { TWO.sum(0) { |a, b| a } }
t("sum: incompatible") { One.new(1, "a").sum }

# take
t("take: normal") { [ONE.take(0), ONE.take(2), ONE.take(10), EMP.take(2), TWO.take(2)] }
t("take: negative") { ONE.take(-1) }
t("take: to_int") { ONE.take(ToInt.new(2)) }
t("take: wrong type") { ONE.take("2") }

# take_while
t("take_while: block") { [ONE.take_while { |x| x < 3 }, ONE.take_while { false }, ONE.take_while { true }] }
t("take_while: no block") { ONE.take_while.to_a }
t("take_while: empty") { EMP.take_while { true } }
t("take_while: two yielded") { TWO.take_while { |a, b| a < 2 } }

# tally
t("tally: basic and empty") { [DUP.tally, EMP.tally] }
t("tally: into hash") { h = { 1 => 10 }; [DUP.tally(h), h] }
t("tally: two yielded") { TWO.tally }
t("tally: frozen hash") { DUP.tally({}.freeze) }

# to_a
t("to_a: one, two, empty") { [ONE.to_a, TWO.to_a, EMP.to_a] }
t("to_a: subclass returns Array") { SUB.to_a.class }

# to_h
t("to_h: pairs") { [TWO.to_h, One.new([:a, 1], [:b, 2]).to_h, EMP.to_h] }
t("to_h: with block") { ONE.to_h { |x| [x, x * 2] } }
t("to_h: bad element") { ONE.to_h }
t("to_h: wrong length pair") { One.new([1, 2, 3]).to_h }

# to_set
t("to_set: basic and empty") { [DUP.to_set.sort, EMP.to_set.to_a, ONE.to_set.class] }
t("to_set: with block") { ONE.to_set { |x| x % 2 }.sort }

# uniq
t("uniq: basic and empty") { [DUP.uniq, EMP.uniq] }
t("uniq: block") { One.new(1, 2, 3, 4).uniq { |x| x % 2 } }
t("uniq: two yielded") { Two.new([1, :a], [1, :a], [2, :b]).uniq }

# zip
t("zip: array and enum") { [One.new(1, 2).zip([:a, :b]), One.new(1, 2, 3).zip(One.new(:a, :b))] }
t("zip: multiple args") { One.new(1, 2).zip([:a, :b], ["x"]) }
t("zip: with block") { r = []; One.new(1, 2).zip([:a, :b]) { |p| r << p }; r }
t("zip: empty") { [EMP.zip([1, 2]), One.new(1, 2).zip([])] }
t("zip: two yielded") { TWO.zip([:x, :y]) }
t("zip: wrong type") { One.new(1).zip(123) }
