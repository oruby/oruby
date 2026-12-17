package erb_test

// escapeScript exercises ERB::Escape.html_escape; escapeWant is MRI 4.1's
// result with erb 6.0.7's C extension.
const escapeScript = `require "erb/escape"
e = ERB::Escape
s = "plain"
r = [e.html_escape(s).equal?(s), e.html_escape(%q{<a href="x">'&'</a>}), e.html_escape(nil), e.html_escape(:"a<b"), e.html_escape(12)]
r << e.html_escape("\xE9<".b).encoding.to_s << (e.html_escape("\xE9<".b) == "\xE9&lt;".b) << e.html_escape("x<").frozen?
class X; def to_s = 5; end
r << (e.html_escape(X.new) rescue [$!.class, $!.message])
class SB < String; end
r << e.html_escape(SB.new("<")).class << e.html_escape(SB.new("a")).class
r << (e.html_escape rescue [$!.class, $!.message]) << (e.html_escape(1, 2) rescue $!.message) << e.respond_to?(:html_escape) << e.private_instance_methods(false)
r.inspect
`

const escapeWant = `[true, "&lt;a href=&quot;x&quot;&gt;&#39;&amp;&#39;&lt;/a&gt;", "", "a&lt;b", "12", "ASCII-8BIT", true, false, [TypeError, "can't convert X into String (X#to_s gives Integer)"], String, SB, [ArgumentError, "wrong number of arguments (given 0, expected 1)"], "wrong number of arguments (given 2, expected 1)", true, [:html_escape]]`
