require "delegate"
class TA; def to_ary = [1]; def ==(o) = o == [1] ? :yes : false; end
class TH; def to_hash = {a: 1}; def ==(o) = o == {a: 1}; end
class TS; def to_str = "a"; def ==(o) = o == "a"; end
class TN; def to_ary = [1]; end
class RM; def respond_to_missing?(m, p) = m.to_s.start_with?("to_"); def method_missing(m, *a) = 1; def ==(o) = :rm; end
class RO; def respond_to?(m, p = false) = m == :to_ary; def ==(o) = true; end
class PR; private def to_ary = [1]; def ==(o) = true; end
class PV; protected def to_str = "a"; protected def pv = 1; def ==(o) = true; def ask(o, *a) = o.respond_to?(:pv, *a); end
class BO < BasicObject; def ==(o) = true; end
t("ary") { [TA, TN, RM, RO, PR, BO].map { |c| [1] == c.new } }
t("hash") { [TH, RM, RO, BO].map { |c| ({a: 1}) == c.new } }
t("str") { [TS, RM, RO, PV, BO].map { |c| "a" == c.new } }
t("eql") { [[1].eql?(TA.new), {a: 1}.eql?(TH.new), "a".eql?(TS.new)] }
t("neq") { [[1] != TA.new, {a: 1} != TH.new, "a" != TS.new] }
t("nested") { [[[1]] == [TA.new], {a: [1]} == {a: TA.new}, [[1]].include?(TA.new), [[1]].index(TA.new), ["a"].include?(TS.new)] }
t("case") { [("a" === TS.new), ([1] === TA.new)] }
t("simple") { d = SimpleDelegator.new([1]); [[1] == d, d == [1], ({a: 1}) == SimpleDelegator.new({a: 1}), "x" == SimpleDelegator.new("x"), [d, 3].include?([1]), [[1]].include?(d), 1.0 == SimpleDelegator.new(1), :a == SimpleDelegator.new(:a), nil == SimpleDelegator.new(nil), (1..2) == SimpleDelegator.new(1..2)] }
t("<=>") { [([1] <=> SimpleDelegator.new([1])), ("a" <=> SimpleDelegator.new("a")), (1 <=> SimpleDelegator.new(1))] }
t("others") { [[1] == nil, [1] == 1, [1] == "a", {} == [], "a" == :a, [] == Object.new] }
t("respond_to? protected") { o = PV.new; [o.respond_to?(:pv), o.respond_to?(:pv, true), o.ask(PV.new), o.ask(PV.new, true), PV.new.respond_to?(:ask)] }
t("defined protected") { defined?(PV.new.pv) }
t("safe") { [[1], {a: 1}, "a"].map { |x| x == Class.new { def respond_to?(*) = raise("boom") }.new rescue $!.message } }
t("deleg conversions") { d = SimpleDelegator.new([1, 2]); [[0] + d, [0, *d], [[1], d].flatten, Array(d), [3].concat(d), "a" + SimpleDelegator.new("b"), File.join("a", SimpleDelegator.new("b")), {b: 1}.merge(SimpleDelegator.new({c: 2}))] }
