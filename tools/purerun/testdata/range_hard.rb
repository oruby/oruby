# Hard cases for Range (no # class: header)

class SubRange < Range; end

class ToIntOk
  def initialize(n); @n = n; end
  def to_int; @n; end
end

class SuccVal
  include Comparable
  attr_reader :n
  def initialize(n); @n = n; end
  def <=>(other); other.is_a?(SuccVal) ? @n <=> other.n : nil; end
  def succ; SuccVal.new(@n + 1); end
  def inspect; "S(#{@n})"; end
end

# --- Construction & basic properties ---
t("new: exclude_end true") { Range.new(1, 5, true).to_a }
t("new: endless nil end") { r = Range.new(3, nil); [r.begin, r.end, r.exclude_end?] }
t("new: beginless nil begin") { r = Range.new(nil, 3); [r.begin, r.end, r.exclude_end?] }
t("new: both nil") { r = (nil..nil); [r.begin, r.end, r.exclude_end?] }
t("new: bad value raises ArgumentError") { Range.new(1, "a") }
t("freeze: range is frozen by default") { (1..5).frozen? }

# --- include? / member? / cover? ---
t("cover?: float inside int range") { (1..5).cover?(2.5) }
t("include?: float inside int range") { (1..5).include?(2.5) }
t("cover?: exclusive endpoint excluded") { (1...5).cover?(5) }
t("cover?: float just below exclusive endpoint") { (1...5).cover?(4.999) }
t("cover?: range inside range") { (1..10).cover?(2..5) }
t("cover?: exclusive range equal to inclusive") { (1..5).cover?(1...6) }
t("cover?: endless range inside endless") { (1..).cover?(5..) }
t("cover?: endless range not inside finite") { (1..10).cover?(5..) }
t("cover?: beginless range inside beginless") { (..10).cover?(..5) }
t("cover?: string range cover vs include") { [("a".."c").cover?("ab"), ("a".."c").include?("ab")] }
t("cover?: endless string range") { ("b"..).cover?("z") }
t("cover?: beginless int range") { (..5).cover?(-100) }
t("include?: endless int range raises TypeError or works") { (1..).include?(5) }
t("include?: endless int range float") { (1..).include?(2.5) }
t("include?: empty range") { (5..1).include?(3) }
t("cover?: empty range") { (5..1).cover?(3) }
t("include?: custom succ endpoints") { (SuccVal.new(1)..SuccVal.new(5)).include?(SuccVal.new(3)) }
t("cover?: non-comparable returns false") { (1..5).cover?("a") }
t("===: matches inside range") { (1..5) === 3 }
t("===: float inside int range") { (1..5) === 2.5 }

# --- overlap? ---
t("overlap?: disjoint ranges") { (1..3).overlap?(4..6) }
t("overlap?: touching inclusive ranges") { (1..3).overlap?(3..5) }
t("overlap?: touching exclusive range") { (1...3).overlap?(3..5) }
t("overlap?: endless with finite") { (5..).overlap?(1..5) }
t("overlap?: endless with disjoint finite") { (5..).overlap?(1..4) }
t("overlap?: beginless with endless overlapping") { (..5).overlap?(3..) }
t("overlap?: beginless with endless disjoint") { (..2).overlap?(3..) }
t("overlap?: empty range returns false") { (5..1).overlap?(1..10) }
t("overlap?: non-range raises TypeError") { (1..5).overlap?(3) }
t("overlap?: float ranges") { (1.0...2.0).overlap?(2.0..3.0) }

# --- size ---
t("size: inclusive integer range") { (1..5).size }
t("size: exclusive integer range") { (1...5).size }
t("size: empty integer range") { (5..1).size }
t("size: endless integer range is Infinity") { (1..).size }
t("size: beginless integer range is Infinity") { (..5).size }
t("size: both nil is Infinity") { (nil..nil).size }
t("size: float inclusive range") { (1.0..5.0).size }
t("size: float exclusive range") { (1.0...5.0).size }
t("size: string range returns nil") { ("a".."z").size }

# --- count ---
t("count: no arg on integer range") { (1..10).count }
t("count: with arg") { (1..5).count(3) }
t("count: with arg outside range") { (1..5).count(9) }
t("count: with block") { (1..6).count(&:even?) }
t("count: endless range without arg is Infinity") { (1..).count }

# --- each / step ---
t("each: break with value") { (1..10).each { |x| break x * 2 if x == 4 } }
t("each: next skips") {
  out = []
  (1..4).each { |x| next if x.even?; out << x }
  out
}
t("each: enumerator size on int range") { (1..5).each.size }
t("each: beginless raises TypeError") { (..5).each { } }
t("step: integer step") { (1..10).step(3).to_a }
t("step: float step") { (0.0..1.0).step(0.5).to_a }
t("step: endless range step take") { (0..).step(2).take(4) }
t("step: zero step raises ArgumentError") { (1..5).step(0).to_a }
t("step: negative step on ascending range raises ArgumentError") { (1..5).step(-1).to_a }
t("step: enumerator size") { (1..10).step(3).size }
t("step: keyword by and to") { (1..).step(by: 3).take(4) }

# --- bsearch ---
t("bsearch: find minimum mode") { (1..100).bsearch { |x| x >= 42 } }
t("bsearch: find minimum not found") { (1..10).bsearch { |x| x >= 20 } }
t("bsearch: find any mode") { (1..10).bsearch { |x| 5 <=> x } }
t("bsearch: float range find minimum") { (0.0..10.0).bsearch { |x| x >= 3.5 } >= 3.5 }
t("bsearch: endless range find minimum") { (1..).bsearch { |x| x * x >= 100 } }
t("bsearch: without block returns Enumerator") { (1..5).bsearch.class }
t("bsearch: string range raises TypeError") { ("a".."z").bsearch { |x| x >= "m" } }

# --- min / max / minmax ---
t("min: with n") { (1..5).min(2) }
t("max: with n") { (1..5).max(2) }
t("min: empty range") { (5..1).min }
t("max: empty range") { (5..1).max }
t("minmax: basic") { (1..5).minmax }
t("max: endless raises RangeError") { (1..).max }
t("min: beginless raises RangeError") { (..5).min }
t("max: exclusive float raises TypeError") { (1.0...5.0).max }
t("min: with block") { (1..5).min { |a, b| b <=> a } }
t("max: with block") { (1..5).max { |a, b| b <=> a } }

# --- first / last / to_a / % ---
t("first: with n") { (10..20).first(3) }
t("first: float n truncated") { (10..20).first(2.9) }
t("first: to_int n") { (10..20).first(ToIntOk.new(2)) }
t("first: beginless raises RangeError") { (..5).first }
t("last: with n") { (1..5).last(2) }
t("last: exclusive range") { (1...5).last }
t("last: endless raises RangeError") { (1..).last }
t("to_a: endless raises RangeError") { (1..).to_a }
t("to_a: beginless raises TypeError") { (..5).to_a }
t("%: step alias") { (1..10 % 3).to_a }

# --- eql? / == / hash / subclass / chain ---
t("==: int and float endpoints equal") { (1..5) == (1.0..5.0) }
t("eql?: int and float endpoints not eql") { (1..5).eql?(1.0..5.0) }
t("eql?: same endpoints and exclude_end") { (1...5).eql?(1...5) }
t("==: different exclude_end") { (1..5) == (1...5) }
t("subclass: inspect preserves class or format") { SubRange.new(1, 3).class }
t("chain: step select map take") { (1..).step(2).lazy.select { |x| x % 3 == 0 }.map { |x| x * 10 }.take(3).to_a }
