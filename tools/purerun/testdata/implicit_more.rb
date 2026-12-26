# conversions after a class starts or stops answering
class Late; end
late = Late.new
t("late no") { [late].flatten.size }
class Late; def to_ary = [1, 2]; end
t("late to_ary") { [late].flatten }
class Late; undef_method :to_ary; end
t("late undef") { [late].flatten.size }
class Late; def method_missing(m, *) = m == :to_ary ? [3] : super; end
t("late mm") { [late].flatten }
class Late; def respond_to_missing?(*) = false; end
t("late rtm") { [late].flatten.size }
class Late2; end
l2 = Late2.new
t("late2 no") { [l2].flatten.size }
def l2.method_missing(m, *) = m == :to_ary ? [4] : super
t("late2 singleton mm") { [l2, Late2.new].flatten.size.then { |n| [n, [l2].flatten] } }
module LateMod; def respond_to?(m, p = false) = m == :to_ary; def method_missing(m, *) = [5]; end
l3 = Late2.new
t("late3 no") { [l3].flatten.size }
Late2.include LateMod
t("late3 included") { [l3].flatten }
FA = Class.new { def a = 1 }.freeze
FB = Class.new.freeze
t("near 1") {"a".index(1)}
t("near 2") {"a".rindex(1)}
t("near 3") {"a".byteindex(nil)}
t("near 4") {"a".index(nil)}
t("near 5") {"a".rindex(nil)}
t("near 6") {"a".byterindex(1)}
t("near 7") {[[1,2],[3]].transpose}
t("near 8") {[1].transpose}
t("near 9") {[[1],[1,2,3]].to_h}
t("near 10") {[1].to_h}
t("near 11") {{a: 1}<=1}
t("near 12") {"a".upto(1){}}
t("near 13") {FA.send(:private,:a)}
t("near 14") {FB.send(:private)}
t("near 15") {Struct.new(1)}
t("near 16") {Struct.new(nil).name}
t("near 17") {Struct.new("x")}
t("near 18") {Struct.new(nil,:a).members}
t("near 19") {[].transpose}
t("near 20") {[[],[]].transpose}
t("near 21") {[[1,2],[3,4]].transpose}
t("near 22") {"a".upto("e").to_a}
t("near 23") {"a".upto("e",true).to_a}
t("near 24") {"9".upto("11").to_a}
t("near 25") {{a: 1}<{a: 1,b: 2}}
t("near 26") {{a: 1}>{}}
t("near 27") {{a: 1}>=nil}
t("near 28") {"a".upto("c").size}
t("near 29") {"%{a}" % 1}
t("near 30") {"%<a>d" % {a: 1}}
t("near 31") {"%d" % nil}
t("near 32") {[[1,2],3].to_h}
t("near 33") {[1,2].to_h{|x|[x]}}
t("near 34") {"abc".tap{|s| s[1]=1}}
t("near 35") {"%s %s" % [1,[2]]}
t("near 36") {"%d" % [[1]]}
t("near 37") {"%s" % [nil]}
t("near 38") {"%s" % {a: 1}}
t("near 39") {"a".upto("c"){|x| break x}}
t("near 40") {r=[];x="a".upto("c"){|y| r<<y};[x,r]}
t("near 41") {"%{a}" % [{a: 1}]}
