// Port of: mrbgems/mruby-regexp/src/re_exec.c (backtracking VM).
// Includes ORuby's regexp_empty_iteration patch from scripts/mruby_vm_compat.rb.
// See mruby's LICENSE.

package mrbre

import "slices"

type pointKind uint8

const (
	pointFork pointKind = iota
	pointIter
	pointBarrier
	pointNeg
	pointCall
	pointReturn
	pointAbsent
	pointAbsentIter
	pointAbsentBack
)

type choicePoint struct {
	sp, undo, pass int
	pc, group      uint32
	kind           pointKind
}

type undoEntry struct {
	slot, old int
}

type backtrackState struct {
	cp          []choicePoint
	undo        []undoEntry
	history     []captureEvent
	slots       []int // captures, then loop position, pass and capture-state signature
	ncap, ncode int
	pass, seq   int
}

func (m *backtrackState) push(sp int, pc uint32, kind pointKind, group uint32) bool {
	if len(m.cp)+len(m.undo) >= stackLimit {
		return false
	}
	m.cp = append(m.cp, choicePoint{sp: sp, pc: pc, kind: kind, group: group, undo: len(m.undo), pass: m.pass})
	return true
}

func (m *backtrackState) log(slot, value int) bool {
	old := m.slots[slot]
	if old == value {
		return true
	}
	if len(m.cp)+len(m.undo) >= stackLimit {
		return false
	}
	m.undo = append(m.undo, undoEntry{slot, old})
	m.slots[slot] = value
	return true
}

func (m *backtrackState) undoTo(top int) {
	for i := len(m.undo) - 1; i >= top; i-- {
		u := m.undo[i]
		if u.slot < 0 {
			m.history = m.history[:len(m.history)-1]
		} else {
			m.slots[u.slot] = u.old
		}
	}
	m.undo = m.undo[:top]
}

func (m *backtrackState) barrier(group uint32) int {
	for i := len(m.cp) - 1; i >= 0; i-- {
		c := m.cp[i]
		if (c.kind == pointBarrier || c.kind == pointNeg) && c.group == group {
			return i
		}
	}
	return -1
}

// A zero-width iteration can still change what a subsequent backreference
// matches. Track unmatched, empty and nonempty groups, using the same FNV-1a
// signature as ORuby's C patch.
func (m *backtrackState) capsSignature() int {
	h := uint32(2166136261)
	for i := 2; i+1 < m.ncap; i += 2 {
		s, e := m.slots[i], m.slots[i+1]
		var state uint32
		if s >= 0 && e >= 0 {
			state = 1
			if s == e {
				state = 2
			}
		}
		h = (h ^ state) * 16777619
	}
	return int(h)
}

func (m *backtrackState) iterEmpty(key uint32, sp int) bool {
	base := m.ncap + int(key)
	return m.slots[base] == sp && m.slots[base+m.ncode] == m.pass &&
		m.slots[base+2*m.ncode] == m.capsSignature()
}

func (m *backtrackState) iterBegin(key uint32, sp int) bool {
	base := m.ncap + int(key)
	return m.log(base, sp) && m.log(base+m.ncode, m.pass) && m.log(base+2*m.ncode, m.capsSignature())
}

func (m *backtrackState) returnFrame() int {
	level := 0
	for i := len(m.cp) - 1; i >= 0; i-- {
		switch m.cp[i].kind {
		case pointReturn:
			level++
		case pointCall:
			if level == 0 {
				return i
			}
			level--
		}
	}
	return -1
}

func (m *backtrackState) run(p *Pattern, s string, start, origin, limit int, poll *matchPoll, out []int) (bool, error) {
	m.ncode = len(p.code)
	m.ncap = 2 * len(p.names)
	if p.keepSlot != 0 {
		m.ncap += 2
	}
	// after the captures, three slots per instruction for the empty-loop
	// checks (iterEmpty/iterBegin), which run only at an instruction that
	// markEmptyLoops marked: none to set up without one
	size := m.ncap
	if p.loopDepth != 0 {
		size += 3 * m.ncode
	}
	m.slots = slices.Grow(m.slots[:0], size)[:size]
	m.cp = m.cp[:0]
	m.undo = m.undo[:0]
	m.history = m.history[:0]
	if p.loopDepth != 0 {
		resetCaptures(m.slots[:m.ncap+m.ncode])
		clear(m.slots[m.ncap+m.ncode:])
	}
	eol := -1
	for sp := start; sp <= limit; sp++ {
		sp = p.candidate(s, sp, &eol)
		if sp < 0 || sp > limit {
			break
		}
		if !p.binary && interiorEncoded(s, sp, p.encoding) {
			continue
		}
		resetCaptures(m.slots[:m.ncap])
		m.pass, m.seq = 0, 0
		m.undoTo(0)
		ok, err := m.match(p, s, sp, origin, poll)
		if err != nil || !ok {
			if err != nil {
				return false, err
			}
			continue
		}
		p.copyMatch(out, m.slots[:m.ncap])
		return true, nil
	}
	return false, nil
}

func (m *backtrackState) match(p *Pattern, s string, sp, origin int, poll *matchPoll) (bool, error) {
	var pc uint32
	end := len(s)
	steps := 0
	binary := p.binary
	var in inst
	for {
		if pc >= uint32(len(p.code)) {
			goto fail
		}
		steps++
		if steps > stepLimit {
			return false, errEngineLimit
		}
		if poll.expired() {
			return false, ErrMatchTimeout
		}
		in = p.code[pc]
		switch in.op {
		case reChar, reByte:
			if sp >= end || s[sp] != in.a {
				goto fail
			}
			if in.op == reByte && !binary {
				if _, width := decodeEncoded(s[:end], sp, false, p.encoding); width != 1 {
					goto fail
				}
			}
			sp++
			pc++
		case reAny, reAnyNL, reClass, reNClass:
			if sp >= end || in.op == reAny && s[sp] == '\n' {
				goto fail
			}
			cp, width := decodeEncoded(s[:end], sp, binary, p.encoding)
			if in.op == reClass || in.op == reNClass {
				if width == 1 && cp >= 128 {
					cp |= classByte
				}
				if p.classes[in.offset].matches(cp) != (in.op == reClass) {
					goto fail
				}
			}
			sp += width
			pc++
		case reMatch:
			return true, nil
		case reJmp:
			pc = in.offset
			if in.a != 0 && m.iterEmpty(pc, sp) {
				pc = p.code[pc].offset
			}
		case reSplit, reSplitNG:
			primary, secondary := pc+1, in.offset
			if in.op == reSplitNG {
				primary, secondary = secondary, primary
			}
			kind := pointFork
			record := false
			if in.a != 0 {
				forward := in.offset > pc
				if !forward && m.iterEmpty(pc, sp) {
					pc++
					continue
				}
				// The iteration is the fall-through at a forward edge
				// and the jump target at a backward edge.
				record = forward == (in.op == reSplit)
				if !record {
					kind = pointIter
				}
			}
			group := uint32(0)
			if kind == pointIter {
				group = pc
			}
			if !m.push(sp, secondary, kind, group) || record && !m.iterBegin(pc, sp) {
				return false, errEngineLimit
			}
			pc = primary
		case reGrapheme:
			if sp >= end {
				goto fail
			}
			next, err := graphemeEnd(s[:end], sp, p, poll)
			if err != nil {
				return false, err
			}
			sp = next
			pc++
		case reSave:
			slot := int(in.offset)
			if slot >= m.ncap {
				goto fail
			}
			if !m.log(slot, sp) || slot&1 == 0 && !m.log(slot+1, -1) ||
				p.nestedGroups&(1<<(slot/2)) != 0 && !m.recordCapture(slot, sp) {
				return false, errEngineLimit
			}
			pc++
		case reBOL, reEOL, reBOT, reEOT, reEOTNL, reWBound, reNWBound, reGPos:
			if !assertion(in.op, in.a, s[:end], sp, binary, origin, p.encoding) {
				goto fail
			}
			pc++
		case reBackref, reBackrefLevel:
			var a, b int
			var fold bool
			if in.op == reBackrefLevel {
				ref := p.nestedRefs[in.offset]
				var err error
				a, b, err = m.captureAtLevel(ref, poll)
				if err != nil {
					return false, err
				}
				fold = ref.fold
			} else {
				slot := int(in.a) * 2
				if slot+1 >= m.ncap {
					goto fail
				}
				a, b = m.slots[slot], m.slots[slot+1]
				fold = in.offset != 0
			}
			if a < 0 || b < a {
				goto fail
			}
			if fold {
				used := compareFolded(s[sp:end], s[a:b], binary, p.encoding)
				if used < 0 {
					goto fail
				}
				sp += used
			} else {
				size := b - a
				if size > end-sp || s[sp:sp+size] != s[a:b] {
					goto fail
				}
				sp += size
			}
			pc++
		case reCond:
			slot := int(in.a) * 2
			if slot+1 < m.ncap && m.slots[slot] >= 0 && m.slots[slot+1] >= 0 {
				pc++
			} else {
				pc = in.offset
			}
		case reLookahead, reNegLookahead, reLookbehind, reNegLookbehind, reLBWidth:
			if in.op != reLBWidth {
				kind := pointBarrier
				if in.op == reNegLookahead || in.op == reNegLookbehind {
					kind = pointNeg
				}
				if !m.push(sp, in.offset, kind, p.code[in.offset-1].offset) {
					return false, errEngineLimit
				}
				m.seq++
				m.pass = m.seq
				pc++
				in = p.code[pc]
				if in.op != reLBWidth {
					continue
				}
			}
			from := rewindEncoded(s[:end], sp, in.offset, binary, p.encoding)
			if from < 0 {
				goto fail
			}
			sp = from
			pc++
		case reLookEnd:
			i := m.barrier(in.offset)
			if i < 0 {
				goto fail
			}
			c := m.cp[i]
			if in.a&lookLanding != 0 && sp != c.sp {
				goto fail
			}
			m.cp, m.pass = m.cp[:i], c.pass
			if in.a&lookNegated != 0 {
				m.undoTo(c.undo)
				goto fail
			}
			sp = c.sp
			pc++
		case reAtomic:
			if !m.push(sp, pc+1, pointBarrier, in.offset) {
				return false, errEngineLimit
			}
			pc++
		case reAtomicEnd:
			i := m.barrier(in.offset)
			if i < 0 {
				goto fail
			}
			m.cp = m.cp[:i]
			pc++
		case reCall:
			slot := int(in.a)*2 + 1
			if slot < m.ncap && !m.log(slot, -1) || !m.push(sp, pc+1, pointCall, uint32(in.a)) {
				return false, errEngineLimit
			}
			if p.nestedGroups != 0 && (!m.recordCapture(nestEnter, sp) ||
				p.nestedGroups&(1<<in.a) != 0 && !m.recordCapture(slot-1, sp)) {
				return false, errEngineLimit
			}
			pc = in.offset
		case reReturn:
			i := m.returnFrame()
			slot := int(in.a) * 2
			if i < 0 || slot+1 >= m.ncap || in.a == 0 && !binary && interiorEncoded(s[:end], sp, p.encoding) {
				goto fail
			}
			c := m.cp[i]
			if !m.log(slot, c.sp) || !m.log(slot+1, sp) || !m.push(sp, 0, pointReturn, uint32(in.a)) {
				return false, errEngineLimit
			}
			if p.nestedGroups != 0 && (p.nestedGroups&(1<<in.a) != 0 && !m.recordCapture(slot+1, sp) ||
				!m.recordCapture(nestLeave, sp)) {
				return false, errEngineLimit
			}
			pc = c.pc
		case reAbsentStart:
			if !m.push(sp, uint32(end), pointAbsent, uint32(end)) {
				return false, errEngineLimit
			}
			pc++
		case reAbsent:
			i := len(m.cp) - 1
			if i < 0 || m.cp[i].kind != pointAbsent {
				goto fail
			}
			st := m.cp[i]
			m.cp, m.pass = m.cp[:i], st.pass
			end = int(st.group)
			reach := int(int32(st.pc))
			if reach < st.sp {
				goto fail
			}
			if sp >= reach {
				if reach > st.sp {
					prev := rewindEncoded(s[:end], reach, 0x101, binary, p.encoding)
					if prev >= 0 && !m.push(prev, in.offset, pointAbsentBack, uint32(st.sp)) {
						return false, errEngineLimit
					}
				}
				sp, pc = reach, in.offset
				continue
			}
			_, width := decodeEncoded(s[:end], sp, binary, p.encoding)
			if !m.push(st.sp, st.pc, pointAbsent, st.group) ||
				!m.push(sp+width, pc, pointAbsentIter, 0) {
				return false, errEngineLimit
			}
			end = reach
			m.seq++
			m.pass = m.seq
			pc++
		case reAbsentEnd:
			i := len(m.cp) - 1
			for i >= 0 && m.cp[i].kind != pointAbsentIter {
				i--
			}
			if i < 1 || m.cp[i-1].kind != pointAbsent {
				goto fail
			}
			it, st := m.cp[i], &m.cp[i-1]
			reach := -1
			if sp >= it.sp {
				reach = rewindEncoded(s[:end], sp, 0x101, binary, p.encoding)
			} else if sp != st.sp {
				reach = sp
			}
			if reach < int(int32(st.pc)) {
				st.pc = uint32(reach)
			}
			m.cp = m.cp[:i]
			m.undoTo(it.undo)
			m.pass, sp, pc = it.pass, it.sp, it.pc
		default:
			goto fail
		}
		continue

	fail:
		for {
			i := len(m.cp) - 1
			if i < 0 {
				return false, nil
			}
			c := m.cp[i]
			m.cp = m.cp[:i]
			m.undoTo(c.undo)
			m.pass = c.pass
			switch c.kind {
			case pointBarrier, pointCall, pointReturn:
				continue
			case pointAbsent:
				end = int(c.group)
				continue
			case pointAbsentBack:
				if c.sp > int(c.group) {
					prev := rewindEncoded(s[:end], c.sp, 0x101, binary, p.encoding)
					if prev >= 0 && !m.push(prev, c.pc, pointAbsentBack, c.group) {
						return false, errEngineLimit
					}
				}
			}
			sp, pc = c.sp, c.pc
			if c.kind == pointIter && !m.iterBegin(c.group, sp) {
				return false, errEngineLimit
			}
			break
		}
	}
}
