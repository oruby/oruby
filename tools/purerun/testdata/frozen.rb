require "delegate"
o = Object.new.freeze
t("dsm") { o.define_singleton_method(:x) { 1 } }
t("def o.x") { def o.x = 1 }
t("sclass def") { class << o; def y = 1; end }
t("sclass dm") { o.singleton_class.define_method(:q) { 1 } }
t("sclass undef") { o.singleton_class.send(:undef_method, :to_s) }
t("sclass alias") { o.singleton_class.send(:alias_method, :zz, :to_s) }
t("sclass vis") { o.singleton_class.send(:private, :to_s) }
t("extend") { o.extend(Comparable) }
C0 = Class.new { def a = 1 }.freeze
t("frozen class dm") { C0.define_method(:x) { 1 } }
t("frozen class def") { C0.class_eval { def y = 1 } }
t("frozen class remove") { C0.send(:remove_method, :a) }
t("frozen class attr") { C0.send(:attr_accessor, :b) }
t("frozen class include") { C0.include(Comparable) }
t("frozen class const") { C0.const_set(:X, 1) }
t("frozen class cvar") { C0.class_variable_set(:@@x, 1) }
t("frozen sclass frozen?") { [o.singleton_class.frozen?, Object.new.singleton_class.frozen?] }
class FS; def to_str = "b"; end
s = SimpleDelegator.new("b")
class MM; def respond_to_missing?(m, p) = m == :to_str; def method_missing(m, *a) = m == :to_str ? "b" : super; end
[s, FS.new, MM.new].each_with_index { |x, i|
  t("+ #{i}") { "a" + x }
  t("<< #{i}") { "a".dup << x }
  t("<=> #{i}") { ["a" <=> x, "b" <=> x] }
  t("casecmp #{i}") { ["B".casecmp(x), "B".casecmp?(x)] }
  t("include #{i}") { ["abc".include?(x), "abc".index(x), "bc".start_with?(x), "ab".end_with?(x), "abc".count(x), "abc".delete(x)] }
  t("sub #{i}") { ["abc".sub(x, "z"), "abc".sub("b", x), "abc".tr(x, "q"), "abc".split(x), "abc".partition(x), "abc".gsub(x, x)] }
  t("join #{i}") { [["a", x].join(x), File.join("a", x), File.basename(x), "%s" % x, "a".center(5, x), "abc".insert(1, x), "abc".replace(x)] }
  t("regexp #{i}") { [/b/.match(x)&.to_s, /b/ =~ x, /b/ === x, Regexp.escape(x), Regexp.union(x, "c")] }
  t("conv #{i}") { [String(x), Integer(SimpleDelegator.new("12")), Float("1"), :a <=> x, x.to_sym] }
}
a = SimpleDelegator.new([1]); h = SimpleDelegator.new({c: 1})
t("ary") { [[1] <=> a, [0] + a, [1, 2] - a, [1, 2] & a, [2] | a, [[1], a].flatten, [0].concat(a), [0].zip(a), [0].replace(a), [[1, 2]].to_h { a + [2] }, [0].product(a), [a, [2]].transpose] }
t("hash") { [{a: 1}.merge(h), {a: 1}.update(h), {}.replace(h), Hash(h), Hash[h], {c: 1}.eql?(h), {**h}] }
t("num") { n = SimpleDelegator.new(2); [1 <=> n, 1 + n, 5 / n, [1, 2, 3][n], "a" * n, [0] * n, Integer(n), 2.0 * n] }
