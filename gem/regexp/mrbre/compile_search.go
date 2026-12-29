// Port of: mrbgems/mruby-regexp/src/re_compile.c (bytecode analysis).
// See mruby's LICENSE.

package mrbre

import (
	"math/bits"
	"slices"
	"strings"
)

const (
	anchorNone = iota
	anchorBOL
	anchorBOT
)

const (
	endNone = iota
	endEOT
	endEOTNL
	endEOL
)

// computeWhole recognizes \A[class]*\z and \A[class]+\z, the check that a
// String is made of nothing else (String#blank?, formats): matchWhole answers
// it with a loop.
func (p *Pattern) computeWhole() {
	c := p.code
	if p.backtrack || len(p.names) != 1 {
		return
	}
	n := len(c)
	if n < 7 || c[0].op != reSave || c[1].op != reBOT || c[n-3].op != reEOT || c[n-2].op != reSave || c[n-1].op != reMatch {
		return
	}
	switch {
	case n == 7 && c[2].op == reClass && c[3].op == reSplitNG && c[3].offset == 2:
		p.whole, p.wholeMin = &p.classes[c[2].offset], 1
	case n == 8 && c[2].op == reSplit && c[2].offset == 5 && c[3].op == reClass && c[4].op == reJmp && c[4].offset == 2:
		p.whole = &p.classes[c[3].offset]
	}
}

// matchWhole reports whether all of s matches whole.
func (p *Pattern) matchWhole(s string) bool {
	if len(s) < p.wholeMin {
		return false
	}
	for i := 0; i < len(s); {
		cp, w := decodeEncoded(s, i, p.binary, p.encoding)
		if !p.whole.matches(cp) {
			return false
		}
		i += w
	}
	return true
}

func (p *Pattern) analyze() {
	p.loopDepth = markEmptyLoops(p.code)
	p.anchor = computeAnchor(p.code)
	if p.anchor != anchorBOT {
		var prefix [255]byte
		n := 0
	prefixWalk:
		for _, in := range p.code {
			switch in.op {
			case reSave, reBOL, reEOL, reBOT, reEOT, reEOTNL, reWBound, reNWBound:
			case reChar:
				prefix[n] = in.a
				n++
				if n == len(prefix) {
					break prefixWalk
				}
			default:
				break prefixWalk
			}
		}
		p.prefix = string(prefix[:n])
		p.literal = n > 0 && !p.backtrack && len(p.names) == 1 && len(p.code) == n+3 &&
			p.code[0].op == reSave && p.code[n+1].op == reSave && p.code[n+2].op == reMatch
		if p.prefix == "" && !p.encoding.japanese() {
			p.hasFirst = p.computeFirstSet()
			if p.hasFirst {
				n := 0
				for _, b := range p.firstSet {
					n += bits.OnesCount8(b)
				}
				p.hasFirst = n < 192
				if n <= len(p.firstBytes) {
					for b := range 256 {
						if p.firstOK(byte(b)) {
							p.firstBytes[p.firstCount] = byte(b)
							p.firstCount++
						}
					}
				}
			}
		}
	}
	p.computeWhole()
	p.endAnchor, p.endReach = p.computeEndAnchor()
	if p.endAnchor != endNone && !p.encoding.japanese() {
		p.nLast = p.computeLastSets()
		p.hasLast = p.nLast > 0
	}
	if !p.literal && p.anchor != anchorBOT {
		p.required = p.computeRequired()
	}
}

func computeAnchor(code []inst) int {
	seen := make([]bool, len(code))
	stack := []uint32{0}
	best := anchorBOT
	for len(stack) > 0 {
		pc := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for pc < uint32(len(code)) && !seen[pc] {
			seen[pc] = true
			in := code[pc]
			switch in.op {
			case reBOT:
			case reBOL:
				best = anchorBOL
			case reSave, reEOL, reEOT, reEOTNL, reWBound, reNWBound, reAtomic, reAtomicEnd:
				pc++
				continue
			case reJmp, reCall:
				pc = in.offset
				continue
			case reSplit, reSplitNG, reCond:
				stack = append(stack, pc+1)
				pc = in.offset
				continue
			default:
				return anchorNone
			}
			break
		}
		if pc >= uint32(len(code)) {
			return anchorNone
		}
	}
	return best
}

func utf8Lead(cp uint32) uint32 {
	switch {
	case cp < 0x80:
		return cp
	case cp < 0x800:
		return 0xc0 | cp>>6
	case cp < 0x10000:
		return 0xe0 | cp>>12
	default:
		return 0xf0 | cp>>18
	}
}

func (p *Pattern) firstOK(ch byte) bool {
	return p.firstSet[ch>>3]&(1<<(ch&7)) != 0
}

func (p *Pattern) classFirstBytes(cc *charClass) bool {
	if cc.hasCtype() {
		return false
	}
	for i, b := range cc.bitmap {
		p.firstSet[i] |= b
	}
	if cc.utf8Any {
		for i := 16; i < 32; i++ {
			p.firstSet[i] = 0xff
		}
		return true
	}
	for _, r := range cc.ranges {
		lo, hi := r.lo&0xff, r.hi&0xff
		if r.lo&classByte == 0 {
			lo, hi = utf8Lead(r.lo), utf8Lead(min(r.hi, maxCodepoint))
		}
		for b := lo; b <= hi; b++ {
			p.firstSet[b>>3] |= 1 << (b & 7)
		}
	}
	return true
}

func (p *Pattern) computeFirstSet() bool {
	seen := make([]bool, len(p.code))
	stack := []uint32{0}
	for len(stack) > 0 {
		pc := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for pc < uint32(len(p.code)) && !seen[pc] {
			seen[pc] = true
			in := p.code[pc]
			switch in.op {
			case reSave, reBOL, reEOL, reBOT, reEOT, reEOTNL, reGPos, reWBound, reNWBound, reAtomic, reAtomicEnd:
				pc++
				continue
			case reJmp, reCall:
				pc = in.offset
				continue
			case reSplit, reCond:
				stack = append(stack, pc+1)
				pc = in.offset
				continue
			case reSplitNG:
				stack = append(stack, in.offset)
				pc++
				continue
			case reByte, reChar:
				p.firstSet[in.a>>3] |= 1 << (in.a & 7)
			case reClass:
				if !p.classFirstBytes(&p.classes[in.offset]) {
					return false
				}
			default:
				return false
			}
			break
		}
		if pc >= uint32(len(p.code)) {
			return false
		}
	}
	return true
}

func markEmptyLoops(code []inst) uint32 {
	var delta []int
	var seen, stack []uint32
	mark := uint32(0)
	for pc, in := range code {
		if in.op == reMatch {
			break
		}
		if in.op != reJmp && in.op != reSplit && in.op != reSplitNG {
			continue
		}
		code[pc].a = 0
		if in.offset > uint32(pc) {
			continue
		}
		if seen == nil {
			seen = make([]uint32, len(code))
			stack = make([]uint32, 0, len(code))
		}
		mark++
		if !epsilonPath(code, in.offset, uint32(pc), seen, mark, stack) {
			continue
		}
		code[pc].a = 1
		if in.op == reJmp {
			code[in.offset].a = 1
		}
		if delta == nil {
			delta = make([]int, len(code)+1)
		}
		delta[in.offset]++
		delta[pc+1]--
	}
	depth, peak := 0, 0
	for _, d := range delta {
		depth += d
		peak = max(peak, depth)
	}
	return uint32(peak)
}

func epsilonPath(code []inst, start, goal uint32, seen []uint32, mark uint32, stack []uint32) bool {
	stack = append(stack[:0], start)
	for len(stack) > 0 {
		pc := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for pc != goal && pc < uint32(len(code)) && seen[pc] != mark {
			seen[pc] = mark
			in := code[pc]
			switch in.op {
			case reSave, reBOL, reEOL, reBOT, reEOT, reEOTNL, reWBound, reNWBound,
				reAtomic, reAtomicEnd, reBackref, reBackrefLevel, reCall, reAbsentStart:
				pc++
				continue
			case reJmp, reLookahead, reNegLookahead, reLookbehind, reNegLookbehind, reAbsent:
				pc = in.offset
				continue
			case reSplit, reSplitNG, reCond:
				stack = append(stack, pc+1)
				pc = in.offset
				continue
			}
			break
		}
		if pc == goal {
			return true
		}
	}
	return false
}

func (p *Pattern) computeEndAnchor() (kind, reach int) {
	dist := make([]int, len(p.code))
	for i := range dist {
		dist[i] = -1
	}
	dist[0] = 0
	for pc, in := range p.code {
		d := dist[pc]
		if d < 0 {
			continue
		}
		next, fork, width, here := pc+1, -1, 0, endNone
		switch in.op {
		case reEOT:
			here = endEOT
		case reEOTNL:
			here = endEOTNL
		case reEOL:
			here = endEOL
		case reSave, reBOL, reBOT, reGPos, reWBound, reNWBound, reAtomic, reAtomicEnd:
		case reChar, reByte:
			width = 1
		case reAny, reAnyNL, reNClass:
			width = 4
		case reClass:
			width = 1
			cc := &p.classes[in.offset]
			if cc.utf8Any || cc.hasCtype() || len(cc.ranges) != 0 {
				width = 4
			}
		case reJmp, reLookahead, reNegLookahead, reLookbehind, reNegLookbehind:
			next = int(in.offset)
		case reSplit, reSplitNG, reCond:
			fork = int(in.offset)
		default:
			return endNone, 0
		}
		if here != endNone {
			kind, reach = max(kind, here), max(reach, d)
			continue
		}
		if next <= pc || next >= len(dist) || fork >= 0 && (fork <= pc || fork >= len(dist)) {
			return endNone, 0
		}
		dist[next] = max(dist[next], d+width)
		if fork >= 0 {
			dist[fork] = max(dist[fork], d+width)
		}
	}
	return kind, reach
}

func (p *Pattern) computeRequired() string {
	type literalRun struct {
		pc   int
		text string
	}
	for _, in := range p.code {
		switch in.op {
		case reCall, reReturn, reAbsentStart, reAbsent, reAbsentEnd:
			return ""
		}
	}
	var runs []literalRun
	var top []literalRun
	const candidates = 16
	for pc := 0; pc < len(p.code); pc++ {
		in := p.code[pc]
		switch in.op {
		case reLookahead, reNegLookahead, reLookbehind, reNegLookbehind:
			pc = int(in.offset) - 1
		case reChar:
			start := pc
			var b strings.Builder
			b.WriteByte(in.a)
			for pc+1 < len(p.code) && p.code[pc+1].op == reChar {
				pc++
				b.WriteByte(p.code[pc].a)
			}
			r := literalRun{start, b.String()}
			runs = append(runs, r)
			insert := len(top)
			length := min(255, len(r.text))
			for insert > 0 && min(255, len(top[insert-1].text)) < length {
				insert--
			}
			if insert < candidates {
				top = slices.Insert(top[:min(len(top), candidates-1)], insert, r)
			}
		}
	}
	seen := make([]bool, len(p.code))
	stack := make([]uint32, 0, len(runs))
	for _, candidate := range top {
		lit := candidate.text[:min(255, len(candidate.text))]
		if strings.Contains(p.prefix, lit) {
			continue
		}
		clear(seen)
		for _, r := range runs {
			if strings.Contains(r.text, lit) {
				seen[r.pc] = true
			}
		}
		if !matchReachable(p.code, seen, stack) {
			return lit
		}
	}
	return ""
}

func matchReachable(code []inst, seen []bool, stack []uint32) bool {
	stack = append(stack[:0], 0)
	for len(stack) > 0 {
		pc := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for pc < uint32(len(code)) && !seen[pc] {
			seen[pc] = true
			in := code[pc]
			switch in.op {
			case reMatch:
				return true
			case reJmp, reLookahead, reNegLookahead, reLookbehind, reNegLookbehind:
				pc = in.offset
			case reSplit, reSplitNG, reCond:
				stack = append(stack, in.offset)
				pc++
			default:
				pc++
			}
		}
	}
	return false
}

// computeLastSets fills lastSets: the bytes a match can end with, then the
// bytes before those, up to len(lastSets) back. It walks from the
// instructions that consume a match's last character back to those that can
// consume the one before, over zero-width steps. A depth counts while every
// match is longer than it;
// it returns how many count. Behind a character that can be wider than a
// byte the sets still hold where the subject has an ASCII byte (a character
// of its own in UTF-8): lastWide marks those depths. A superset is safe (the engine still decides);
// assertions are walked over, which only lets more bytes in. Zero: a match
// can be empty, or an instruction consumes a character it does not describe
// byte by byte (., grapheme, backreference).
func (p *Pattern) computeLastSets() int {
	seen := make([]bool, len(p.code))
	var stack []uint32
	// next walks zero-width steps from pc: the consuming instructions it
	// gets to, and whether it gets to an end anchor; ok is false at an
	// instruction it cannot see past
	next := func(pc uint32, into []uint32) (out []uint32, end, ok bool) {
		clear(seen)
		out = into[:0]
		stack = append(stack[:0], pc)
		for len(stack) > 0 {
			pc := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for pc < uint32(len(p.code)) && !seen[pc] {
				seen[pc] = true
				in := p.code[pc]
				switch in.op {
				case reEOT, reEOTNL, reEOL:
					end = true
				case reSave, reBOL, reBOT, reGPos, reWBound, reNWBound, reAtomic, reAtomicEnd:
					pc++
					continue
				case reJmp, reLookahead, reNegLookahead, reLookbehind, reNegLookbehind:
					pc = in.offset
					continue
				case reSplit, reSplitNG, reCond:
					stack = append(stack, pc+1)
					pc = in.offset
					continue
				case reChar, reByte, reClass:
					out = append(out, pc)
				default:
					return nil, false, false
				}
				break
			}
			if pc >= uint32(len(p.code)) {
				return nil, false, false
			}
		}
		return out, end, true
	}
	first, end, ok := next(0, nil)
	if end || !ok {
		return 0 // an empty match ends after any byte
	}
	isFirst := make([]bool, len(p.code))
	for _, pc := range first {
		isFirst[pc] = true
	}
	// succ[pc]: the consuming instructions after consuming instruction pc;
	// atEnd: the ones after which the match can end
	succ := make([][]uint32, len(p.code))
	var atEnd []uint32
	for pc := 0; pc < len(p.code); pc++ {
		in := p.code[pc]
		switch in.op {
		case reChar, reByte, reClass:
		case reLookahead, reNegLookahead, reLookbehind, reNegLookbehind:
			// what a look-around consumes is not the match's: past its body
			pc = int(in.offset) - 1
			continue
		default:
			continue
		}
		out, end, ok := next(uint32(pc)+1, nil)
		if !ok {
			return 0
		}
		succ[pc] = out
		if end {
			atEnd = append(atEnd, uint32(pc))
		}
	}
	level := make([]bool, len(p.code))
	for _, pc := range atEnd {
		level[pc] = true
	}
	for depth := range p.lastSets {
		set := &p.lastSets[depth]
		starts := false
		for pc, on := range level {
			if !on {
				continue
			}
			in := p.code[pc]
			switch in.op {
			case reChar, reByte:
				set[in.a>>3] |= 1 << (in.a & 7)
			case reClass:
				cc := &p.classes[in.offset]
				for i, b := range cc.bitmap {
					set[i] |= b
				}
				// a character from 0x80 up ends with a byte from 0x80 up
				// (and an invalid byte decodes as itself)
				if cc.utf8Any || cc.hasCtype() || len(cc.ranges) != 0 {
					for i := 16; i < 32; i++ {
						set[i] = 0xff
					}
					p.lastWide |= 1 << depth
				}
			}
			starts = starts || isFirst[pc]
		}
		// past a character a match can start with, the next byte back says
		// nothing
		if starts || depth+1 == len(p.lastSets) {
			return depth + 1
		}
		prev := make([]bool, len(p.code))
		for pc, out := range succ {
			for _, n := range out {
				if level[n] {
					prev[pc] = true
					break
				}
			}
		}
		level = prev
	}
	return len(p.lastSets)
}
