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
		if p.prefix == "" {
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
	p.endAnchor, p.endReach = p.computeEndAnchor()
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
