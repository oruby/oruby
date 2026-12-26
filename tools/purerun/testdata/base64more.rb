require "base64"
[nil, 1, :a, [], "", "a", "ab", "abc", "\xFF\xFE".b, "é", "x" * 60, "x" * 45, "x" * 46].each { |v| %i[encode64 strict_encode64 urlsafe_encode64].each { |m| t("#{m} #{v.inspect}") { Base64.send(m, v) } } }
[nil, 1, :a, [], "", "YQ==", "YQ=", "YQ", "Y", "YWI=", "YWI", "YWJj", "YWJj\n", "YW Jj", "YR==", "YWJ=", "YWK=", "++//", "--__", "-_+/", "-_==", "YQ===", "YQ==YQ==", "=YQ=", "====", "é", "Y!Q=", "\n", "YWJjZ", "YWJjZA", "YWJjZA=", "YWJjZA==", "+/+", "YQ==\n", "YW=Jj", "Y=Q="].each { |v| %i[decode64 strict_decode64 urlsafe_decode64].each { |m| t("#{m} #{v.inspect}") { r = Base64.send(m, v); [r, r.encoding.to_s] } } }
class TS; def to_str = "abc"; end
%i[encode64 strict_encode64 urlsafe_encode64 decode64 strict_decode64 urlsafe_decode64].each { |m| t("#{m} to_str") { Base64.send(m, TS.new) } }
t("no padding") { [Base64.urlsafe_encode64("a", padding: false), Base64.urlsafe_encode64("\xff\xfe\xfd".b, padding: nil), Base64.urlsafe_encode64("a", padding: true)] }
t("bad kw") { Base64.urlsafe_encode64("a", pad: 1) }
t("two args") { Base64.urlsafe_encode64("a", 1) }
t("no args") { Base64.encode64 }
t("include") { o = Object.new.extend(Base64); [o.send(:encode64, "a"), o.send(:decode64, "YQ==")] }
t("arg kept") { s = "--__".dup; Base64.urlsafe_decode64(s); s }
t("methods") { [Base64.singleton_methods(false).sort, Base64.private_instance_methods(false).sort] }
