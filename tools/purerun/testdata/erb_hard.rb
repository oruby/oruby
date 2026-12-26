require "erb"

# --- Basic tags & escaping ---
t("basic: plain text unchanged") { ERB.new("hello world").result }
t("basic: empty template") { ERB.new("").result }
t("basic: <%= expression %>") { ERB.new("1+2=<%= 1 + 2 %>").result }
t("basic: <%= nil %> emits empty string") { ERB.new("a<%= nil %>b").result }
t("basic: <%= false %> emits false") { ERB.new("<%= false %>").result }
t("basic: <% statement %> executes without output") { ERB.new("<% x = 7 %><%= x * 2 %>").result }
t("basic: <%# comment %> emits nothing") { ERB.new("a<%# ignored %>b").result }
t("basic: <%% literal open tag") { ERB.new("<%%= hi %%>").result }
t("basic: UTF-8 text and expression") { ERB.new("héllo <%= '🌍' %>").result }
t("basic: quotes and backslashes preserved") { ERB.new(%q{a"b'c\d<%= "!" %>}).result }

# --- trim_mode ---
t("trim_mode: nil keeps newlines") { ERB.new("<% x = 1 %>\nhi\n").result }
t("trim_mode: '>' omits newline after %>") { ERB.new("<% x = 1 %>\nhi\n", trim_mode: ">").result }
t("trim_mode: '>' preserves newline when content before <%") { ERB.new("a<% x = 1 %>\nb", trim_mode: ">").result }
t("trim_mode: '<>' omits newline on tag-only line") { ERB.new("<% x = 1 %>\nhi\n", trim_mode: "<>").result }
t("trim_mode: '<>' keeps newline on mixed line") { ERB.new("a<%= 1 %>\nb", trim_mode: "<>").result }
t("trim_mode: '-' trims newline with -%>") { ERB.new("<% x = 1 -%>\nhi\n", trim_mode: "-").result }
t("trim_mode: '-' trims leading spaces with <%-") { ERB.new("  <%- x = 1 -%>\nhi", trim_mode: "-").result }
t("trim_mode: '-' leaves plain %> newline alone") { ERB.new("<% x = 1 %>\nhi", trim_mode: "-").result }
t("trim_mode: '%' treats leading % line as code") { ERB.new("% x = 3\nval=<%= x %>", trim_mode: "%").result }
t("trim_mode: '%' escapes %% as literal %") { ERB.new("%%not code\n<%= 1 %>", trim_mode: "%").result }
t("trim_mode: '%-' combines both") { ERB.new("% x = 2\n  <%- y = 3 -%>\n<%= x + y %>", trim_mode: "%-").result }
t("trim_mode: '%>' combines both") { ERB.new("% a = [1, 2]\n<% a.each do |i| %>\n<%= i %>\n<% end %>\n", trim_mode: "%>").result }
t("trim_mode: '%<>' combines both") { ERB.new("% x = 1\n<%= x %>\n", trim_mode: "%<>").result }

# --- result / binding / result_with_hash ---
t("result: uses provided binding") {
  x = 10
  y = 20
  ERB.new("<%= x + y %>").result(binding)
}
t("result_with_hash: symbol keys") {
  ERB.new("<%= a %>-<%= b %>").result_with_hash(a: 1, b: "two")
}
t("result_with_hash: string keys") {
  ERB.new("<%= name %>!").result_with_hash("name" => "ruby")
}
t("result_with_hash: empty hash") {
  ERB.new("ok:<%= 2 + 2 %>").result_with_hash({})
}
t("result_with_hash: missing var raises NameError") {
  ERB.new("<%= nope %>").result_with_hash(a: 1)
}
t("result_with_hash: repeated calls with different hashes") {
  t = ERB.new("<%= v %>")
  [t.result_with_hash(v: 1), t.result_with_hash(v: 2)]
}

# --- Control flow inside templates ---
t("flow: if elsif else") {
  tmpl = ERB.new("<% if n < 0 %>neg<% elsif n == 0 %>zero<% else %>pos<% end %>")
  [-1, 0, 5].map { |n| tmpl.result_with_hash(n: n) }
}
t("flow: each loop") {
  ERB.new("<% xs.each do |x| %>[<%= x %>]<% end %>").result_with_hash(xs: [1, 2, 3])
}
t("flow: case when") {
  tmpl = ERB.new("<% case v %><% when 1 %>one<% when 2 %>two<% else %>other<% end %>")
  [1, 2, 9].map { |v| tmpl.result_with_hash(v: v) }
}
t("flow: multiline expression") {
  ERB.new("<%= [1, 2, 3]\n  .map { |i| i * 2 }\n  .join(',') %>").result
}
t("flow: string interpolation inside tag") {
  ERB.new('<%= "hi #{name}" %>').result_with_hash(name: "bob")
}
t("flow: helper method call via binding") {
  def erb_shout(s); s.upcase + "!"; end
  ERB.new("<%= erb_shout('hey') %>").result(binding)
}
t("flow: nested ERB evaluation") {
  inner = ERB.new("<%= x * 2 %>")
  ERB.new("res=<%= inner.result_with_hash(x: 5) %>").result(binding)
}
t("flow: accumulator variable mutated in loop") {
  ERB.new("<% sum = 0 %><% [1,2,3].each { |i| sum += i } %><%= sum %>").result
}
t("flow: block scalar with yield") {
  ERB.new("<%= [1,2].map { |x| \"#{x}\" }.join(':') %>").result
}

# --- ERB::Util ---
t("util: html_escape special chars") { ERB::Util.html_escape(%q{<a href="x">&'y'</a>}) }
t("util: h alias matches html_escape") { ERB::Util.h("<b>&\"'</b>") }
t("util: html_escape non-string calls to_s") { ERB::Util.html_escape(123) }
t("util: html_escape plain text unchanged") { ERB::Util.html_escape("hello") }
t("util: html_escape UTF-8 preserved") { ERB::Util.html_escape("héllo <🌍>") }
t("util: html_escape_once skips existing entities") { ERB::Util.html_escape_once("1 < 2 &amp; 3 > 2") }
t("util: url_encode spaces and reserved") { ERB::Util.url_encode("a b/c?d=e&f") }
t("util: u alias matches url_encode") { ERB::Util.u("hi world") }
t("util: url_encode UTF-8") { ERB::Util.url_encode("café") }
t("util: url_encode non-string") { ERB::Util.url_encode(42) }

# --- Metadata & def_method / def_module / def_class ---
t("filename: getter and setter") {
  e = ERB.new("<%= 1 %>")
  e.filename = "view.erb"
  e.filename
}
t("lineno: getter and setter") {
  e = ERB.new("<%= 1 %>")
  e.lineno = 10
  e.lineno
}
t("src: returns non-empty Ruby source string") {
  e = ERB.new("hi <%= 1 %>")
  [e.src.is_a?(String), e.src.length > 0]
}
t("def_method: defines method on class") {
  c = Class.new
  e = ERB.new("<%= x %>!")
  e.def_method(c, "render(x)")
  c.new.render("yo")
}
t("def_module: creates module with method") {
  m = ERB.new("v=<%= n %>").def_module("show(n)")
  Class.new { include m }.new.show(7)
}
t("def_class: creates class with method") {
  c = ERB.new("hi <%= who %>").def_class(Object, "say(who)")
  c.new.say("all")
}
t("error: syntax error in template raises SyntaxError") {
  ERB.new("<% if true %>").result
}
t("error: runtime error propagates") {
  ERB.new("<% raise 'erb_boom' %>").result
}
t("error: filename appears in backtrace") {
  e = ERB.new("<% raise 'x' %>")
  e.filename = "custom_tpl.erb"
  begin
    e.result
  rescue RuntimeError => err
    err.backtrace.first.include?("custom_tpl.erb")
  end
}
t("eoutvar: custom output buffer variable") {
  ERB.new("a<%= 1 %>b", eoutvar: "_mybuf").result
}
t("eoutvar: with result_with_hash") {
  ERB.new("x=<%= v %>", eoutvar: "_b2").result_with_hash(v: 9)
}
t("util: html_escape empty string") { ERB::Util.html_escape("") }
t("util: url_encode empty string") { ERB::Util.url_encode("") }
t("chain: trim_mode with html_escape in loop") {
  ERB.new("<% items.each do |i| -%>\n<li><%= ERB::Util.h(i) %></li>\n<% end -%>", trim_mode: "-")
     .result_with_hash(items: ["a&b", "<c>"])
}
