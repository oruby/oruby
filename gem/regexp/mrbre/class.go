// Port of: mrbgems/mruby-regexp/src/re_compile.c (character sets).
// See mruby's LICENSE.

package mrbre

import (
	"math/bits"
	"slices"
	"sort"
	"strings"
)

const classByte = 1 << 31
const maxCodepoint = 0x10ffff

type span struct {
	lo, hi uint32
}

type charClass struct {
	bitmap             [16]byte
	ranges             []span
	utf8Any            bool
	yes, no, all, none uint16
	fold               bool
}

func (cc *charClass) setBit(cp uint32) {
	cc.bitmap[cp>>3] |= 1 << (cp & 7)
}

func (cc *charClass) getBit(cp uint32) bool {
	return cc.bitmap[cp>>3]&(1<<(cp&7)) != 0
}

func (cc *charClass) addRange(lo, hi uint32) {
	first := sort.Search(len(cc.ranges), func(i int) bool { return cc.ranges[i].hi+1 >= lo })
	end := first
	for end < len(cc.ranges) && cc.ranges[end].lo <= hi+1 {
		lo = min(lo, cc.ranges[end].lo)
		hi = max(hi, cc.ranges[end].hi)
		end++
	}
	if first == end {
		cc.ranges = slices.Insert(cc.ranges, first, span{lo, hi})
	} else {
		cc.ranges[first] = span{lo, hi}
		cc.ranges = slices.Delete(cc.ranges, first+1, end)
	}
}

func (cc *charClass) addSpan(lo, hi uint32) {
	for ; lo < 128 && lo <= hi; lo++ {
		cc.setBit(lo)
	}
	if lo > hi {
		return
	}
	if lo <= 0xdfff && hi >= 0xd800 {
		if lo < 0xd800 {
			cc.addRange(lo, 0xd7ff)
		}
		lo = 0xe000
	}
	if lo <= hi {
		cc.addRange(lo, hi)
	}
}

func (cc *charClass) holdsRange(cp uint32) bool {
	lo, hi := 0, len(cc.ranges)
	for lo < hi {
		mid := lo + (hi-lo)/2
		r := cc.ranges[mid]
		if cp < r.lo {
			hi = mid
		} else if cp > r.hi {
			lo = mid + 1
		} else {
			return true
		}
	}
	return false
}

func (cc *charClass) hasCtype() bool { return cc.yes|cc.no|cc.all|cc.none != 0 }

func (cc *charClass) ctypeAdmits(t uint16) bool {
	if cc.yes|cc.no != 0 && (t&cc.yes)|(^t&cc.no) == 0 {
		return false
	}
	return t&cc.all == cc.all && t&cc.none == 0
}

func (cc *charClass) matchCtype(cp uint32) bool {
	if cc.utf8Any {
		return true
	}
	if cp&classByte != 0 {
		return cc.ctypeAdmits(0)
	}
	if cc.ctypeAdmits(ctype(cp)) {
		return true
	}
	if cc.fold {
		var buf [4]uint32
		for _, alt := range caseUnfold(cp, buf[:0]) {
			if alt >= 128 && cc.ctypeAdmits(ctype(alt)) {
				return true
			}
		}
	}
	return false
}

func (cc *charClass) matches(cp uint32) bool {
	if cp < 128 {
		return cc.getBit(cp)
	}
	return cc.holdsRange(cp) || cc.utf8Any || cc.hasCtype() && cc.matchCtype(cp)
}

func (cc *charClass) shorthand(ch int) {
	lower := ch | 32
	negated := ch != lower
	for cp := uint32(0); cp < 128; cp++ {
		var in bool
		switch lower {
		case 'd':
			in = '0' <= cp && cp <= '9'
		case 'w':
			in = isWordChar(cp)
		case 's':
			in = cp == ' ' || '\t' <= cp && cp <= '\r'
		case 'h':
			in = hexValue(int(cp)) >= 0
		}
		if in != negated {
			cc.setBit(cp)
		}
	}
	cc.utf8Any = cc.utf8Any || negated
}

var posixTypes = map[string]uint16{
	"alpha": ctypeAlpha, "digit": ctypeDigit, "alnum": ctypeAlnum,
	"upper": ctypeUpper, "lower": ctypeLower, "space": ctypeSpace,
	"blank": ctypeBlank, "xdigit": 0, "word": ctypeWord, "cntrl": ctypeCntrl,
	"print": ctypePrint, "graph": ctypeGraph, "ascii": 0, "punct": ctypePunct,
}

func posixASCII(name string, cp uint32) bool {
	digit := '0' <= cp && cp <= '9'
	lower := 'a' <= cp && cp <= 'z'
	upper := 'A' <= cp && cp <= 'Z'
	switch name {
	case "alpha":
		return lower || upper
	case "digit":
		return digit
	case "alnum":
		return lower || upper || digit
	case "upper":
		return upper
	case "lower":
		return lower
	case "space":
		return cp == ' ' || '\t' <= cp && cp <= '\r'
	case "blank":
		return cp == ' ' || cp == '\t'
	case "xdigit":
		return hexValue(int(cp)) >= 0
	case "word":
		return isWordChar(cp)
	case "cntrl":
		return cp < 32 || cp == 127
	case "print":
		return ' ' <= cp && cp <= '~'
	case "graph":
		return '!' <= cp && cp <= '~'
	case "ascii":
		return true
	case "punct":
		return '!' <= cp && cp <= '~' && !(lower || upper || digit)
	}
	return false
}

func (c *compiler) classAddPosix(cc, ascii *charClass, name string, neg bool, drop string, bracket bool) bool {
	typ, ok := posixTypes[name]
	if !ok {
		return false
	}
	restricted := bracket && c.flags&flagASCIIRange != 0
	dst := cc
	if restricted || name == "word" || name == "ascii" {
		dst = ascii
	}
	for cp := uint32(0); cp < 128; cp++ {
		in := posixASCII(name, cp) && strings.IndexByte(drop, byte(cp)) == -1
		if in != neg {
			dst.setBit(cp)
		}
	}
	switch {
	case typ == 0 || restricted || c.encoding == CharacterBinary:
		dst.utf8Any = dst.utf8Any || neg
	case c.encoding.japanese():
		// In MRI, non-ASCII Shift_JIS and Windows-31J characters
		// and multibyte EUC-JP characters are word, graph and print.
		in := typ&(ctypeWord|ctypeGraph|ctypePrint) != 0
		dst.utf8Any = dst.utf8Any || in != neg
	default:
		if cc.all|cc.none != 0 {
			c.fail("this character class union is not supported")
		}
		if neg {
			cc.no |= typ
		} else {
			cc.yes |= typ
		}
	}
	return true
}

func (c *compiler) classUnion(dst, src *charClass) {
	for i, b := range src.bitmap {
		dst.bitmap[i] |= b
	}
	for _, r := range src.ranges {
		dst.addRange(r.lo, r.hi)
	}
	dst.utf8Any = dst.utf8Any || src.utf8Any
	if !src.hasCtype() {
		return
	}
	if !dst.hasCtype() {
		dst.yes, dst.no, dst.all, dst.none = src.yes, src.no, src.all, src.none
	} else {
		if dst.all|dst.none|src.all|src.none != 0 {
			c.fail("this character class union is not supported")
		}
		dst.yes |= src.yes
		dst.no |= src.no
	}
}

func (c *compiler) classComplement(cc *charClass) {
	for i := range cc.bitmap {
		cc.bitmap[i] = ^cc.bitmap[i]
	}
	if cc.utf8Any {
		*cc = charClass{bitmap: cc.bitmap}
		return
	}
	if cc.hasCtype() {
		typeBits := cc.yes | cc.no
		terms := bits.OnesCount16(cc.all) + bits.OnesCount16(cc.none)
		if typeBits != 0 {
			terms++
		}
		if len(cc.ranges) != 0 || terms != 1 || cc.yes != 0 && cc.no != 0 || bits.OnesCount16(typeBits) > 1 {
			c.fail("this negated nested character class is not supported")
		}
		cc.yes, cc.no = cc.no|cc.none, cc.yes|cc.all
		cc.all, cc.none = 0, 0
		return
	}
	if len(cc.ranges) == 0 {
		cc.utf8Any = true
		return
	}

	out := make([]span, 0, len(cc.ranges)+2)
	for _, space := range [...]span{{128, maxCodepoint}, {classByte | 128, classByte | 255}} {
		next := space.lo
		for _, r := range cc.ranges {
			if r.lo < space.lo || r.lo > space.hi {
				continue
			}
			if r.lo > next {
				out = append(out, span{next, r.lo - 1})
			}
			next = r.hi + 1
		}
		if next <= space.hi {
			out = append(out, span{next, space.hi})
		}
	}
	cc.ranges = out
}

func (cc *charClass) ctypeToMasks() {
	if bits.OnesCount16(cc.yes|cc.no) == 1 && (cc.yes == 0 || cc.no == 0) {
		cc.all |= cc.yes
		cc.none |= cc.no
		cc.yes, cc.no = 0, 0
	}
}

func (c *compiler) classIntersect(dst, src *charClass) {
	for i, b := range src.bitmap {
		dst.bitmap[i] &= b
	}
	if src.utf8Any {
		return
	}
	if dst.utf8Any {
		bitmap := dst.bitmap
		*dst = *src
		dst.bitmap = bitmap
		dst.ranges = slices.Clone(src.ranges)
		return
	}
	dst.ctypeToMasks()
	src.ctypeToMasks()
	if dst.yes|dst.no != 0 && src.yes|src.no != 0 {
		c.fail("this character class intersection is not supported")
	}
	var out charClass
	for i, j := 0, 0; i < len(dst.ranges) && j < len(src.ranges); {
		a, b := dst.ranges[i], src.ranges[j]
		lo, hi := max(a.lo, b.lo), min(a.hi, b.hi)
		if lo <= hi {
			out.addRange(lo, hi)
		}
		if a.hi < b.hi {
			i++
		} else {
			j++
		}
	}
	out.filterCtype(dst.ranges, src)
	out.filterCtype(src.ranges, dst)
	if dst.hasCtype() && src.hasCtype() {
		dst.yes |= src.yes
		dst.no |= src.no
		dst.all |= src.all
		dst.none |= src.none
	} else {
		dst.yes, dst.no, dst.all, dst.none = 0, 0, 0, 0
	}
	dst.ranges = out.ranges
}

func (out *charClass) filterCtype(ranges []span, by *charClass) {
	if !by.hasCtype() {
		return
	}
	for _, r := range ranges {
		if r.lo&classByte != 0 {
			if by.matchCtype(r.lo) {
				out.addRange(r.lo, r.hi)
			}
			continue
		}
		for lo := r.lo; lo <= r.hi; {
			end := ctypeSpan(lo, r.hi)
			if by.matchCtype(lo) {
				out.addRange(lo, end)
			}
			lo = end + 1
		}
	}
}

func ctypeSpan(lo, hi uint32) uint32 {
	i := ctypeRun(lo)
	end := hi
	if i+1 < len(reCtypeRuns) {
		end = min(end, (reCtypeRuns[i+1]>>reCtypeMaskBits)-1)
	}
	if lo < reCtypeCntrlLo {
		end = min(end, reCtypeCntrlLo-1)
	} else if lo <= reCtypeCntrlHi {
		end = min(end, reCtypeCntrlHi)
	}
	return end
}

func (cc *charClass) closeFolding(cross charClass) {
	if len(cc.ranges) == 0 {
		cc.closeASCIIFolding(&cross)
		for _, pair := range uniFoldToASCII {
			if cross.getBit(pair.folded) && cc.getBit(pair.folded) {
				cc.addRange(pair.source, pair.source)
			}
		}
		cc.fold = cc.hasCtype()
		return
	}
	// These runs contain every non-ASCII source. Visit the folding
	// difference first, then the lowercase runs it can override.
	for _, runs := range [][]caseRun{uniFoldRuns[:], uniLowerRuns[:]} {
		for _, r := range runs {
			for cp := r.start; cp <= r.end; cp += r.stride {
				if cc.holdsRange(cp) {
					f := caseFold(cp)
					if f != cp {
						cc.addSpan(f, f)
					}
				}
			}
		}
	}
	cc.closeASCIIFolding(&cross)
	for _, runs := range [][]caseRun{uniFoldRuns[:], uniLowerRuns[:]} {
		for _, r := range runs {
			for cp := r.start; cp <= r.end; cp += r.stride {
				f := caseFold(cp)
				if f == cp {
					continue
				}
				if f < 128 && cross.getBit(f) && cc.getBit(f) || f >= 128 && cc.holdsRange(f) {
					cc.addRange(cp, cp)
				}
			}
		}
	}
	cc.fold = cc.hasCtype()
}

func (cc *charClass) closeASCIIFolding(cross *charClass) {
	for ch := uint32('A'); ch <= 'Z'; ch++ {
		lower := ch + ('a' - 'A')
		if cc.getBit(ch) || cc.getBit(lower) {
			cc.setBit(ch)
			cc.setBit(lower)
		}
		if cross.getBit(ch) || cross.getBit(lower) {
			cross.setBit(ch)
			cross.setBit(lower)
		}
	}
}
