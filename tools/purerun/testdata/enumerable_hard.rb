# Hard cases for Enumerable (no # class: header)

class EmptyEnum
  include Enumerable
  def each
    return to_enum(:each) unless block_given?
  end
end

class OneEnum
  include Enumerable
  def initialize(v); @v = v; end
  def each
    return to_enum(:each) unless block_given?
    yield @v
  end
end

class TwoEnum
  include Enumerable
  def initialize(a, b); @a = a; @b = b; end
  def each
    return to_enum(:each) unless block_given?
    yield @a
    yield @b
  end
end

class ListEnum
  include Enumerable
  def initialize(arr); @arr = arr; end
  def each(&blk)
    return to_enum(:each) unless blk
    @arr.each(&blk)
  end
end

class MultiYieldEnum
  include Enumerable
  def each
    return to_enum(:each) unless block_given?
    yield 1, :a
    yield 2, :b
    yield 3, :c
  end
end

class EndlessEnum
  include Enumerable
  def each
    return to_enum(:each) unless block_given?
    i = 0
    loop do
      yield i
      i += 1
    end
  end
end

class RaisingEnum
  include Enumerable
  def initialize(arr, fail_at); @arr = arr; @fail_at = fail_at; end
  def each
    return to_enum(:each) unless block_given?
    @arr.each_with_index do |v, i|
      raise "enum_boom" if i == @fail_at
      yield v
    end
  end
end

class ToIntOk
  def initialize(n); @n = n; end
  def to_int; @n; end
end

class EqKey
  attr_reader :id, :tag
  def initialize(id, tag); @id = id; @tag = tag; end
  def ==(other); other.is_a?(EqKey) && @id == other.id; end
  def eql?(other); other.is_a?(EqKey) && @id == other.id; end
  def hash; @id.hash; end
  def inspect; "K(#{@id},#{@tag})"; end
end

# --- Endless & lazy sources ---
t("take: on endless custom enumerable") { EndlessEnum.new.take(4) }
t("first: on endless custom enumerable with n") { EndlessEnum.new.first(4) }
t("find: on endless custom enumerable") { EndlessEnum.new.find { |x| x == 7 } }
t("any?: on endless custom enumerable short-circuits") { EndlessEnum.new.any? { |x| x == 5 } }
t("all?: on endless custom enumerable short-circuits") { EndlessEnum.new.all? { |x| x < 3 } }
t("none?: on endless custom enumerable short-circuits") { EndlessEnum.new.none? { |x| x == 4 } }
# one?: on endless custom enumerable short-circuits moved to cases/hang_enumerable_hard_1.rb (hangs in pure)
t("zip: endless range argument") { ListEnum.new([1, 2, 3]).zip(10..) }
t("zip: endless custom enumerable argument") { ListEnum.new([1, 2, 3]).zip(EndlessEnum.new) }
t("zip: lazy enumerator argument") { ListEnum.new([1, 2, 3]).zip((1..).lazy.map { |x| x * 10 }) }
t("lazy: map select take on endless range") { (1..).lazy.map { |x| x * 2 }.select { |x| x % 3 == 0 }.take(5).to_a }
t("lazy: filter_map first on endless range") { (1..).lazy.filter_map { |x| x * x if x.odd? }.first(4) }
t("lazy: reject drop take") { (0..).lazy.reject(&:even?).drop(2).take(4).to_a }
t("lazy: uniq first on endless") { (0..).lazy.map { |x| x / 2 }.uniq.first(4) }
t("lazy: with_index take") { (10..).lazy.with_index.take(3).to_a }
t("lazy: flat_map take") { (1..).lazy.flat_map { |x| [x, -x] }.take(5).to_a }
t("lazy: chunk_while first") { [1, 2, 4, 5, 8].lazy.chunk_while { |a, b| b == a + 1 }.to_a }
t("lazy: slice_when first") { [1, 2, 4, 5, 8].lazy.slice_when { |a, b| b != a + 1 }.to_a }
t("lazy: zip with endless range") { [1, 2, 3].lazy.zip(10..).to_a }
t("lazy: force returns array") { (1..5).lazy.map { |x| x + 1 }.force }

# --- Empty / One / Two / MultiYield custom Enumerables ---
t("empty: max with n") { EmptyEnum.new.max(2) }
t("empty: min with n") { EmptyEnum.new.min(2) }
t("empty: minmax") { EmptyEnum.new.minmax }
t("empty: max_by with n") { EmptyEnum.new.max_by(2) { |x| x } }
t("empty: min_by with n") { EmptyEnum.new.min_by(2) { |x| x } }
t("one: max with n") { OneEnum.new(42).max(2) }
t("one: min with n") { OneEnum.new(42).min(2) }
t("one: one? true") { OneEnum.new(true).one? }
t("one: one? false") { OneEnum.new(false).one? }
t("one: reduce without init") { OneEnum.new(7).reduce { |a, b| a + b } }
t("one: reduce with init") { OneEnum.new(7).reduce(10) { |a, b| a + b } }
t("two: reduce without init") { TwoEnum.new(3, 4).reduce(:+) }
t("two: max with block") { TwoEnum.new(10, 2).max { |a, b| a.to_s <=> b.to_s } }
t("two: any? with pattern") { TwoEnum.new("a", 1).any?(Integer) }
t("two: all? with pattern") { TwoEnum.new(1, 2).all?(Integer) }
t("two: none? with pattern") { TwoEnum.new("a", "b").none?(Integer) }
t("two: one? with pattern") { TwoEnum.new("a", 1).one?(Integer) }
t("multi_yield: map collects arrays") { MultiYieldEnum.new.map { |x| x } }
t("multi_yield: to_a collects arrays") { MultiYieldEnum.new.to_a }
t("multi_yield: to_h") { MultiYieldEnum.new.to_h }
t("multi_yield: each_with_object") { MultiYieldEnum.new.each_with_object([]) { |pair, acc| acc << pair } }

# --- max / min / minmax / sort_by edge cases ---
t("max: count 0 returns empty array") { ListEnum.new([3, 1, 2]).max(0) }
t("min: count 0 returns empty array") { ListEnum.new([3, 1, 2]).min(0) }
t("max: negative count raises ArgumentError") { ListEnum.new([1, 2]).max(-1) }
t("min: negative count raises ArgumentError") { ListEnum.new([1, 2]).min(-1) }
t("max: count larger than size") { ListEnum.new([3, 1, 2]).max(10) }
t("min: count larger than size") { ListEnum.new([3, 1, 2]).min(10) }
t("max: float count truncated") { ListEnum.new([3, 1, 2]).max(1.9) }
t("max: to_int count") { ListEnum.new([3, 1, 2]).max(ToIntOk.new(2)) }
t("max_by: with n") { ListEnum.new(%w[a ccc bb dddd]).max_by(2, &:length) }
t("min_by: with n") { ListEnum.new(%w[a ccc bb dddd]).min_by(2, &:length) }
t("max_by: without block returns Enumerator") { ListEnum.new([1, 2]).max_by.class }
t("min_by: without block returns Enumerator") { ListEnum.new([1, 2]).min_by.class }
t("max_by: with n and no block returns Enumerator") { ListEnum.new([1, 2]).max_by(2).class }
t("max: mixed int float rational") { ListEnum.new([1, 2.5, Rational(7, 2), 2]).max }
t("min: with NaN") { ListEnum.new([1.0, Float::NAN, 0.5]).min }
t("max: with NaN") { ListEnum.new([1.0, Float::NAN, 2.0]).max }
t("minmax_by: empty") { EmptyEnum.new.minmax_by { |x| x } }
t("sort_by: mixed numeric") { ListEnum.new([3, 1.5, Rational(5, 2), 2]).sort_by { |x| x } }

# --- Control flow: break / next / return / exception ---
t("each_with_object: break with value") {
  ListEnum.new([1, 2, 3, 4]).each_with_object([]) { |x, acc|
    break :stopped if x == 3
    acc << x
  }
}
t("each_with_object: next skips") {
  ListEnum.new([1, 2, 3, 4]).each_with_object([]) { |x, acc|
    next if x.even?
    acc << x
  }
}
t("reduce: break with value") {
  ListEnum.new([1, 2, 3, 4]).reduce(0) { |acc, x|
    break 999 if x == 3
    acc + x
  }
}
t("reduce: next with value sets memo") {
  ListEnum.new([1, 2, 3, 4]).reduce(0) { |acc, x|
    next acc + 100 if x == 2
    acc + x
  }
}
t("map: break with value") {
  ListEnum.new([1, 2, 3]).map { |x| break :early if x == 2; x }
}
t("map: next without value produces nil") {
  ListEnum.new([1, 2, 3]).map { |x| next if x == 2; x * 10 }
}
t("select: return from lambda") {
  f = -> {
    ListEnum.new([1, 2, 3, 4]).select { |x| return :hit if x == 3; x.odd? }
    :after
  }
  f.call
}
t("find: exception from enumerable propagates") {
  RaisingEnum.new([1, 2, 3], 1).find { |x| x == 9 }
}

# --- Mutating underlying array during iteration ---
t("select: mutating backing array inside block") {
  a = [1, 2, 3, 4]
  r = ListEnum.new(a).select { |x| a.pop if x == 1; x.odd? }
  [r, a]
}
t("group_by: mutating backing array inside block") {
  a = [1, 2, 3]
  r = ListEnum.new(a).group_by { |x| a << 4 if x == 1; x % 2 }
  [r, a]
}

# --- Equal elements & order preservation ---
t("uniq: 1 vs 1.0 keeps first") {
  ListEnum.new([1, 1.0, 2.0, 2]).uniq.map { |x| [x, x.class] }
}
t("uniq: custom eql? keeps first") {
  ListEnum.new([EqKey.new(1, :a), EqKey.new(1, :b), EqKey.new(2, :c)]).uniq
}
t("tally: preserves first key object") {
  r = ListEnum.new([EqKey.new(1, :a), EqKey.new(1, :b), EqKey.new(2, :c)]).tally
  r.map { |k, v| [k.inspect, v] }
}
t("tally: into existing hash") {
  h = { a: 2 }
  r = ListEnum.new(%i[a b a c]).tally(h)
  [r.equal?(h), h]
}
t("group_by: preserves insertion order") {
  ListEnum.new([5, 2, 4, 1, 3]).group_by { |x| x % 3 }.to_a
}

# --- Enumerator methods & return values with/without block ---
t("each_slice: without block returns Enumerator") { ListEnum.new([1, 2, 3, 4]).each_slice(2).class }
t("each_slice: with block returns nil") { ListEnum.new([1, 2, 3, 4]).each_slice(2) { } }
t("each_cons: without block returns Enumerator") { ListEnum.new([1, 2, 3]).each_cons(2).class }
t("each_cons: with block returns nil") { ListEnum.new([1, 2, 3]).each_cons(2) { } }
t("each_cons: n larger than size") { ListEnum.new([1, 2]).each_cons(5).to_a }
t("each_with_index: enumerator next and rewind") {
  e = ListEnum.new(%i[a b]).each_with_index
  x = e.next
  e.rewind
  y = e.next
  [x, y]
}
t("to_h: with block transforms elements") { ListEnum.new([1, 2, 3]).to_h { |x| [x, x * x] } }
t("compact: on custom enumerable") { ListEnum.new([1, nil, false, 2, nil]).compact }
t("filter_map: ignores false and nil") { ListEnum.new([1, 2, 3, 4]).filter_map { |x| x == 2 ? false : (x == 3 ? nil : x * 10) } }
t("sum: empty with no init returns 0") { EmptyEnum.new.sum }
t("sum: empty with init returns init") { EmptyEnum.new.sum(10) }
t("sum: with block") { ListEnum.new([1, 2, 3]).sum { |x| x * x } }
t("sum: with mixed int float rational") { ListEnum.new([1, 2.5, Rational(1, 2)]).sum }
t("chain: take drop map select to_h") {
  (1..10).drop(2).take(6).select(&:even?).map { |x| [x, x * x] }.to_h
}
t("find_index: with nil argument matches nil") { ListEnum.new([1, nil, 2]).find_index(nil) }
t("grep: with block") { ListEnum.new([1, "a", 2, "b", 3]).grep(Integer) { |x| x * 10 } }
t("grep_v: with block") { ListEnum.new([1, "a", 2, "b", 3]).grep_v(Integer) { |x| x.upcase } }
t("partition: with empty enumerable") { EmptyEnum.new.partition { true } }
t("chunk: consecutive nil drops group") { ListEnum.new([1, 2, nil, 3, 4]).chunk { |x| x && x.odd? }.to_a }
t("slice_before: with pattern") { ListEnum.new([1, 2, 3, 4, 5]).slice_before(3).to_a }
t("slice_after: with pattern") { ListEnum.new([1, 2, 3, 4, 5]).slice_after(3).to_a }
t("count: with pattern nil") { ListEnum.new([1, nil, false, nil]).count(nil) }
t("count: with block and no arg") { ListEnum.new([1, 2, 3, 4]).count { |x| x > 2 } }
t("inject: symbol arg and init") { ListEnum.new([1, 2, 3, 4]).inject(10, :+) }
class EndlessEnum
  include Enumerable
  def each
    return to_enum(:each) unless block_given?
    i = 0
    loop do
      yield i
      i += 1
    end
  end
end

t("one?: on endless custom enumerable short-circuits") { EndlessEnum.new.one? { |x| x >= 2 } }
