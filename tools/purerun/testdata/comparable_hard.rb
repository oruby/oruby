# Hard cases for Comparable (no # class: header)

class CVal
  include Comparable
  attr_reader :v
  def initialize(v); @v = v; end
  def <=>(other)
    return @v <=> other.v if other.is_a?(CVal)
    return @v <=> other if other.is_a?(Numeric)
    nil
  end
  def inspect; "C(#{@v})"; end
end

class CCount
  include Comparable
  attr_reader :v, :calls
  def initialize(v); @v = v; @calls = 0; end
  def <=>(other)
    @calls += 1
    other.is_a?(CCount) ? @v <=> other.v : nil
  end
end

class CBadCmp
  include Comparable
  def initialize(ret); @ret = ret; end
  def <=>(_other); @ret; end
end

class CRaisingCmp
  include Comparable
  def <=>(_other); raise "cmp_boom"; end
end

class CSubVal < CVal
  def ==(other); other.is_a?(CVal) && @v == other.v; end
end

class CFloatCmp
  include Comparable
  attr_reader :v
  def initialize(v); @v = v; end
  def <=>(other); other.is_a?(CFloatCmp) ? @v <=> other.v : nil; end
end

# --- Basic comparisons ---
t("<: less equal greater") { [CVal.new(1) < CVal.new(2), CVal.new(2) < CVal.new(2), CVal.new(3) < CVal.new(2)] }
t("<=: less equal greater") { [CVal.new(1) <= CVal.new(2), CVal.new(2) <= CVal.new(2), CVal.new(3) <= CVal.new(2)] }
t(">: less equal greater") { [CVal.new(3) > CVal.new(2), CVal.new(2) > CVal.new(2), CVal.new(1) > CVal.new(2)] }
t(">=: less equal greater") { [CVal.new(3) >= CVal.new(2), CVal.new(2) >= CVal.new(2), CVal.new(1) >= CVal.new(2)] }
t("==: equal and unequal") { [CVal.new(2) == CVal.new(2), CVal.new(2) == CVal.new(3)] }
t("==: with mixed numeric via <=>") { [CVal.new(5) == 5, CVal.new(5) == 5.0, CVal.new(5) == 6] }
t("==: same object skips <=>") {
  c = CCount.new(10)
  [c == c, c.calls]
}
t("==: raising <=> on self still returns true") {
  r = CRaisingCmp.new
  r == r
}
t("==: non-comparable returns false") { CVal.new(1) == "nope" }
t("==: <=> returning nil returns false") { CBadCmp.new(nil) == CBadCmp.new(nil) }
t("==: <=> returning non-numeric returns false") { CBadCmp.new("bad") == CBadCmp.new("bad") }
t("==: <=> raising propagates on different object") {
  CRaisingCmp.new == CRaisingCmp.new
}

# --- Invalid <=> returns ---
t("<: <=> returning nil raises ArgumentError") { CBadCmp.new(nil) < CBadCmp.new(nil) }
t("<=: <=> returning nil raises ArgumentError") { CBadCmp.new(nil) <= CBadCmp.new(nil) }
t(">: <=> returning nil raises ArgumentError") { CBadCmp.new(nil) > CBadCmp.new(nil) }
t(">=: <=> returning nil raises ArgumentError") { CBadCmp.new(nil) >= CBadCmp.new(nil) }
t("<: <=> returning string raises ArgumentError") { CBadCmp.new("x") < CBadCmp.new("x") }
t("<: <=> returning float 0.5 works") { CBadCmp.new(0.5) < CBadCmp.new(0.5) }
t("<: <=> returning negative float works") { CBadCmp.new(-0.5) < CBadCmp.new(-0.5) }
t(">: <=> returning positive bignum works") { CBadCmp.new(2**100) > CBadCmp.new(2**100) }
t("<: <=> returning negative bignum works") { CBadCmp.new(-(2**100)) < CBadCmp.new(-(2**100)) }
t("<: <=> returning 0 is false") { CBadCmp.new(0) < CBadCmp.new(0) }
t("<=: <=> returning 0 is true") { CBadCmp.new(0) <= CBadCmp.new(0) }
t(">=: <=> returning 0 is true") { CBadCmp.new(0) >= CBadCmp.new(0) }
t("<: non-comparable raises ArgumentError") { CVal.new(1) < "a" }

# --- between? ---
t("between?: inside range") { CVal.new(5).between?(CVal.new(1), CVal.new(10)) }
t("between?: equal to lower bound") { CVal.new(1).between?(CVal.new(1), CVal.new(10)) }
t("between?: equal to upper bound") { CVal.new(10).between?(CVal.new(1), CVal.new(10)) }
t("between?: below lower bound") { CVal.new(0).between?(CVal.new(1), CVal.new(10)) }
t("between?: above upper bound") { CVal.new(11).between?(CVal.new(1), CVal.new(10)) }
t("between?: inverted bounds returns false") { CVal.new(5).between?(CVal.new(10), CVal.new(1)) }
t("between?: with numeric bounds") { CVal.new(3).between?(1, 5.0) }
t("between?: non-comparable raises ArgumentError") { CVal.new(5).between?("a", "z") }

# --- clamp (two args) ---
t("clamp: two args below min") { CVal.new(0).clamp(CVal.new(2), CVal.new(8)) }
t("clamp: two args inside") { CVal.new(5).clamp(CVal.new(2), CVal.new(8)) }
t("clamp: two args above max") { CVal.new(10).clamp(CVal.new(2), CVal.new(8)) }
t("clamp: two args equal min and max") { CVal.new(5).clamp(CVal.new(3), CVal.new(3)) }
t("clamp: two args nil min") { CVal.new(1).clamp(nil, CVal.new(5)) }
t("clamp: two args nil min above max") { CVal.new(9).clamp(nil, CVal.new(5)) }
t("clamp: two args nil max") { CVal.new(1).clamp(CVal.new(5), nil) }
t("clamp: two args nil max above min") { CVal.new(9).clamp(CVal.new(5), nil) }
t("clamp: two args both nil returns self") { v = CVal.new(5); v.clamp(nil, nil).equal?(v) }
t("clamp: two args min > max raises ArgumentError") { CVal.new(5).clamp(CVal.new(8), CVal.new(2)) }
t("clamp: two args non-comparable min raises ArgumentError") { CVal.new(5).clamp("a", CVal.new(8)) }

# --- clamp (Range arg) ---
t("clamp: inclusive range below") { CVal.new(1).clamp(CVal.new(2)..CVal.new(8)) }
t("clamp: inclusive range inside") { CVal.new(5).clamp(CVal.new(2)..CVal.new(8)) }
t("clamp: inclusive range above") { CVal.new(9).clamp(CVal.new(2)..CVal.new(8)) }
t("clamp: endless range below") { CVal.new(1).clamp(CVal.new(5)..) }
t("clamp: endless range above") { CVal.new(9).clamp(CVal.new(5)..) }
t("clamp: beginless range below") { CVal.new(1).clamp(..CVal.new(5)) }
t("clamp: beginless range above") { CVal.new(9).clamp(..CVal.new(5)) }
t("clamp: exclusive range raises ArgumentError") { CVal.new(5).clamp(CVal.new(2)...CVal.new(8)) }
t("clamp: empty range raises ArgumentError") { CVal.new(5).clamp(CVal.new(8)..CVal.new(2)) }
t("clamp: non-range single arg raises TypeError") { CVal.new(5).clamp(1) }
t("clamp: nil single arg raises TypeError") { CVal.new(5).clamp(nil) }
t("clamp: float-like NaN returns NaN") { CFloatCmp.new(Float::NAN).clamp(CFloatCmp.new(1.0)..CFloatCmp.new(5.0)).v.nan? }
t("clamp: too many args raises ArgumentError") { CVal.new(5).clamp(1, 2, 3) }

# --- Sorting & Enumerable integration ---
t("sort: custom comparable array") { [CVal.new(3), CVal.new(1), CVal.new(2)].sort }
t("min: custom comparable array") { [CVal.new(3), CVal.new(1), CVal.new(2)].min }
t("max: custom comparable array") { [CVal.new(3), CVal.new(1), CVal.new(2)].max }
t("minmax: custom comparable array") { [CVal.new(3), CVal.new(1), CVal.new(2)].minmax }
t("subclass: overrides == cleanly") { CSubVal.new(5) == CVal.new(5) }
t("chain: map clamp sort uniq") {
  [0, 3, 5, 10, 2, 9].map { |n| CVal.new(n).clamp(2..8) }.sort.uniq
}
