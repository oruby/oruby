// CGI.escape, unescape, escapeHTML and unescapeHTML in Go (both runtimes): MRI's five entities,
// not html.EscapeString's (which writes &#34; for ").
// Port of: cgi/escape (ext/cgi/escape/escape.c)

package stdlib

import (
	"strconv"
	"strings"
	"unicode/utf8"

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
	str, enc := mrb.GetArgs2()
	s, err := rb.Str(mrb, str)
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	if !strings.Contains(s, "&") {
		return mrb.StrNew(s)
	}
	limit := uint64(128) // the characters a number may name
	switch enc.String() {
	case "UTF-8":
		limit = utf8.MaxRune + 1
	case "ISO-8859-1":
		limit = 256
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
			if n, valid := entityNumber(ent); valid && n < limit {
				repl, ok = charBytes(uint32(n), limit == 256), true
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

// entityNumber is the number of "#65" or "#x41".
func entityNumber(ent string) (uint64, bool) {
	digits, ok := strings.CutPrefix(ent, "#")
	if !ok || digits == "" {
		return 0, false
	}
	base := 10
	if digits[0] == 'x' || digits[0] == 'X' {
		digits, base = digits[1:], 16
	}
	n, err := strconv.ParseUint(digits, base, 32)
	return n, err == nil
}

// charBytes is character c in UTF-8, or as a byte. A surrogate has its three
// bytes, as in Ruby.
func charBytes(c uint32, latin1 bool) string {
	switch {
	case latin1:
		return string([]byte{byte(c)})
	case c >= 0xD800 && c < 0xE000:
		return string([]byte{0xE0 | byte(c>>12), 0x80 | byte(c>>6)&0x3F, 0x80 | byte(c)&0x3F})
	}
	return string(rune(c))
}

// CGI.__escape(str, space_as_plus)
func cgiEscape(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	a := mrb.GetArgs().Slice()
	s, err := rb.Str(mrb, a[0])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	return mrb.StrNew(string(appendCgiEscape(nil, s, a[1].Bool())))
}

// appendCgiEscape appends s percent-encoded, a space as + if plus.
func appendCgiEscape(b []byte, s string, plus bool) []byte {
	const hex = "0123456789ABCDEF"
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '.', c == '_', c == '~':
			b = append(b, c)
		case c == ' ' && plus:
			b = append(b, '+')
		default:
			b = append(b, '%', hex[c>>4], hex[c&15])
		}
	}
	return b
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
