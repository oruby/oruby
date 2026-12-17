// CGI.escapeHTML / unescapeHTML in Go (both runtimes): MRI's five entities,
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
