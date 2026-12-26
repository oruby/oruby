class NoAnswer; def respond_to?(m, p = false) = false; def to_s = "NA"; def to_str = "x"; def to_ary = [1]; end
class MM; def method_missing(m, *a) = m == :to_str ? "x" : m == :to_ary ? [1] : m == :to_int ? 1 : super; end
class YesAnswer; def respond_to?(m, p = false) = true; end
n = NoAnswer.new; f = MM.new; y = YesAnswer.new
t(1){"#{n}"}; t(2){[n].join}; t(3){"%s" % n}; t(4){[n,1].join("-")}; t(5){String(n)}; t(6){n.to_s}
t(:mm1){"a"+f}; t(:mm2){[f].flatten}; t(:mm3){"x"==f}; t(:mm4){[1,2][f]}; t(:mm5){Array(f)}; t(:mm6){File.join("a",f)}; t(:mm7){"abc".sub(f,"z")}; t(:mm8){a,b=f;[a.class,b]}; t(:mm9){[[0],f].to_h}; t(:mm10){1.respond_to?(f)}; t(:mm11){"abc".index(f)}; t(:mm12){"x"<=>f}; t(:mm13) {[1]<=>f}; t(:mm14){5.to_s(f)}; t(:mm15){String(f)}; t(:mm16){[0].concat(f)}; t(:mm17){r=nil;[f].each{|a,b| r=a.class}; r}
t(:y1){[y].flatten.size}; t(:y2){Array(y).size}; t(:y3){[1][y]}; t(:y4){a,b=y;b}; t(:y5){[0]+y}; t(:y6){{}.merge(y)}; t(:y7){File.join("a",y)}; t(:y8){"abc".sub(y,"")}; t(:y9){1+y}; t(:y10){String(y).class}; t(:y11){[y].join.class}; t(:y13){5.to_s(y)}
t(:i1){5.to_s(nil)}; t(:i2){5.to_s("2")}; t(:i3){5.to_s(2.5)}; t(:i4){"abc"[nil]}; t(:i5){[1].first("x")}; t(:i6){[1].first(nil)}; t(:i7){"a".to_sym.to_proc.call}; t(:i8){Array.new("x")}; t(:i9){"a"+1}; t(:i10){"a"+nil}; t(:i11){[1]+1}; t(:i12){{}.merge(1)}; t(:i13){1.respond_to?(1)}; t(:i14){1.respond_to?(nil)}; t(:i15){1.send(1)}; t(:i16){"a".ljust(true)}; t(:i18){1.public_send(f)}
class TS; def to_str = "size"; end
class M2; def method_missing(m, *a) = m == :to_str ? "size" : super; end
[TS, M2].each { |k| f = k.new
t("send 1 #{f.class}") { "ab".send(f) }; t("send 2 #{f.class}") { "ab".__send__(f) }; t("send 3 #{f.class}") { "ab".public_send(f) }; t("send 4 #{f.class}") { [1].public_send(:send, f) }
t("send 5 #{f.class}") { "ab".method(f).call }; t("send 6 #{f.class}") { "ab".then { _1.instance_eval { send(f) } } } ; t("send 8 #{f.class}") { String.instance_method(f).class }; t("send 9 #{f.class}") { "ab".respond_to?(f) }
t("send 10 #{f.class}") { Struct.new(f).new(1).to_a }; t("send 11 #{f.class}") { Class.new { attr_accessor f }.new.size }; t("send 12 #{f.class}") { Object.const_get(f) } ; t("send 13 #{f.class}") { Class.new { define_method(f) { 7 } }.new.size }; t("send 14 #{f.class}") { Class.new(String) { alias_method :zz, f }.new("a").zz } }
t("send 20") { 1.send(nil) }; t("send 21") { 1.send(1) }; t("send 22") { 1.public_send(Object.new) }
