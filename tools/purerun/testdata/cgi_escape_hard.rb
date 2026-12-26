require "cgi/escape"

# --- CGI.escapeHTML / CGI.unescapeHTML ---
t("escapeHTML: empty string") { CGI.escapeHTML("") }
t("escapeHTML: plain text unchanged") { CGI.escapeHTML("hello world") }
t("escapeHTML: ampersand") { CGI.escapeHTML("a&b") }
t("escapeHTML: angle brackets") { CGI.escapeHTML("<div>") }
t("escapeHTML: double quote") { CGI.escapeHTML('a"b') }
t("escapeHTML: single quote") { CGI.escapeHTML("a'b") }
t("escapeHTML: all five special chars") { CGI.escapeHTML(%q{&<>"'}) }
t("escapeHTML: double escapes existing entity") { CGI.escapeHTML("&amp;") }
t("escapeHTML: UTF-8 preserved") { CGI.escapeHTML("héllo <🌍>") }
t("escapeHTML: frozen input") { CGI.escapeHTML("<b>x</b>".freeze) }
t("escapeHTML: repeated special chars") { CGI.escapeHTML("<<<>>>&&&") }
t("escapeHTML: null byte preserved") { CGI.escapeHTML("a\x00b").bytes }

t("unescapeHTML: empty string") { CGI.unescapeHTML("") }
t("unescapeHTML: plain text unchanged") { CGI.unescapeHTML("hello") }
t("unescapeHTML: named entities") { CGI.unescapeHTML("&amp;&lt;&gt;&quot;&apos;") }
t("unescapeHTML: numeric single quote &#39;") { CGI.unescapeHTML("a&#39;b") }
t("unescapeHTML: hex single quote &#x27;") { CGI.unescapeHTML("a&#x27;b") }
t("unescapeHTML: decimal numeric entity &#65;") { CGI.unescapeHTML("&#65;&#66;") }
t("unescapeHTML: hex numeric entity &#x41;") { CGI.unescapeHTML("&#x41;&#x42;") }
t("unescapeHTML: uppercase hex &#X41;") { CGI.unescapeHTML("&#X41;") }
t("unescapeHTML: unicode emoji &#x1F600;") { CGI.unescapeHTML("&#x1F600;") }
t("unescapeHTML: unknown entity preserved") { CGI.unescapeHTML("&bogus;") }
t("unescapeHTML: malformed &; preserved") { CGI.unescapeHTML("a&;b") }
t("unescapeHTML: malformed &#; preserved") { CGI.unescapeHTML("a&#;b") }
t("unescapeHTML: malformed &#x; preserved") { CGI.unescapeHTML("a&#x;b") }
t("unescapeHTML: does not double unescape") { CGI.unescapeHTML("&amp;lt;") }
t("unescapeHTML: UTF-8 text preserved") { CGI.unescapeHTML("héllo &amp; 🌍") }
t("roundtrip: escapeHTML then unescapeHTML") {
  s = %q{<script attr="1">a & 'b'</script>}
  CGI.unescapeHTML(CGI.escapeHTML(s)) == s
}

# --- CGI.escape / CGI.unescape ---
t("escape: empty string") { CGI.escape("") }
t("escape: unreserved chars untouched") { CGI.escape("AZaz09._-") }
t("escape: space becomes plus") { CGI.escape("hello world") }
t("escape: reserved chars encoded") { CGI.escape("/?& =+#%") }
t("escape: UTF-8 multibyte") { CGI.escape("café") }
t("escape: emoji") { CGI.escape("🌍") }
t("escape: null byte") { CGI.escape("\x00") }
t("escape: frozen string") { CGI.escape("a b".freeze) }
t("escape: ASCII-8BIT bytes") { CGI.escape("\xFF\x00".b) }

t("unescape: empty string") { CGI.unescape("") }
t("unescape: plus becomes space") { CGI.unescape("hello+world") }
t("unescape: %20 becomes space") { CGI.unescape("hello%20world") }
t("unescape: lowercase and uppercase hex") { CGI.unescape("%2f%2F") }
t("unescape: UTF-8 percent-encoded") { CGI.unescape("caf%C3%A9") }
t("unescape: invalid %ZZ preserved") { CGI.unescape("a%ZZb") }
t("unescape: truncated %2 preserved") { CGI.unescape("a%2") }
t("unescape: trailing % preserved") { CGI.unescape("abc%") }
t("roundtrip: escape then unescape") {
  s = "a b/c?d=e&f+g#h%i café"
  CGI.unescape(CGI.escape(s)) == s
}

# --- CGI.escapeURIComponent / CGI.unescapeURIComponent ---
t("escapeURIComponent: empty string") { CGI.escapeURIComponent("") }
t("escapeURIComponent: space becomes %20") { CGI.escapeURIComponent("a b") }
t("escapeURIComponent: plus encoded as %2B") { CGI.escapeURIComponent("a+b") }
t("escapeURIComponent: unreserved chars untouched") { CGI.escapeURIComponent("AZaz09-_.~") }
t("escapeURIComponent: UTF-8 multibyte") { CGI.escapeURIComponent("café") }
t("unescapeURIComponent: plus stays plus") { CGI.unescapeURIComponent("a+b%20c") }
t("unescapeURIComponent: %2B becomes plus") { CGI.unescapeURIComponent("a%2Bb") }
t("unescapeURIComponent: UTF-8") { CGI.unescapeURIComponent("caf%C3%A9") }
t("roundtrip: escapeURIComponent") {
  s = "hello world + café / ? = &"
  CGI.unescapeURIComponent(CGI.escapeURIComponent(s)) == s
}

# --- CGI.escapeElement / CGI.unescapeElement ---
t("escapeElement: escapes listed tag only") {
  CGI.escapeElement("<b>hi</b><i>ok</i>", "b")
}
t("escapeElement: case insensitive") {
  CGI.escapeElement("<B>hi</B>", "b")
}
t("escapeElement: multiple tag names") {
  CGI.escapeElement("<a>1</a><b>2</b><c>3</c>", "a", "c")
}
t("escapeElement: preserves attributes inside escaped tag") {
  CGI.escapeElement('<a href="x">hi</a>', "a")
}
t("unescapeElement: unescapes listed tag") {
  s = CGI.escapeElement("<b>hi</b><i>ok</i>", "b")
  CGI.unescapeElement(s, "b")
}
t("escapeElement: no matching tag unchanged") {
  CGI.escapeElement("<p>hi</p>", "div")
}

# --- Mixin & aliases ---
t("mixin: extend CGI::Escape") {
  o = Object.new.extend(CGI::Escape)
  [o.escapeHTML("<a>"), o.escape("a b"), o.unescape("a+b")]
}
t("alias: escape_html and unescape_html") {
  [CGI.escape_html("<b>"), CGI.unescape_html("&lt;b&gt;")]
}
t("alias: escape_uri_component and unescape_uri_component") {
  [CGI.escape_uri_component("a b"), CGI.unescape_uri_component("a%20b")]
}
