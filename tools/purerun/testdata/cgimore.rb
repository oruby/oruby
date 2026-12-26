require "cgi/escape"
A = (0..255).map(&:chr).map { |c| c.force_encoding("BINARY") }.join
t("escape all") { CGI.escape(A) }
t("escapeURIComponent all") { CGI.escapeURIComponent(A) }
["a%2", "%", "%zz", "a%2Bb+c", "%41%zz%42", "%C3%A9", "%C3", "a+b", "%00", "%e3%81%82", "é+%20"].each { |s| t("unescape #{s}") { CGI.unescape(s) }; t("unescapeURI #{s}") { CGI.unescapeURIComponent(s) } }
["&#x;", "&#;", "&#x41;", "&#65;", "&#65", "&#x1F600;", "&#128512;", "&#xD800;", "&#1114112;", "&#x110000;", "&#0;", "&amp;amp;", "&lt;&gt;&quot;&#39;&apos;", "&nbsp;", "&AMP;", "&", "&;", "&#X41;", "&#x4g;", "&#6a;", "&copy;", "&#00065;", "&#x0041;", "&amp", "a & b &lt", "&#99999999999999;", "&#xe9;"].each { |s| t("unescapeHTML #{s}") { CGI.unescapeHTML(s) } }
t("unescapeHTML latin1") { CGI.unescapeHTML("&#xe9;&#x20ac;".encode("ISO-8859-1")).bytes }
t("unescapeHTML binary") { CGI.unescapeHTML("&#65;\xff".b).bytes }
t("escapeHTML all") { CGI.escapeHTML(%q(<a href="x">'&'</a>)) }
t("escape nil") { CGI.escape(nil) }
t("unescape enc") { CGI.unescape("%E9", "ISO-8859-1").encoding.to_s }
t("escape sym") { CGI.escape(:a) }
t("escapeHTML nil") { CGI.escapeHTML(nil) }
