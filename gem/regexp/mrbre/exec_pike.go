// Port of: mrbgems/mruby-regexp/src/re_exec.c (Pike VM).
// See mruby's LICENSE.

package mrbre

import (
	"math"
	"slices"
)

type thread struct {
	pc   uint32
	slot int
	sp   int
}

type pendingThread struct {
	pc, key uint32
	slot    int
}

type pikeState struct {
	visited           []uint32
	curr, next        []thread
	pending           []pendingThread
	caps              []int
	result            [maxCaptures*2 + 2]int
	ncap              int
	gen, keyMax, span uint32
	matched, cut      bool
}

func (v *pikeState) advanceGen() {
	if v.keyMax > math.MaxUint32-2*v.span {
		clear(v.visited)
		v.gen, v.keyMax = 0, v.span-1
	}
	v.gen += v.span
	v.keyMax += v.span
}

func (v *pikeState) slot(i int) []int {
	base := i * v.ncap
	return v.caps[base : base+v.ncap]
}

func (v *pikeState) allocSlot() int {
	n := len(v.caps)
	v.caps = slices.Grow(v.caps, v.ncap)[:n+v.ncap]
	return n / v.ncap
}

func (v *pikeState) copySlot(src int) int {
	dst := v.allocSlot()
	copy(v.slot(dst), v.slot(src))
	return dst
}

func (v *pikeState) compact() {
	if len(v.curr) == 0 {
		v.caps = v.caps[:0]
	} else if len(v.caps) > cap(v.caps)/2 {
		start := len(v.caps)
		for i := range v.curr {
			v.copySlot(v.curr[i].slot)
			v.curr[i].slot = i
		}
		n := copy(v.caps, v.caps[start:])
		v.caps = v.caps[:n]
	}
}

func (v *pikeState) addThread(p *Pattern, s string, list *[]thread, pc uint32, slot, sp int) {
	key := v.gen
	v.pending = v.pending[:0]
	for {
		for pc < uint32(len(p.code)) && v.visited[pc] < key {
			v.visited[pc] = key
			in := p.code[pc]
			switch in.op {
			case reJmp:
				pc = in.offset
				if in.a != 0 {
					if v.visited[pc] >= v.gen {
						pc = p.code[pc].offset
					} else {
						key = min(key+1, v.keyMax)
					}
				}
				continue
			case reSplit, reSplitNG:
				back := key
				if in.a != 0 && in.offset <= pc {
					if v.visited[in.offset] >= v.gen {
						pc++
						continue
					}
					back = min(key+1, v.keyMax)
				}
				cp := v.copySlot(slot)
				if in.op == reSplit {
					v.pending = append(v.pending, pendingThread{in.offset, back, cp})
					pc++
				} else {
					v.pending = append(v.pending, pendingThread{pc + 1, key, cp})
					pc, key = in.offset, back
				}
				continue
			case reSave:
				v.slot(slot)[in.offset] = sp
				pc++
				continue
			case reBOL, reEOL, reBOT, reEOT, reEOTNL, reWBound, reNWBound:
				if assertion(in.op, in.a, s, sp, p.binary, 0, p.encoding) {
					pc++
					continue
				}
			case reMatch:
				v.matched, v.cut = true, true
				copy(v.result[:], v.slot(slot))
				return
			default:
				*list = append(*list, thread{pc, slot, sp})
			}
			break
		}
		if len(v.pending) == 0 {
			return
		}
		t := v.pending[len(v.pending)-1]
		v.pending = v.pending[:len(v.pending)-1]
		pc, key, slot = t.pc, t.key, t.slot
	}
}

func (v *pikeState) run(p *Pattern, s string, start, limit int, poll *matchPoll, out []int) (bool, error) {
	v.ncap = 2 * len(p.names)
	if p.keepSlot != 0 {
		v.ncap += 2
	}
	v.span = min(p.loopDepth, 4) + 1
	v.gen = v.keyMax
	if len(v.visited) < len(p.code) {
		v.visited = slices.Grow(v.visited, len(p.code)-len(v.visited))[:len(p.code)]
	}
	v.keyMax = v.gen + v.span - 1
	if v.gen > math.MaxUint32-2*v.span {
		clear(v.visited)
		v.gen, v.keyMax = 0, v.span-1
	}
	v.curr, v.next, v.caps = v.curr[:0], v.next[:0], v.caps[:0]
	v.matched = false
	eol := -1
	for sp := start; sp <= len(s); sp++ {
		if poll.expired() {
			return false, ErrMatchTimeout
		}
		if !v.matched && sp > limit && len(v.curr) == 0 {
			break
		}
		if !v.matched && sp <= limit {
			if len(v.curr) == 0 {
				sp = p.candidate(s, sp, &eol)
				if sp < 0 || sp > limit {
					break
				}
			}
			if p.binary || !interiorEncoded(s, sp, p.encoding) {
				slot := v.allocSlot()
				resetCaptures(v.slot(slot))
				v.advanceGen()
				v.cut = false
				v.addThread(p, s, &v.curr, 0, slot, sp)
				if v.matched && len(v.curr) == 0 {
					break
				}
			}
		}
		if sp >= len(s) {
			break
		}
		v.compact()
		v.advanceGen()
		v.next = v.next[:0]
		v.cut = false
		ch := s[sp]
		cp, width := decodeEncoded(s, sp, p.binary, p.encoding)
		raw := width == 1 && ch >= 128
		if raw {
			cp |= classByte
		}
		for _, t := range v.curr {
			if t.sp != sp {
				v.next = append(v.next, t)
				continue
			}
			in := p.code[t.pc]
			used := width
			match := false
			switch in.op {
			case reChar:
				match, used = ch == in.a, 1
			case reByte:
				match, used = ch == in.a && raw, 1
			case reAny:
				match = ch != '\n'
			case reAnyNL:
				match = true
			case reClass, reNClass:
				match = p.classes[in.offset].matches(cp) == (in.op == reClass)
			}
			if match {
				v.addThread(p, s, &v.next, t.pc+1, t.slot, sp+used)
			}
			if v.cut {
				break
			}
		}
		v.curr, v.next = v.next, v.curr
		if v.matched && len(v.curr) == 0 {
			break
		}
	}
	if v.matched {
		p.copyMatch(out, v.result[:])
	}
	return v.matched, nil
}
