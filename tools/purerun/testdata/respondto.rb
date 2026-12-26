class NoAnswer; def respond_to?(m, p = false) = false; def to_s = "NA"; def to_str = "x"; def to_ary = [1]; def to_hash = {a: 1}; def to_int = 1; def coerce(o) = [o, 1]; def to_proc = proc { 1 }; def to_sym = :q; def message = "m"; end
class YesAnswer; def respond_to?(m, p = false) = true; end
n = NoAnswer.new; y = YesAnswer.new
t("no: to_s") { ["#{n}", "" "#{[n].join}", "%s" % n, [n, 1].join("-"), String(n), "a#{n}b", $stdout.class] }
t("no: + str") { "a" + n }
t("no: ==") { ["x" == n, [1] == n, {a: 1} == n] }
t("no: <=>") { ["x" <=> n, [1] <=> n] }
t("no: array") { [[n].flatten.size, Array(n).size] }
t("no: int") { [1, 2][n] }
t("no: coerce") { 1 + n }
t("no: proc") { [1].map(&n) }
t("no: splat") { a, b = n; b }
t("no: merge") { {}.merge(n) }
t("no: raise") { raise "x#{n}" }
t("no: index") { "abc".index(n) }
t("yes: to_s") { "#{y}".start_with?("#<YesAnswer") }
t("yes: ==") { ["x" == y, {a: 1} == y] }
t("yes: + str") { "a" + y }
t("yes: flatten") { [y].flatten }
class OneArg; def respond_to?(m) = m == :to_str; def to_str = "x"; end
t("one arg") { o = OneArg.new; ["a" + o, "x" == o, "x" <=> o] }
class PrivConv; private def to_str = "x"; private def to_ary = [1]; end
t("private") { o = PrivConv.new; [("a" + o rescue $!.class), "x" == o, [1] == o, [0].concat(o)] }
