package ucd

import "unicode/utf8"

// CharLen is the length of the UTF-8 character at b[pos], as stringio.rb's
// __utf8_len: 1 for a byte that starts none, and what there is of a character
// the end of b cuts off.
func CharLen(b []byte, pos int) int {
	if b[pos] < utf8.RuneSelf {
		return 1
	}
	b = b[pos:]
	if _, n := utf8.DecodeRune(b); n > 1 {
		return n
	}
	if len(b) < utf8.UTFMax && !utf8.FullRune(b) {
		return len(b)
	}
	return 1
}
