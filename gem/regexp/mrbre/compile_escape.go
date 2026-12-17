// Port of: mrbgems/mruby-regexp/src/re_compile.c (escapes and preprocessing).
// See mruby's LICENSE.

package mrbre

import (
	"strings"
	"unicode/utf8"
)

func hexValue(ch int) int {
	switch {
	case '0' <= ch && ch <= '9':
		return ch - '0'
	case 'a' <= ch && ch <= 'f':
		return ch - 'a' + 10
	case 'A' <= ch && ch <= 'F':
		return ch - 'A' + 10
	}
	return -1
}

func (c *compiler) parseEscape() int {
	control := false
	for {
		ch := c.nextChar()
		if ch < 0 {
			c.fail("too short escape sequence")
		}
		switch ch {
		case 'C', 'c':
			if ch == 'C' && !c.take('-') || c.peek() < 0 {
				c.fail("too short control escape")
			}
			control = true
			if c.take('\\') {
				continue
			}
			ch = c.nextChar()
		case 'M':
			c.fail("meta escape is not supported")
		case 'n':
			ch = '\n'
		case 't':
			ch = '\t'
		case 'r':
			ch = '\r'
		case 'f':
			ch = '\f'
		case 'v':
			ch = '\v'
		case 'a':
			ch = '\a'
		case 'e':
			ch = 0x1b
		case 'b':
			ch = '\b'
		case '0', '1', '2', '3', '4', '5', '6', '7':
			ch -= '0'
			for i := 0; i < 2 && '0' <= c.peek() && c.peek() <= '7'; i++ {
				ch = ch*8 + c.nextChar() - '0'
			}
			if ch > 255 {
				c.fail("invalid escape code")
			}
		case 'x':
			ch = hexValue(c.nextChar())
			if ch < 0 {
				c.fail("invalid hex escape")
			}
			if digit := hexValue(c.peek()); digit >= 0 {
				c.pos++
				ch = ch*16 + digit
			}
		}
		if control {
			if ch == '?' {
				return 0x7f
			}
			return ch & 0x1f
		}
		return ch
	}
}

func (c *compiler) checkUnicodeCP(cp uint32) {
	if cp > utf8.MaxRune || 0xd800 <= cp && cp <= 0xdfff {
		c.fail("invalid Unicode range")
	}
}

func (c *compiler) unicodeEscapeNext() (uint32, bool) {
	for extendedSpace(c.peek()) || c.peek() == '\v' {
		c.pos++
	}
	if c.take('}') {
		return 0, false
	}
	var cp uint32
	n := 0
	for digit := hexValue(c.peek()); digit >= 0; digit = hexValue(c.peek()) {
		c.pos++
		n++
		if n > 6 {
			c.fail("invalid Unicode range")
		}
		cp = cp*16 + uint32(digit)
	}
	if n == 0 {
		c.fail("invalid Unicode list")
	}
	c.checkUnicodeCP(cp)
	return cp, true
}

func (c *compiler) unicodeEscape() (uint32, bool) {
	if c.take('{') {
		cp, ok := c.unicodeEscapeNext()
		if !ok {
			c.fail("invalid Unicode list")
		}
		return cp, true
	}
	if c.peek() < 0 {
		c.fail("too short escape sequence")
	}
	var cp uint32
	for range 4 {
		digit := hexValue(c.nextChar())
		if digit < 0 {
			c.fail("invalid Unicode escape")
		}
		cp = cp*16 + uint32(digit)
	}
	c.checkUnicodeCP(cp)
	return cp, false
}

// skipUninterpreted steps over escapes and class members during the comment
// and named-group scans. Numeric escape padding preserves the escape's width
// if deleting a comment would otherwise bring more digits next to it.
func skipUninterpreted(s string, i int, classDepth *int) (end, pad int) {
	ch := s[i]
	if ch == '\\' && i+1 < len(s) {
		kind := s[i+1]
		end = i + 2
		switch kind {
		case 'u':
			if end < len(s) && s[end] == '{' {
				if j := strings.IndexByte(s[end:], '}'); j >= 0 {
					return end + j + 1, 0
				}
				return len(s), 0
			}
			end = min(end+4, len(s))
		case 'x':
			for end < len(s) && end < i+4 && hexValue(int(s[end])) >= 0 {
				end++
			}
			if end == i+2 {
				return min(end+1, len(s)), 0
			}
			pad = i + 4 - end
		case '0':
			for end < len(s) && end < i+4 && '0' <= s[end] && s[end] <= '7' {
				end++
			}
			pad = i + 4 - end
		}
		return end, pad
	}
	if *classDepth > 0 {
		if strings.HasPrefix(s[i:], "[:") {
			j := strings.IndexAny(s[i+2:], ":]")
			if j >= 0 && strings.HasPrefix(s[i+2+j:], ":]") {
				return i + j + 4, 0
			}
		}
		if ch == ']' {
			(*classDepth)--
		}
		if ch != '[' {
			return i + 1, 0
		}
	} else if ch != '[' {
		return i, 0
	}
	(*classDepth)++
	i++
	if i < len(s) && s[i] == '^' {
		i++
	}
	if i < len(s) && s[i] == ']' {
		i++
	}
	return i, 0
}

func scanOptionGroup(s string, i int, extended, rubyOptions bool) (int, bool) {
	if !strings.HasPrefix(s[i:], "(?") {
		return i, extended
	}
	negate := false
	for j := i + 2; j < len(s); j++ {
		switch s[j] {
		case '-':
			negate = true
		case 'x':
			extended = !negate
		case 'i', 'm':
		case 'a', 'd', 'u':
			if !rubyOptions || negate {
				return i, extended
			}
		case ')', ':':
			return j + 1, extended
		default:
			return i, extended
		}
	}
	return i, extended
}

func preprocessPattern(s string, extended, rubyOptions bool) string {
	if strings.IndexByte(s, '#') < 0 {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	var scope []bool
	classDepth := 0
	for i := 0; i < len(s); {
		if end, pad := skipUninterpreted(s, i, &classDepth); end > i {
			if pad > 0 {
				b.WriteString(s[i : i+2])
				b.WriteString("00"[:pad])
				i += 2
			}
			b.WriteString(s[i:end])
			i = end
			continue
		}
		switch s[i] {
		case ')':
			if n := len(scope); n > 0 {
				extended, scope = scope[n-1], scope[:n-1]
			}
		case '(':
			if strings.HasPrefix(s[i:], "(?#") {
				j := i + 3
				for j < len(s) && s[j] != ')' {
					if s[j] == '\\' && j+1 < len(s) {
						j++
					}
					j++
				}
				if j < len(s) {
					i = j + 1
					continue
				}
				b.WriteString("(?#")
				i += 3
				continue
			}
			end, newExtended := scanOptionGroup(s, i, extended, rubyOptions)
			if end == i || s[end-1] != ')' {
				scope = append(scope, extended)
			}
			if end > i {
				b.WriteString(s[i:end])
				i, extended = end, newExtended
				continue
			}
		case '#':
			if extended {
				newline := strings.IndexByte(s[i:], '\n')
				if newline < 0 {
					return b.String()
				}
				i += newline + 1
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func hasNamedGroup(s string) bool {
	classDepth := 0
	for i := 0; i < len(s); {
		if end, _ := skipUninterpreted(s, i, &classDepth); end > i {
			i = end
			continue
		}
		if strings.HasPrefix(s[i:], "(?'") {
			return true
		}
		if strings.HasPrefix(s[i:], "(?<") {
			if i+3 == len(s) || s[i+3] != '=' && s[i+3] != '!' {
				return true
			}
			i += 3
		} else {
			i++
		}
	}
	return false
}
