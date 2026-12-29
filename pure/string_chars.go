package pure

import (
	"sort"
	"unicode/utf8"
	"unsafe"
)

// charSpan maps the character indexes of a UTF-8 string to byte offsets: an
// invalid byte is one character, kept as it is (MRI counts a broken string's
// characters with rb_enc_mbclen). An ASCII-only string needs no table.
type charSpan struct {
	b    []byte
	offs []int // byte offset of each character, then len(b); nil when ASCII
}

func newCharSpan(b []byte) charSpan {
	if bytesASCII(b) {
		return charSpan{b: b}
	}
	offs := make([]int, 0, len(b)+1)
	for i := 0; i < len(b); {
		offs = append(offs, i)
		if b[i] < 0x80 {
			i++
			continue
		}
		_, size := utf8.DecodeRune(b[i:])
		i += size // 1 for an invalid byte
	}
	return charSpan{b: b, offs: append(offs, len(b))}
}

// n is the number of characters
func (c charSpan) n() int {
	if c.offs == nil {
		return len(c.b)
	}
	return len(c.offs) - 1
}

// off is the byte offset of character i (0 <= i <= n)
func (c charSpan) off(i int) int {
	if c.offs == nil {
		return i
	}
	return c.offs[i]
}

// strSpanMin is from how many bytes on a String's charSpan is remembered.
const strSpanMin = 64

// strSpan is a remembered charSpan: s.str()[i] in a loop asks for the same
// one each time. It holds for as long as s has the same bytes: the same
// buffer and length, and strFlagSpan, which every write in place takes off
// (ensureUnshared). A String frozen when it was made needs no flag.
type strSpan struct {
	s      *RString
	p      *byte
	n      int
	enc    uint32
	frozen bool
	offs   []int
}

// strCharSpan is v's characters, remembered for the last few long Strings.
func (mrb *MrbState) strCharSpan(v Value) charSpan {
	s := v.str()
	b := mrb.strBytes(s)
	if s.flags&strFlagCRMask == strCRASCII && !strWide(s.flags) {
		return charSpan{b: b}
	}
	if len(b) < strSpanMin {
		return makeCharSpan(s)
	}
	for i := range mrb.strSpans {
		e := &mrb.strSpans[i]
		if e.s == s && e.p == unsafe.SliceData(b) && e.n == len(b) &&
			e.enc == s.flags&strEncodingMask && (e.frozen || s.flags&strFlagSpan != 0) {
			return charSpan{b: b, offs: e.offs}
		}
	}
	cs := makeCharSpan(s)
	mrb.keepCharSpan(s, cs.offs)
	return cs
}

// keepCharSpan remembers offs as the table of s's present bytes.
func (mrb *MrbState) keepCharSpan(s *RString, offs []int) {
	b := mrb.strBytes(s)
	i := int(mrb.strSpanNext)
	for j := range mrb.strSpans {
		if mrb.strSpans[j].s == s {
			i = j
			break
		}
	}
	if i == int(mrb.strSpanNext) {
		mrb.strSpanNext = uint8((i + 1) % len(mrb.strSpans))
	}
	mrb.strSpans[i] = strSpan{s: s, p: unsafe.SliceData(b), n: len(b), enc: s.flags & strEncodingMask, frozen: s.frozen, offs: offs}
	if !s.frozen {
		s.flags |= strFlagSpan
	}
}

// makeCharSpan works s's characters out: a binary string's are its bytes
func makeCharSpan(s *RString) charSpan {
	b := s.bytes()
	if flags := s.flags; flags&strEncodingMask != 0 {
		if strWide(flags) || flags&strJapaneseMask != 0 && !strASCII(s) {
			offs := make([]int, 0, len(b)/2+1)
			for i := 0; i < len(b); {
				offs = append(offs, i)
				_, n, _ := encDecode(b[i:], flags)
				i += n
			}
			return charSpan{b: b, offs: append(offs, len(b))}
		}
		return charSpan{b: b}
	}
	if strASCII(s) {
		return charSpan{b: b}
	}
	return newCharSpan(b)
}

// index is the character at byte offset off
func (c charSpan) index(off int) int {
	if c.offs == nil {
		return off
	}
	return sort.SearchInts(c.offs, off)
}

// StrByteIndex converts character index pos (negative from end) of String v
// to a byte offset using the cached charSpan table.
func (mrb *MrbState) StrByteIndex(v Value, pos int) (int, bool) {
	if v.Type() != MrbTTString {
		return 0, false
	}
	if pos == 0 {
		return 0, true // match? without a position: no table for it
	}
	cs := mrb.strCharSpan(v)
	n := cs.n()
	if pos < 0 {
		pos += n
	}
	if pos < 0 || pos > n {
		return 0, false
	}
	return cs.off(pos), true
}

// StrCharIndex converts byte offset byteOff of String v to a character index
// using the cached charSpan table.
func (mrb *MrbState) StrCharIndex(v Value, byteOff int) int {
	if v.Type() != MrbTTString || byteOff <= 0 {
		return byteOff
	}
	return mrb.strCharSpan(v).index(byteOff)
}
