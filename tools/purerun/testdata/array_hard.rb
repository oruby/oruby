# Hard cases for Array (no # class: header)

class SubArr < Array; end

class ToIntOk
  def initialize(n); @n = n; end
  def to_int; @n; end
end

class ToIntBad
  def to_int; "bad"; end
end

class ToIntMutate
  def initialize(arr, n); @arr = arr; @n = n; end
  def to_int; @arr.clear; @n; end
end

class ToAryOk
  def initialize(a); @a = a; end
  def to_ary; @a; end
end

class ToAryBad
  def to_ary; 42; end
end

class EqKey
  attr_reader :id, :tag
  def initialize(id, tag); @id = id; @tag = tag; end
  def ==(other); other.is_a?(EqKey) && @id == other.id; end
  def eql?(other); other.is_a?(EqKey) && @id == other.id; end
  def hash; @id.hash; end
  def inspect; "K(#{@id},#{@tag})"; end
end

# --- Endless & lazy sources as arguments ---
t("zip: endless range argument") { [1, 2, 3].zip(10..) }
t("zip: lazy enumerator argument") { [1, 2, 3].zip((100..).lazy.map { |x| x * 2 }) }
t("zip: endless range with block") {
  out = []
  ret = [1, 2, 3].zip(10..) { |p| out << p }
  [ret, out]
}
t("zip: empty array with endless range") { [].zip(1..) }
t("zip: array with beginless range") { [1, 2].zip((..2)) rescue :raised }
t("zip: short endless range step") { [1, 2, 3].zip((0..).step(2)) }

# --- Ranges as arguments (endless, beginless, exclusive, negative, OOB) ---
t("[]: endless range") { [10, 20, 30, 40][1..] }
t("[]: beginless inclusive range") { [10, 20, 30, 40][..2] }
t("[]: beginless exclusive range") { [10, 20, 30, 40][...2] }
t("[]: beginless negative range") { [10, 20, 30, 40][..-2] }
t("[]: endless negative range") { [10, 20, 30, 40][-2..] }
t("[]: out of bounds endless range") { [10, 20][5..] }
t("[]: exact length endless range") { [10, 20][2..] }
t("[]: empty range with length") { [10, 20, 30][3..5] }
t("[]=: replace with endless range") {
  a = [1, 2, 3, 4]
  a[2..] = [:x]
  a
}
t("[]=: replace with beginless range") {
  a = [1, 2, 3, 4]
  a[..1] = [:x]
  a
}
t("[]=: delete with empty slice on endless range") {
  a = [1, 2, 3]
  a[1..] = []
  a
}
t("slice!: endless range") {
  a = [1, 2, 3, 4]
  r = a.slice!(2..)
  [r, a]
}
t("slice!: beginless range") {
  a = [1, 2, 3, 4]
  r = a.slice!(..1)
  [r, a]
}
t("values_at: endless range") { [10, 20, 30, 40].values_at(2..) }
t("values_at: beginless range") { [10, 20, 30, 40].values_at(..1) }
t("values_at: mixed negative and exclusive ranges") { [10, 20, 30, 40].values_at(-2..-1, 0...2) }
t("fill: endless range") { [1, 2, 3, 4].fill(:z, 2..) }
t("fill: beginless range") { [1, 2, 3, 4].fill(:z, ..1) }
t("index: with block and break value") {
  [10, 20, 30].index { |x| break :found if x == 20; false }
}

# --- Float / nil / to_int / to_ary conversions ---
t("[]: float index truncated") { [10, 20, 30][1.9] }
t("[]: float start and float length") { [10, 20, 30, 40][1.9, 2.9] }
t("first: float count truncated") { [10, 20, 30].first(1.9) }
t("last: float count truncated") { [10, 20, 30].last(1.9) }
t("take: float count truncated") { [10, 20, 30].take(1.9) }
t("drop: float count truncated") { [10, 20, 30].drop(1.9) }
t("rotate: float count truncated") { [1, 2, 3, 4].rotate(1.9) }
t("fill: float start and float length") { [1, 2, 3, 4].fill(:x, 1.9, 1.9) }
t("[]: to_int object") { [10, 20, 30][ToIntOk.new(1)] }
t("[]: to_int returning wrong type") { [10, 20, 30][ToIntBad.new] }
t("[]: to_int mutating receiver") {
  a = [10, 20, 30]
  [a[ToIntMutate.new(a, 1)], a]
}
t("first: nil argument raises TypeError") { [1, 2, 3].first(nil) }
t("concat: to_ary object") { [1, 2].concat(ToAryOk.new([3, 4])) }
t("concat: to_ary returning wrong type") { [1, 2].concat(ToAryBad.new) }
t("flatten: float level truncated") { [1, [2, [3]]].flatten(1.9) }
t("flatten: negative level") { [1, [2, [3]]].flatten(-1) }
t("flatten: nil level") { [1, [2, [3]]].flatten(nil) }

# --- Very large counts & mixed numeric types ---
t("first: huge count 2**62") { [1, 2, 3].first(2**62) }
t("drop: huge count 2**64") { [1, 2, 3].drop(2**64) }
t("take: huge count 2**64") { [1, 2, 3].take(2**64) }
t("rotate: huge count 2**64") { [1, 2, 3].rotate(2**64) }
t("rotate: negative huge count") { [1, 2, 3].rotate(-(2**64) - 1) }
t("sort: mixed int float rational") { [3, 1.5, Rational(5, 2), 2, Rational(1, 2)].sort }
t("sort: with NaN raises ArgumentError") { [1.0, Float::NAN, 2.0].sort }
t("sort: with infinities and -0.0") { [Float::INFINITY, 0.0, -0.0, -Float::INFINITY, 1].sort }
t("sum: mixed int float rational") { [1, 2.5, Rational(1, 2)].sum }
t("sum: with -0.0 preserves sign") { [-0.0, -0.0].sum.to_s }
t("min: with NaN") { [1.0, Float::NAN].min }
t("max: with NaN") { [Float::NAN, 1.0].max }
t("bsearch: mixed int float") { [1, 2.0, 3, 4.5, 5].bsearch { |x| x >= 2.5 } }

# --- Control flow: break / next / return / exception mid-iteration ---
t("reject!: exception mid-iteration receiver state") {
  a = [1, 2, 3, 4, 5]
  err = nil
  begin
    a.reject! { |x| raise "boom" if x == 4; x.even? }
  rescue RuntimeError => e
    err = e.message
  end
  [err, a]
}
t("select!: exception mid-iteration receiver state") {
  a = [1, 2, 3, 4, 5]
  err = nil
  begin
    a.select! { |x| raise "boom" if x == 4; x.even? }
  rescue RuntimeError => e
    err = e.message
  end
  [err, a]
}
t("delete_if: exception mid-iteration receiver state") {
  a = [1, 2, 3, 4, 5]
  err = nil
  begin
    a.delete_if { |x| raise "boom" if x == 4; x.even? }
  rescue RuntimeError => e
    err = e.message
  end
  [err, a]
}
t("keep_if: exception mid-iteration receiver state") {
  a = [1, 2, 3, 4, 5]
  err = nil
  begin
    a.keep_if { |x| raise "boom" if x == 4; x.even? }
  rescue RuntimeError => e
    err = e.message
  end
  [err, a]
}
t("map!: exception mid-iteration receiver state") {
  a = [1, 2, 3, 4]
  err = nil
  begin
    a.map! { |x| raise "boom" if x == 3; x * 10 }
  rescue RuntimeError => e
    err = e.message
  end
  [err, a]
}
t("map!: break with value") {
  a = [1, 2, 3, 4]
  r = a.map! { |x| break :stopped if x == 3; x * 10 }
  [r, a]
}
t("map!: next without value yields nil") {
  a = [1, 2, 3]
  r = a.map! { |x| next if x == 2; x * 10 }
  [r, a]
}
t("each: return from lambda") {
  f = -> {
    a = [1, 2, 3]
    a.each { |x| return x * 100 if x == 2 }
    :after
  }
  f.call
}
t("sort!: exception mid-sort receiver state") {
  a = [3, 1, 4, 2]
  err = nil
  begin
    a.sort! { |x, y| raise "boom" if x == 4 || y == 4; x <=> y }
  rescue RuntimeError => e
    err = e.message
  end
  [err, a.length, a.sort]
}

# --- Mutating receiver inside block ---
t("each: push inside block sees new elements") {
  a = [1, 2]
  seen = []
  a.each { |x| seen << x; a << 3 if x == 1 }
  [seen, a]
}
t("each: clear inside block stops iteration") {
  a = [1, 2, 3, 4]
  seen = []
  a.each { |x| seen << x; a.clear if x == 2 }
  [seen, a]
}
t("each: pop inside block") {
  a = [1, 2, 3, 4]
  seen = []
  a.each { |x| seen << x; a.pop }
  [seen, a]
}
t("map: shift inside block") {
  a = [1, 2, 3, 4]
  r = a.map { |x| a.shift; x * 10 }
  [r, a]
}
t("delete_if: push inside block") {
  a = [1, 2, 3]
  r = a.delete_if { |x| a << 4 if x == 1; x.even? }
  [r, a]
}

# --- Return value with vs without block ---
t("delete: with block return value when missing") {
  a = [1, 2, 3]
  [a.delete(99) { |x| "miss:#{x}" }, a]
}
t("delete: with block not called when found") {
  called = false
  a = [1, 2, 3]
  r = a.delete(2) { called = true; :miss }
  [r, called, a]
}
t("fetch: with block vs default") {
  a = [10, 20]
  a.fetch(5) { |i| i * 3 }
}
t("each: returns self") {
  a = [1, 2]
  a.each { } .equal?(a)
}
t("sort_by!: without block returns Enumerator") {
  [3, 1, 2].sort_by!.class
}
t("select!: without block returns Enumerator") {
  [1, 2, 3].select!.class
}
t("uniq!: returns nil when no duplicates") {
  [1, 2, 3].uniq!
}

# --- Enumerator methods on returned enumerators ---
t("each: enumerator size") { [1, 2, 3, 4].each.size }
t("map: enumerator with_index") { [10, 20, 30].map.with_index { |v, i| "#{i}:#{v}" } }
t("each: enumerator with_object") { [1, 2, 3].each.with_object([]) { |v, acc| acc << v * 2 } }
t("each: enumerator next and rewind") {
  e = [10, 20].each
  a = e.next
  b = e.next
  e.rewind
  c = e.next
  [a, b, c]
}
t("reverse_each: enumerator size") { [1, 2, 3].reverse_each.size }
t("combination: enumerator size") { [1, 2, 3, 4, 5].combination(2).size }
t("permutation: enumerator size") { [1, 2, 3, 4].permutation(2).size }

# --- Equal elements (which object wins & order) ---
t("uniq: 1 vs 1.0 keeps first") { [1, 1.0, 2.0, 2].uniq.map { |x| [x, x.class] } }
t("uniq: custom eql? keeps first") {
  a = [EqKey.new(1, :a), EqKey.new(2, :b), EqKey.new(1, :c)]
  a.uniq
}
t("uniq: block keeps first matching") {
  [EqKey.new(1, :a), EqKey.new(1, :b), EqKey.new(2, :c)].uniq(&:id)
}
t("intersection: 1 vs 1.0 keeps lhs") { ([1, 2.0] & [1.0, 2]).map { |x| [x, x.class] } }
t("union: 1 vs 1.0 keeps first") { ([1, 2.0] | [1.0, 2, 3]).map { |x| [x, x.class] } }
t("difference: 1 vs 1.0 removes equal") { [1, 2, 3] - [1.0, 3.0] }
t("uniq: -0.0 vs 0.0") { [-0.0, 0.0].uniq.map(&:to_s) }

# --- Frozen receivers (including no-ops) ---
t("compact!: frozen empty raises FrozenError") { [].freeze.compact! }
t("uniq!: frozen no duplicates raises FrozenError") { [1, 2].freeze.uniq! }
t("sort!: frozen single element raises FrozenError") { [1].freeze.sort! }
t("clear: frozen empty raises FrozenError") { [].freeze.clear }
t("reverse!: frozen empty raises FrozenError") { [].freeze.reverse! }

# --- Subclasses ---
t("select: subclass returns Array") { SubArr.new([1, 2, 3]).select(&:odd?).class }
t("map: subclass returns Array") { SubArr.new([1, 2, 3]).map { |x| x + 1 }.class }
t("slice: subclass returns subclass") { SubArr.new([1, 2, 3])[0, 2].class }
t("concat: subclass keeps subclass") { SubArr.new([1]).concat([2]).class }

# --- Self-referential arrays ---
t("self-ref: inspect") {
  a = [1]
  a << a
  a.inspect
}
# self-ref: == equal cyclic arrays moved to cases/crash_array_hard_1.rb (stack overflow in pure)
t("self-ref: flatten raises ArgumentError") {
  a = [1]
  a << a
  a.flatten
}

# --- Chained combinations ---
t("chain: flat_map filter_map uniq sort") {
  [[1, nil, 2], [2, 3], [nil, 4, 1]].flat_map { |x| x }.filter_map { |x| x * 2 if x && x > 1 }.uniq.sort
}
t("chain: each_with_index select map") {
  %w[a b c d e].each_with_index.select { |_, i| i.even? }.map { |v, i| "#{i}=#{v}" }
}
t("self-ref: == equal cyclic arrays") {
  a = [1]; a << a
  b = [1]; b << b
  a == b
}
