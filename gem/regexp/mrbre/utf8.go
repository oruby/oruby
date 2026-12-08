// Port of: mrbgems/mruby-regexp/src/re_utf8.c.
// See mruby's LICENSE.

package mrbre

const (
	ctypeAlpha uint16 = 1 << iota
	ctypeUpper
	ctypeLower
	ctypeDigit
	ctypeAlnum
	ctypeWord
	ctypePunct
	ctypeSpace
	ctypeBlank
	ctypeGraph
	ctypePrint
	ctypeCntrl
)

func ctypeRun(cp uint32) int {
	lo, hi := 0, len(reCtypeRuns)
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if reCtypeRuns[mid]>>reCtypeMaskBits <= cp {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo
}

func ctype(cp uint32) uint16 {
	if cp < reCtypeMin {
		return 0
	}
	t := uint16(reCtypeRuns[ctypeRun(cp)] & ((1 << reCtypeMaskBits) - 1))
	if reCtypeCntrlLo <= cp && cp <= reCtypeCntrlHi {
		t |= ctypeCntrl
	}
	return t
}

func isWordChar(cp uint32) bool {
	return 'a' <= cp && cp <= 'z' || 'A' <= cp && cp <= 'Z' || '0' <= cp && cp <= '9' || cp == '_'
}
