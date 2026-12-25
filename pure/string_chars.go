package pure

import (
	"sort"
	"unicode/utf8"
)

// charSpan maps the character indexes of a UTF-8 string to byte offsets: an
// invalid byte is one character, kept as it is (MRI counts a broken string's
// characters with rb_enc_mbclen). An ASCII-only string needs no table.
type charSpan struct {
	b    []byte
	offs []int // byte offset of each character, then len(b); nil when ASCII
}

func newCharSpan(b []byte) charSpan {
	ascii := true
	for _, c := range b {
		if c >= 0x80 {
			ascii = false
			break
		}
	}
	if ascii {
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

// strCharSpan is v's characters: a binary string's are its bytes
func strCharSpan(v Value) charSpan {
	b := v.str().b
	if flags := v.str().flags; flags&strEncodingMask != 0 {
		if strWide(flags) || flags&strJapaneseMask != 0 && !bytesASCII(b) {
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
	return newCharSpan(b)
}

// index is the character at byte offset off
func (c charSpan) index(off int) int {
	if c.offs == nil {
		return off
	}
	return sort.SearchInts(c.offs, off)
}
