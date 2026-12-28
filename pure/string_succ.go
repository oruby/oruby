// String#succ, #next, #succ! and #next!.
// Port of: mrbgems/mruby-string-ext/src/string.c (str_succ_bang and its
// helpers), without its table of letters and digits above ASCII (str_alnum.h):
// as in an mruby build without that table, only ASCII letters and digits step
// as alphanumerics, and other characters step as characters.

package pure

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type succStep int

const (
	succNotChar succStep = iota // not one this walk steps; the walk moves on
	succFound                   // stepped in place; the walk is done
	succWrapped                 // wrapped to the start of its run; the walk carries on
)

// succFirstOfLen is the first code point of each UTF-8 byte length, which a
// wrap of that length goes back to.
var succFirstOfLen = [5]rune{0, 0, 0x80, 0x800, 0x10000}

func isASCIIAlpha(c byte) bool { return c|0x20 >= 'a' && c|0x20 <= 'z' }
func isASCIIDigit(c byte) bool { return c >= '0' && c <= '9' }

// strSucc returns the successor of b (String#succ). chars says whether b is
// read as UTF-8 characters (not a binary String).
//
// The rightmost alphanumeric steps; one that wraps carries into the
// alphanumeric before it, across whatever is not one, but a letter does not
// carry into a digit nor a digit into a letter across such a gap: "1.9" is
// "2.0" and "a-z" is "b-a", while "1-z" is "1-aa". With no alphanumeric, the
// last character steps instead. What carries past the first character goes in
// before the leftmost one that wrapped: "zz" to "aaa".
func strSucc(src []byte, chars bool) []byte {
	b := append([]byte(nil), src...)
	if len(b) == 0 {
		return b
	}
	// where the character before p starts, and how long the one at p is (0
	// for bytes that spell no character, which the walks step over)
	prev := func(p int) int {
		p--
		if chars {
			// back over up to 3 continuation bytes to the lead byte of a
			// character that ends at p (mrb_utf8_char_head)
			q := p
			for i := 0; i < 3 && q > 0 && b[q]&0xC0 == 0x80; i++ {
				q--
			}
			if q < p {
				if _, size := utf8.DecodeRune(b[q:]); size == p-q+1 {
					return q
				}
			}
		}
		return p
	}
	clen := func(p int) int {
		if !chars {
			return 1
		}
		r, size := utf8.DecodeRune(b[p:])
		if r == utf8.RuneError && size <= 1 {
			if b[p] < 0x80 {
				return 1
			}
			return 0
		}
		return size
	}
	writeCP := func(p, n int, cp rune) bool {
		if cp >= 0xD800 && cp <= 0xDFFF || utf8.RuneLen(cp) != n {
			return false
		}
		utf8.EncodeRune(b[p:p+n], cp)
		return true
	}
	nextCP := func(cp rune) rune {
		if cp+1 == 0xD800 {
			return 0xE000
		}
		return cp + 1
	}

	carry := []byte{1}
	carryPos := 0
	step := succFound
	lastAlnum := -1
	foundAlnum := false
	for p := len(b); p > 0; {
		p = prev(p)
		if step == succNotChar && lastAlnum >= 0 {
			la := b[lastAlnum]
			if isASCIIAlpha(la) && isASCIIDigit(b[p]) || isASCIIDigit(la) && isASCIIAlpha(b[p]) {
				break
			}
		}
		n := clen(p)
		if n == 0 {
			continue
		}
		step = succNotChar
		if c := b[p]; n == 1 && (isASCIIAlpha(c) || isASCIIDigit(c)) {
			switch c {
			case '9':
				b[p], carry, step = '0', []byte{'1'}, succWrapped
			case 'z':
				b[p], carry, step = 'a', []byte{'a'}, succWrapped
			case 'Z':
				b[p], carry, step = 'A', []byte{'A'}, succWrapped
			default:
				b[p]++
				return b
			}
		}
		if step == succNotChar {
			continue
		}
		lastAlnum = p
		foundAlnum = true
		carryPos = p
	}

	if !foundAlnum {
		for p := len(b); p > 0; {
			p = prev(p)
			n := clen(p)
			if n == 0 {
				continue
			}
			if chars {
				cp, _ := utf8.DecodeRune(b[p:])
				if writeCP(p, n, nextCP(cp)) {
					return b
				}
				writeCP(p, n, succFirstOfLen[n])
			} else {
				if b[p] != 0xFF {
					b[p]++
					return b
				}
				b[p] = 0
			}
			carryPos = p
		}
	}

	out := make([]byte, 0, len(b)+len(carry))
	out = append(out, b[:carryPos]...)
	out = append(out, carry...)
	return append(out, b[carryPos:]...)
}

func (mrb *MrbState) initStringSucc(sc *RClass) {
	succ := func(mrb *MrbState, self Value) Value {
		b := strSucc(self.str().bytes(), !StrBinary(self))
		v := mrb.StrNewOwned(b)
		v.str().flags |= self.str().flags & strEncodingMask
		return v
	}
	succBang := func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		rs := mrb.str(self)
		mrb.strSetOwned(rs, strSucc(mrb.strBytes(rs), !StrBinary(self)))
		return self
	}
	mrb.DefineMethodV(sc, "succ", succ, ArgsNone())
	mrb.DefineMethodV(sc, "next", succ, ArgsNone())
	mrb.DefineMethodV(sc, "succ!", succBang, ArgsNone())
	mrb.DefineMethodV(sc, "next!", succBang, ArgsNone())
}

func allASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !isASCIIDigit(s[i]) {
			return false
		}
	}
	return true
}

// strUpto yields the Strings from beg to end (nil: no end), as Range#each
// over Strings does (rb_str_upto_each, rb_str_upto_endless_each): single
// ASCII characters step bytewise, ends of digits only step as numbers kept
// at beg's width, anything else steps with succ until one past end, or until
// it is longer than end. false when the block raised (mrb.exc is set).
func (mrb *MrbState) strUpto(begV, endV Value, excl bool, blk Value) bool {
	beg := begV.String()
	binary := StrBinary(begV)
	mk := func(s string) Value {
		if binary {
			return mrb.StrNewBinaryOwned([]byte(s))
		}
		return mrb.StrNew(s)
	}
	return strUptoEach(beg, !endV.IsNil(), func() string { return endV.String() }, binary, excl, func(s string) bool {
		_, ok := mrb.yieldOrRaise(blk, mk(s))
		return ok
	})
}

// symUpto yields Symbols from beg to end using the same stepping rules as strUpto.
func (mrb *MrbState) symUpto(begV, endV Value, excl bool, blk Value) bool {
	return strUptoEach(mrb.Name(begV.Sym()), !endV.IsNil(), func() string { return mrb.Name(endV.Sym()) }, false, excl, func(s string) bool {
		_, ok := mrb.yieldOrRaise(blk, SymbolValue(mrb.Intern(s)))
		return ok
	})
}

func strUptoEach(beg string, hasEnd bool, getEnd func() string, binary, excl bool, yield func(string) bool) bool {
	succ := func(s string) string { return string(strSucc([]byte(s), !binary)) }
	if !hasEnd {
		if allASCIIDigits(beg) {
			width := len(beg)
			for n, err := strconv.ParseInt(beg, 10, 64); err == nil; n++ {
				if !yield(fmt.Sprintf("%0*d", width, n)) {
					return false
				}
			}
		}
		for cur := beg; ; cur = succ(cur) {
			if !yield(cur) {
				return false
			}
		}
	}
	end := getEnd()
	if len(beg) == 1 && len(end) == 1 && beg[0] < 0x80 && end[0] < 0x80 {
		c, e := beg[0], end[0]
		if c > e || excl && c == e {
			return true
		}
		for {
			if !yield(string([]byte{c})) {
				return false
			}
			if !excl && c == e {
				return true
			}
			c++
			if excl && c == e {
				return true
			}
		}
	}
	if allASCIIDigits(beg) && allASCIIDigits(end) {
		b, err1 := strconv.ParseInt(beg, 10, 64)
		e, err2 := strconv.ParseInt(end, 10, 64)
		if err1 == nil && err2 == nil {
			width := len(beg)
			for ; b <= e; b++ {
				if excl && b == e {
					break
				}
				if !yield(fmt.Sprintf("%0*d", width, b)) {
					return false
				}
			}
			return true
		}
	}
	if n := strings.Compare(beg, end); n > 0 || excl && n == 0 {
		return true
	}
	afterEnd := succ(end)
	for cur := beg; cur != afterEnd; {
		next, hasNext := "", false
		if excl || cur != end {
			next, hasNext = succ(cur), true
		}
		if !yield(cur) {
			return false
		}
		if !hasNext {
			return true
		}
		cur = next
		if excl && cur == end || len(cur) > len(end) || len(cur) == 0 {
			return true
		}
	}
	return true
}
