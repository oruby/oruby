require "erb"
t("error line in a template") { begin; ERB.new("a\n<% raise 'x' %>").result; rescue => e; e.backtrace[0][/\A[^:]*:\d+/]; end }
t("filename and lineno") { e = ERB.new("a\n<% raise 'x' %>"); e.location = ["v.erb", 10]; begin; e.result; rescue => x; x.backtrace[0][/\A[^:]*:\d+/]; end }
t("def_method line") { c = Class.new; ERB.new("a\n<% raise 'x' %>").def_method(c, "r()", "d.erb"); begin; c.new.r; rescue => x; x.backtrace[0][/\A[^:]*:\d+/]; end }
t("def_method args") { c = Class.new; ERB.new("<%= a + b %>").def_method(c, "r(a, b = 2)"); c.new.r(1) }
t("binding locals") { x = 5; e = ERB.new("<% y = x * 2 %><%= y %>"); [e.result(binding), binding.local_variable_defined?(:x)] }
t("instance binding") { o = Object.new; o.instance_variable_set(:@n, 3); ERB.new("<%= @n %>").result(o.instance_eval { binding }) }
t("src") { ERB.new("a<%= 1 %>\n<% 2 %>\n", trim_mode: "<>").src }
t("src -") { ERB.new("  <%- 1 -%>\nb\n", trim_mode: "-").src }
t("version") { [ERB.version, ERB::VERSION] }
t("positional") { ERB.new("a", nil, "-") }
t("encoding comment") { e = ERB.new("<%# coding: ASCII-8BIT %>x"); [e.encoding.to_s, e.result] }
t("frozen comment") { ERB.new("<%# frozen-string-literal: true %>\nx").src.lines.first(2) }
t("bad trim_mode") { ERB.new("a<% 1 %>\n", trim_mode: "q").result }
t("Util") { include ERB::Util; [h("<&'\">"), u("a b+c/é"), url_encode("~*"), html_escape(nil), h(:a)] }
t("DefMethod") { ERB::DefMethod.instance_methods(false) }
t("result twice") { e = ERB.new("<%= $z = $z.to_i + 1 %>"); [e.result, e.result] }
t("many lines") { ERB.new((1..300).map { |i| "l<%= #{i} %>\n" }.join).result.lines.size }
t("subclass") { class EE < ERB; def initialize(s) = super(s, trim_mode: "-"); end; EE.new("<% 1 -%>\nq").result }
t("not initialized") { class EF < ERB; def initialize; end; end; EF.new.result }
t("$+") { "ab" =~ /(a)(b)?(c)?/; a = $+; "x" =~ /(q)?x/; [a, $+] }
module TopInc; def top_inc = 5; end
include TopInc
t("main.include") { [top_inc, "".top_inc] }
t("main.define_method") { TOPLEVEL_BINDING.receiver.instance_eval { define_method(:top_dm) { |a| a + 1 } }; top_dm(2) }
def top_pub = 1
def top_priv = 2
public :top_pub
private :top_priv
t("main.public, private") { [3.top_pub, (3.top_priv rescue $!.class), top_priv] }
