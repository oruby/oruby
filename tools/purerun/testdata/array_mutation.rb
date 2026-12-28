# Arrays that the block (or a method of an element) changes while a method
# loops over them: the loop must see the live Array, never freed or reused
# storage. The sizes cover inline (<= 4) and separate buffers.
MUT = {
  push:    ->(a) { a << 77 << 78 << 79 << 80 },
  clear:   ->(a) { a.clear },
  replace: ->(a) { a.replace([91, 92]) },
  pop:     ->(a) { a.pop },
  shift:   ->(a) { a.shift },
  unshift: ->(a) { a.unshift(60, 61, 62) },
  concat:  ->(a) { a.concat([1] * 30) },
}
# what else is allocated right after the change must stay as it is
def other = [:o, "s1", "s2", "s3", "s4", "s5", "s6", :o]

def mutate(size, mut)
  a = (1..size).to_a
  o = nil
  n = 0
  r = yield a, -> { (mut.(a); o = other) if (n += 1) == 1; raise "endless" if n > 200 }
  raise "another Array was changed: #{o.inspect}" unless o.nil? || o == other
  [r.equal?(a) ? :self : r, a]
end

CASES = {
  "flat_map"  => ->(a, f) { a.flat_map { |x| f.(); [x] } },
  "to_h"      => ->(a, f) { a.to_h { |x| f.(); [x, 1] } },
  "all?"      => ->(a, f) { r = []; [a.all? { |x| f.(); r << x }, r] },
  "none?"     => ->(a, f) { r = []; [a.none? { |x| f.(); r << x; false }, r] },
  "filter_map" => ->(a, f) { a.filter_map { |x| f.(); x } },
  "index"     => ->(a, f) { r = []; [a.index { |x| f.(); r << x; false }, r] },
  "rindex"    => ->(a, f) { r = []; [a.rindex { |x| f.(); r << x; false }, r] },
  "uniq"      => ->(a, f) { a.uniq { |x| f.(); x } },
  "uniq!"     => ->(a, f) { a.uniq! { |x| f.(); x } },
  "select!"   => ->(a, f) { a.select! { |x| f.(); x.to_i.odd? } },
  "reject!"   => ->(a, f) { a.reject! { |x| f.(); x.to_i.odd? } },
  "keep_if"   => ->(a, f) { a.keep_if { |x| f.(); x.to_i.odd? } },
  "delete_if" => ->(a, f) { a.delete_if { |x| f.(); x.to_i.odd? } },
  "sort!"     => ->(a, f) { a.sort! { |x, y| f.(); y <=> x } },
  "fill"      => ->(a, f) { a.fill { |i| f.(); i * 10 } },
  "zip"       => ->(a, f) { r = []; a.zip([1, 2]) { |x| f.(); r << x }; r },
  "product"   => ->(a, f) { r = []; a.product([1, 2]) { |x| f.(); r << x }; r },
  "bsearch"   => ->(a, f) { a.bsearch { |x| f.(); x.to_i >= 2 } },
  "min"       => ->(a, f) { a.min { |x, y| f.(); y <=> x } },
}
CASES.each do |name, body|
  [3, 4, 5, 8].each do |size|
    MUT.each { |mn, mut| t("#{name}: #{size} #{mn}") { mutate(size, mut, &body) } }
  end
end

# the same from a method of an element
def with_elem(meth, &body)
  a = []
  k = Class.new { define_method(meth) { |*x| a.concat([0] * 9) if a.size < 9; body.(*x) } }
  a << k.new << "b" << "c"
end
t("join: to_s") { with_elem(:to_s) { "K" }.join("-") }
t("inspect: element") { with_elem(:inspect) { "K" }.inspect }
t("flatten: to_ary") { with_elem(:to_ary) { [:x] }.flatten }
t("include?: ==") { with_elem(:==) { |_| false }.include?("c") }
t("select!: raise keeps the rest") { a = (1..8).to_a; (a.select! { |x| raise "x" if x == 5; x.odd? } rescue 0); a }
t("select!: break keeps the rest") { a = (1..8).to_a; a.select! { |x| break if x == 5; x.odd? }; a }
t("reject!: frozen in the block") { a = (1..8).to_a; a.reject! { |x| a.freeze if x == 3; x == 1 } }
class CmpNil; def <=>(_) = nil; end
t("sort: error names") { [3, CmpNil.new].sort }
t("sort: error names, strings") { [3, "a"].sort }
t("sort!: raise leaves self") { a = [3, 1, 2]; (a.sort! { raise "x" } rescue 0); a }
