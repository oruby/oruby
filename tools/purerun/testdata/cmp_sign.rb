# the answer of <=> or a block that is no Integer is compared with 0
A = [3, 1, 2, 9, 4, 7, 5, 8, 6, 0]
class ByFloat; attr_reader :v; def initialize(v) = @v = v; def <=>(o) = (v - o.v) * 0.1; end
class ByBig; attr_reader :v; def initialize(v) = @v = v; def <=>(o) = (v - o.v) * 2**70; end
t("sort Float") { A.sort { |x, y| (x - y) * 0.1 } }
t("sort big") { A.sort { |x, y| (x - y) * 2**70 } }
t("sort Rational") { A.sort { |x, y| Rational(x - y, 7) } }
t("sort! Float") { A.dup.sort! { |x, y| (y - x) * 0.3 } }
t("sort NaN") { A.sort { Float::NAN }.size }
t("min max") { [A.min { |x, y| (x - y) * 0.1 }, A.max { |x, y| (x - y) * 0.1 }, A.minmax { |x, y| (x - y) * 0.1 }] }
t("min(n) max(n)") { [A.min(3) { |x, y| (x - y) * 0.1 }, A.max(3) { |x, y| (x - y) * 2**70 }] }
t("each_entry") { A.each_entry.sort { |x, y| (x - y) * 0.1 } }
t("Range#sort") { (1..5).sort { |x, y| (y - x) * 0.1 } }
[ByFloat, ByBig].each do |c|
  t("#{c} sort") { A.map { c.new(_1) }.sort.map(&:v) }
  t("#{c} min") { [A.map { c.new(_1) }.min.v, A.map { c.new(_1) }.minmax.map(&:v)] }
  t("#{c} sort_by") { [A.sort_by { c.new(_1) }, A.min_by { c.new(_1) }, A.max_by { c.new(_1) }] }
  t("#{c} Range") { r = c.new(1)..c.new(5); [r.cover?(c.new(3)), r.cover?(c.new(6)), r === c.new(1), r.include?(c.new(0))] }
end
t("String") { A.sort { "x" } }
t("Symbol") { A.sort { :a } }
t("Class") { [2, 1].sort { Object } }
