require "delegate"
class K
  def a(*r, **k) = [r, k]
  def b(h) = h
  def c(x, y: 1) = [x, y]
  def d = yield(1, z: 2)
  def e(h = {}) = h
  def self.k = 1
  protected def p1(x: 0) = x
end
class DK < DelegateClass(K)
  def c(x, y: 5) = super(x, y: y)
  def q = p1(x: 3)
end
d = DK.new(K.new)
t("args") { [d.a, d.a(1), d.a(1, k: 2), d.a({k: 2}), d.a(**{}), d.a({}), d.a(1, "s" => 1)] }
t("hash last") { [d.b({a: 1}), d.b(a: 1), d.b({}), d.e, d.e({}), d.e(x: 1)] }
t("super") { [d.c(1), d.c(1, y: 2)] }
t("block") { d.d { |x, z:| [x, z] } }
t("missing kw") { d.c(1, zz: 2) }
t("wrong args") { d.b }
t("protected") { d.q }
t("arity") { [d.method(:a).arity, DK.instance_method(:c).arity] }
t("simple") { s = SimpleDelegator.new(K.new); [s.a(1, k: 2), s.a({k: 2}), s.b({a: 1}), s.b(a: 1), s.c(1, y: 2)] }
t("array") { x = DelegateClass(Array).new([3, 1]); [x.sort, x.sum, x.first(1), x == [3, 1], [3, 1] == x, x.map { |q| q + 1 }, x.push(5).size, x.pack("CC").size] }
t("hash") { x = DelegateClass(Hash).new({a: 1}); x.store(:b, {c: 1}); x[:d] = {}; [x.merge(b: 2), x.key?(:a), x.to_h] }
