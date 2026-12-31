# what a multiple assignment converts with #to_ary
class TA; def initialize(*a) = @a = a; def to_ary = ($n += 1; @a); end
$n = 0
t("ma1") { (a, b), c = TA.new(1, 2), 3; [a, b, c, $n] }
t("ma2") { x = TA.new(1, TA.new(2, 3)); r = (a, (b, c) = x); [r.equal?(x), a, b, c, $n] }
t("ma3") { r = []; for a, (b, *c) in [TA.new(1, TA.new(2, 3, 4)), [5, 6]]; r << [a, b, c]; end; r }
module A1; end
t("ma4") { r = []; for A1::B, x in [[1, 2]]; r << [A1::B, x]; end; r }
t("ma4b") { (A1::C, x), *A1::D = TA.new(1, 2), 3, 4; [A1::C, x, A1::D] }
t("ma5") { a, b = Object; [a, b] }
t("ma6") { o = Object.new; def o.to_ary = 5; a, b = o }
t("ma7") { o = Object.new; def o.to_ary = nil; a, b = o; [a.equal?(o), b] }
t("ma8") { o = Class.new(BasicObject) { def m = 1 }.new; a, b = o; [a.m, b] }
t("ma9") { o = Object.new; def o.method_missing(n, *) = n == :to_ary ? [7, 8] : super; def o.respond_to_missing?(n, p) = n == :to_ary; a, b = o; [a, b] }
t("ma10") { a, *b = nil; [a, b] }
t("ma11") { a, b = *TA.new(1), 2; [a.class, b] }
t("ma12") { (a, (b, (c, *d))), e = [1, [2, TA.new(3, 4, 5)]], 6; [a, b, c, d, e] }
t("ma13") { h = {k: [1, [2, 3]]}; h.map { |k, (x, (y, z))| [k, x, y, z] } }
t("ma14") { [[1, TA.new(2, 3)]].each { |a, (b, c)| return_ = [a, b, c]; break return_ } }
t("ma15") { a = b = c = nil; a, b, c = (b, c = 1, 2), 3; [a, b, c] }
t("ma16") { s = +""; o = Object.new; o.define_singleton_method(:x=) { |v| s << "x#{v}" }; o.define_singleton_method(:y=) { |v| s << "y#{v}" }; (o.x, o.y), o.x = TA.new(1, 2), 3; s }
class W17; attr_reader :w; def go = (self.zz, self.qq = TA.new(1, 2); @w); private def zz=(v); @w = v; end; private def qq=(v); @w = [@w, v]; end; end
t("ma17") { W17.new.go }
t("ma18") { a = [1, 2, 3]; i = 0; a[i], a[i += 1] = a[i += 1], a[0]; [a, i] }
t("ma19") { ->((a, b), c) { [a, b, c] }.call(TA.new(1, 2), 3) }
t("ma20") { big = (1..200).to_a; eval("(" + (1..200).map { "v#{_1}" }.join(",") + "), w = TA.new(*big), 9; [v1, v128, v200, w]") }
t("ma21") { while true; a, b = TA.new(1, 2); break [a, b]; end }
t("ma22") { l = __LINE__; a, b =
  TA.new(__LINE__ - l, 2)
  a }
