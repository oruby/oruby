package pure

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"
)

var errUndumpForm = errors.New(`invalid dumped string; not wrapped with '"' nor '"...".force_encoding("...")' form`)

// strUndump reads what String#dump writes. utf8 tells that it had Unicode
// escapes, encName is the name in a force_encoding suffix, "" without one.
// Port of: string.c (str_undump, undump_func) of MRI 4.1.
func strUndump(s []byte) (out []byte, isUTF8 bool, encName string, named bool, err error) {
	fail := func(msg string) ([]byte, bool, string, bool, error) {
		return nil, false, "", false, errors.New(msg)
	}
	if !bytesASCII(s) {
		return fail("non-ASCII character detected")
	}
	if bytes.IndexByte(s, 0) >= 0 {
		return fail("string contains null byte")
	}
	if len(s) < 2 || s[0] != '"' {
		return nil, false, "", false, errUndumpForm
	}
	out = make([]byte, 0, len(s)-2)
	binary := false
	for s = s[1:]; ; {
		if len(s) == 0 {
			return fail("unterminated dumped string")
		}
		c := s[0]
		s = s[1:]
		if c == '"' {
			break
		}
		if c != '\\' {
			out = append(out, c)
			continue
		}
		if len(s) == 0 {
			return fail("invalid escape")
		}
		c = s[0]
		s = s[1:]
		switch c {
		case '\\', '"', '#':
			out = append(out, c)
		case 'n', 'r', 't', 'f', 'v', 'b', 'a', 'e':
			out = append(out, "\n\r\t\f\v\b\a\x1b"[strings.IndexByte("nrtfvbae", c)])
		case 'x':
			if isUTF8 {
				return fail("hex escape and Unicode escape are mixed")
			}
			binary = true
			v, n := scanHex(s, 2)
			if n != 2 {
				return fail("invalid hex escape")
			}
			out = append(out, byte(v))
			s = s[2:]
		case 'u':
			if binary {
				return fail("hex escape and Unicode escape are mixed")
			}
			isUTF8 = true
			if len(s) == 0 || s[0] != '{' {
				v, n := scanHex(s, 4)
				if n != 4 {
					return fail("invalid Unicode escape")
				}
				if !utf8.ValidRune(v) {
					return fail("invalid Unicode codepoint")
				}
				out = utf8.AppendRune(out, v)
				s = s[4:]
				continue
			}
			for s = s[1:]; ; {
				if len(s) == 0 {
					return fail("unterminated Unicode escape")
				}
				if s[0] == '}' {
					s = s[1:]
					break
				}
				if s[0] == ' ' || s[0] >= '\t' && s[0] <= '\r' {
					s = s[1:]
					continue
				}
				v, n := scanHex(s, 7)
				switch {
				case n == 0 || n > 6:
					return fail("invalid Unicode escape")
				case v > utf8.MaxRune:
					return fail("invalid Unicode codepoint (too large)")
				case !utf8.ValidRune(v):
					return fail("invalid Unicode codepoint")
				}
				out = utf8.AppendRune(out, v)
				s = s[n:]
			}
		default:
			out = append(out, '\\', c)
		}
	}
	if len(s) == 0 {
		return out, isUTF8, "", false, nil
	}
	rest, ok := strings.CutPrefix(strings.TrimPrefix(string(s), ".dup"), `.force_encoding("`)
	if !ok || rest == "" {
		return nil, false, "", false, errUndumpForm
	}
	if isUTF8 {
		return fail("dumped string contained Unicode escape but used force_encoding")
	}
	encName, rest, _ = strings.Cut(rest, `"`)
	if rest != ")" {
		return nil, false, "", false, errUndumpForm
	}
	return out, false, encName, true, nil
}

// scanHex reads up to limit hexadecimal digits: their value and count.
func scanHex(s []byte, limit int) (v rune, n int) {
	for n < limit && n < len(s) {
		c := s[n]
		switch {
		case c >= '0' && c <= '9':
			c -= '0'
		case c|0x20 >= 'a' && c|0x20 <= 'f':
			c = c | 0x20 - 'a' + 10
		default:
			return v, n
		}
		v = v<<4 | rune(c)
		n++
	}
	return v, n
}
