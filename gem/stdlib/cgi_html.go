// CGI.escape, unescape, escapeHTML and unescapeHTML in Go (both runtimes): MRI's five entities,
// not html.EscapeString's (which writes &#34; for ").
// Port of: cgi/escape (ext/cgi/escape/escape.c)

package stdlib

import (
	"html"
	"strings"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

var htmlEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&#39;")

func cgiEscapeHTML(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	s, err := rb.Str(mrb, mrb.GetArgsFirst())
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	return mrb.StrNew(htmlEscaper.Replace(s))
}

// unescapes the entities Ruby's CGI.unescapeHTML knows: named amp/quot/gt/lt/apos
// and numeric (decimal/hex) references
func cgiUnescapeHTML(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	s, err := rb.Str(mrb, mrb.GetArgsFirst())
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	if !strings.Contains(s, "&") {
		return mrb.StrNew(s)
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '&' {
			b.WriteByte(s[i])
			continue
		}
		j := strings.IndexByte(s[i:], ';')
		if j < 0 {
			b.WriteString(s[i:])
			break
		}
		ent := s[i+1 : i+j]
		repl, ok := "", false
		switch ent {
		case "amp":
			repl, ok = "&", true
		case "quot":
			repl, ok = `"`, true
		case "gt":
			repl, ok = ">", true
		case "lt":
			repl, ok = "<", true
		case "apos":
			repl, ok = "'", true
		default:
			if strings.HasPrefix(ent, "#") && len(ent) > 1 {
				u := html.UnescapeString("&" + ent + ";")
				if u != "&"+ent+";" {
					repl, ok = u, true
				}
			}
		}
		if ok {
			b.WriteString(repl)
			i += j
		} else {
			b.WriteByte('&')
		}
	}
	return mrb.StrNew(b.String())
}

// CGI.__escape(str, space_as_plus)
func cgiEscape(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	a := mrb.GetArgs().Slice()
	s, err := rb.Str(mrb, a[0])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	var b strings.Builder
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '.', c == '_', c == '~':
			b.WriteByte(c)
		case c == ' ' && a[1].Bool():
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		}
	}
	return mrb.StrNew(b.String())
}

// CGI.__unescape(str, plus_as_space)
func cgiUnescape(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	a := mrb.GetArgs().Slice()
	s, err := rb.Str(mrb, a[0])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '+' && a[1].Bool():
			b.WriteByte(' ')
		case c == '%' && i+2 < len(s) && ishex(s[i+1]) && ishex(s[i+2]):
			b.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	return mrb.StrNew(b.String())
}

func ishex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	}
	return c - 'A' + 10
}
