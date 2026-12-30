// Package ucd has the Unicode character data the pure runtime needs and Go's
// unicode package lacks or has of an older version: full case mappings and
// the printable characters.
//
// Port of: src/unicase.c. The tables are written by scripts/gen_unicode.rb.
package ucd

import (
	"slices"
	"unicode/utf8"
)

// Kind is a case mapping.
type Kind int

const (
	Lower Kind = iota
	Upper
	Title // of a word's first character
	Swap
	Fold
)

type caseTable struct {
	runs, multi string
	min, max    rune
}

// caseBits are the bytes of a table entry, least significant first.
func caseBits(s string) uint64 {
	var v uint64
	for i := range len(s) {
		v |= uint64(s[i]) << (8 * i)
	}
	return v
}

// mapOne appends what one table maps r to. found is false when it says
// nothing about r, which differs from mapping r to itself.
func mapOne(dst []byte, kind Kind, r rune) (out []byte, found bool) {
	t := &caseTables[kind]
	if r < t.min || r > t.max {
		return dst, false
	}
	for lo, hi := 0, len(t.multi)/multiBytes; lo < hi; {
		mid := (lo + hi) / 2
		v := caseBits(t.multi[mid*multiBytes : (mid+1)*multiBytes])
		switch cp := rune(v & 0x1fffff); {
		case r < cp:
			hi = mid
		case r > cp:
			lo = mid + 1
		default:
			off, n := v>>21&0xfff, v>>33&7
			return append(dst, casePool[off:off+n]...), true
		}
	}
	for lo, hi := 0, len(t.runs)/runBytes; lo < hi; {
		mid := (lo + hi) / 2
		v := caseBits(t.runs[mid*runBytes : (mid+1)*runBytes])
		start, count, stride := rune(v&0x1fffff), rune(v>>21&0x7f), rune(v>>28&1)+1
		switch {
		case r < start:
			hi = mid
		case r > start+(count-1)*stride:
			lo = mid + 1
		case (r-start)%stride != 0:
			return dst, false
		default:
			return utf8.AppendRune(dst, r+rune(v>>29&0x1ffff)-deltaBias), true
		}
	}
	return dst, false
}

// AppendCase appends the case mapping of r, which can be several characters
// ("ß" upcases to "SS").
func AppendCase(dst []byte, kind Kind, r rune) []byte {
	if r < utf8.RuneSelf {
		lower := 'a' <= r && r <= 'z'
		upper := 'A' <= r && r <= 'Z'
		if lower && (kind == Upper || kind == Title || kind == Swap) || upper && (kind == Lower || kind == Fold || kind == Swap) {
			r ^= 0x20
		}
		return append(dst, byte(r))
	}
	out, found := mapOne(dst, kind, r)
	if !found {
		// the other tables have the differences from these
		switch kind {
		case Title:
			out, found = mapOne(dst, Upper, r)
		case Swap:
			if out, found = mapOne(dst, Lower, r); !found {
				out, found = mapOne(dst, Upper, r)
			}
		case Fold:
			out, found = mapOne(dst, Lower, r)
		}
	}
	if !found {
		return utf8.AppendRune(dst, r)
	}
	return out
}

// Map is the case mapping of UTF-8 text. Bytes that are no characters stay.
func Map(b []byte, kind Kind) []byte {
	out := make([]byte, 0, len(b))
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			out = append(out, b[0])
		} else {
			out = AppendCase(out, kind, r)
		}
		b = b[n:]
	}
	return out
}

// Capitalize maps the first character to title case and the others to lower.
func Capitalize(b []byte) []byte {
	if len(b) == 0 {
		return []byte{}
	}
	_, n := utf8.DecodeRune(b)
	return append(Map(b[:n], Title), Map(b[n:], Lower)...)
}

// Printable reports whether String#inspect writes r as it is: not a control
// or unassigned character, nor a line or paragraph separator.
func Printable(r rune) bool {
	if r < utf8.RuneSelf {
		return r >= 0x20 && r != 0x7f
	}
	i, exact := slices.BinarySearch(printRuns[:], r)
	if exact {
		i++
	}
	return i%2 == 1
}
