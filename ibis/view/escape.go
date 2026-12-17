package view

import (
	"bytes"
	"strings"
)

// WriteEscaped writes s to w with Rails 8 ERB::Escape.html_escape semantics:
// & -> &amp;, < -> &lt;, > -> &gt;, " -> &quot;, ' -> &#39;.
func WriteEscaped(w *bytes.Buffer, s string) {
	last := 0
	for i := 0; i < len(s); i++ {
		var esc string
		switch s[i] {
		case '&':
			esc = "&amp;"
		case '<':
			esc = "&lt;"
		case '>':
			esc = "&gt;"
		case '"':
			esc = "&quot;"
		case '\'':
			esc = "&#39;"
		default:
			continue
		}
		if i > last {
			w.WriteString(s[last:i])
		}
		w.WriteString(esc)
		last = i + 1
	}
	if last < len(s) {
		w.WriteString(s[last:])
	}
}

// EscapeHTML returns the HTML-escaped form of s.
func EscapeHTML(s string) string {
	if !strings.ContainsAny(s, "&<>\"'") {
		return s
	}
	var b bytes.Buffer
	b.Grow(len(s) + 8)
	WriteEscaped(&b, s)
	return b.String()
}
