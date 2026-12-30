package mrbre

import (
	"sort"
	"unicode/utf8"
)

func graphemeProperties(cp uint32) uint8 {
	if cp < 128 {
		switch cp {
		case '\r':
			return gbCR
		case '\n':
			return gbLF
		}
		if cp < 32 || cp == 127 {
			return gbControl
		}
		return gbOther
	}
	i := sort.Search(len(graphemeRuns), func(i int) bool { return graphemeRuns[i]>>7 > cp })
	return uint8(graphemeRuns[i-1] & 0x7f)
}

type graphemeState struct {
	previous, indic                        uint8
	regionalOdd, pictograph, pictographZWJ bool
}

func (g *graphemeState) accept(props uint8) {
	class := props & 0xf
	switch props & 0x30 {
	case incbConsonant:
		g.indic = incbConsonant
	case incbLinker:
		if g.indic != incbNone {
			g.indic = incbLinker
		}
	case incbExtend:
	default:
		g.indic = incbNone
	}
	g.pictographZWJ = g.pictograph && class == gbZWJ
	g.pictograph = props&gbPictographic != 0 || g.pictograph && class == gbExtend
	g.regionalOdd = class == gbRegionalIndicator && !g.regionalOdd
	g.previous = class
}

func (g graphemeState) joins(props uint8) bool {
	prev, next := g.previous, props&0xf
	switch {
	case prev == gbCR && next == gbLF:
		return true
	case prev == gbCR || prev == gbLF || prev == gbControl,
		next == gbCR || next == gbLF || next == gbControl:
		return false
	case prev == gbL:
		if next == gbL || next == gbV || next == gbLV || next == gbLVT {
			return true
		}
	case prev == gbLV || prev == gbV:
		if next == gbV || next == gbT {
			return true
		}
	case prev == gbLVT || prev == gbT:
		if next == gbT {
			return true
		}
	}
	return next == gbExtend || next == gbZWJ || next == gbSpacingMark || prev == gbPrepend ||
		g.indic == incbLinker && props&0x30 == incbConsonant ||
		g.pictographZWJ && props&gbPictographic != 0 ||
		g.regionalOdd && next == gbRegionalIndicator
}

// graphemeEnd consumes one extended grapheme cluster from start. A caller
// may start a search inside a cluster. Ruby then treats start as a boundary.
func graphemeEnd(s string, start int, p *Pattern, poll *matchPoll) (int, error) {
	cp, width := decodeEncoded(s, start, p.binary, p.encoding)
	end := start + width
	if p.encoding != CharacterUTF8 || p.binary {
		if cp == '\r' && end < len(s) && s[end] == '\n' {
			end++
		}
		return end, nil
	}
	var state graphemeState
	state.accept(graphemeProperties(cp))
	for end < len(s) {
		if poll.expired() {
			return 0, ErrMatchTimeout
		}
		cp, width = decode(s, end, false)
		props := graphemeProperties(cp)
		if !state.joins(props) {
			break
		}
		state.accept(props)
		end += width
	}
	return end, nil
}

// GraphemeLen is the size of the extended grapheme cluster UTF-8 text b, which
// isn't empty, starts with.
func GraphemeLen(b []byte) int {
	r, end := utf8.DecodeRune(b)
	var state graphemeState
	state.accept(graphemeProperties(uint32(r)))
	for end < len(b) {
		r, width := utf8.DecodeRune(b[end:])
		props := graphemeProperties(uint32(r))
		if !state.joins(props) {
			break
		}
		state.accept(props)
		end += width
	}
	return end
}
