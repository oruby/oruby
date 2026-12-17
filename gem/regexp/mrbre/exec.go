// Port of: mrbgems/mruby-regexp/src/re_exec.c (search and shared operations).
// See mruby's LICENSE.

package mrbre

import (
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	ErrMatchTimeout = errors.New("regexp match timeout")
	errEngineLimit  = errors.New("regexp match timeout: native engine limit exceeded")
)

const (
	stepLimit  = 1000000
	stackLimit = 2048
)

type matchPoll struct {
	deadline time.Time
	left     uint8
}

func (m *matchPoll) expired() bool {
	if m.deadline.IsZero() {
		return false
	}
	m.left--
	return m.left == 0 && !time.Now().Before(m.deadline)
}

func decode(s string, sp int, binary bool) (uint32, int) {
	b := s[sp]
	if b < 128 || binary {
		return uint32(b), 1
	}
	r, width := utf8.DecodeRuneInString(s[sp:])
	if width == 1 {
		return uint32(b), 1
	}
	return uint32(r), width
}

func interior(s string, sp int) bool {
	if sp == len(s) || s[sp]&0xc0 != 0x80 {
		return false
	}
	start := sp
	for start > 0 && sp-start < 3 && s[start]&0xc0 == 0x80 {
		start--
	}
	if s[start] < 0xc0 {
		return false
	}
	_, width := utf8.DecodeRuneInString(s[start:])
	return start+width > sp
}

func rewind(s string, sp int, packed uint32, binary bool) int {
	if binary {
		return max(-1, sp-int(packed>>8))
	}
	for n := packed & 0xff; n > 0; n-- {
		if sp == 0 {
			return -1
		}
		sp--
		for sp > 0 && interior(s, sp) {
			sp--
		}
	}
	return sp
}

func subjectWord(s string, sp int, binary bool) bool {
	if sp == len(s) {
		return false
	}
	b := s[sp]
	if b < 128 {
		return isWordChar(uint32(b))
	}
	if binary {
		return false
	}
	cp, _ := decode(s, sp, false)
	return ctype(cp)&ctypeWord != 0
}

func assertion(op opcode, mode uint8, s string, sp int, binary bool, origin int) bool {
	switch op {
	case reBOL:
		return sp == 0 || sp != len(s) && s[sp-1] == '\n'
	case reEOL:
		return sp == len(s) || s[sp] == '\n'
	case reBOT:
		return sp == 0
	case reEOT:
		return sp == len(s)
	case reEOTNL:
		return sp == len(s) || sp+1 == len(s) && s[sp] == '\n'
	case reGPos:
		return sp == origin
	case reWBound, reNWBound:
		if mode != boundaryDefault {
			japanese := mode == boundaryJapanese
			word := func(ch byte) bool {
				return isWordChar(uint32(ch)) || japanese && ch >= 128
			}
			before := sp > 0 && word(s[sp-1])
			after := sp < len(s) && word(s[sp])
			return (before != after) == (op == reWBound)
		}
		before := false
		if sp > 0 {
			start := sp - 1
			if s[start] < 128 || binary {
				before = isWordChar(uint32(s[start]))
			} else {
				for start > 0 && interior(s, start) {
					start--
				}
				before = subjectWord(s, start, false)
			}
		}
		boundary := before != subjectWord(s, sp, binary)
		return boundary == (op == reWBound)
	}
	return false
}

func compareFolded(subject, captured string, binary bool, encoding CharacterEncoding) int {
	i := 0
	for j := 0; j < len(captured); {
		if i >= len(subject) {
			return -1
		}
		a, aw := decode(subject, i, binary)
		b, bw := decode(captured, j, binary)
		switch {
		case encoding.japanese():
			a, b = japaneseCaseFold(a, encoding), japaneseCaseFold(b, encoding)
		case encoding == CharacterBinary || binary:
			a, b = asciiFold(a), asciiFold(b)
		default:
			a, b = caseFold(a), caseFold(b)
		}
		if a != b {
			return -1
		}
		i += aw
		j += bw
	}
	return i
}

func (p *Pattern) candidate(s string, sp int, eol *int) int {
	if p.endAnchor != endNone {
		end, reach := len(s), p.endReach
		if p.endAnchor == endEOTNL {
			reach++
		} else if p.endAnchor == endEOL {
			if *eol < sp {
				*eol = len(s)
				if n := strings.IndexByte(s[sp:], '\n'); n >= 0 {
					*eol = sp + n
				}
			}
			end = *eol
		}
		sp = max(sp, end-reach)
	}
	if p.anchor != anchorNone && !assertion(reBOL, 0, s, sp, p.binary, 0) {
		nl := strings.IndexByte(s[sp:], '\n')
		if nl < 0 || sp+nl+1 == len(s) {
			return -1
		}
		sp += nl + 1
	}
	if p.prefix != "" {
		i := strings.Index(s[sp:], p.prefix)
		if i < 0 {
			return -1
		}
		return sp + i
	}
	if !p.hasFirst {
		return sp
	}
	if sp == len(s) {
		return -1
	}
	if p.firstOK(s[sp]) {
		return sp
	}
	if p.firstCount == 0 {
		for i := sp + 1; i < len(s); i++ {
			if p.firstOK(s[i]) {
				return i
			}
		}
		return -1
	}
	// Bound each byte scan by the closest candidate already found.
	found := len(s)
	for _, b := range p.firstBytes[:p.firstCount] {
		if i := strings.IndexByte(s[sp+1:found], b); i >= 0 {
			found = sp + 1 + i
		}
	}
	if found == len(s) {
		return -1
	}
	return found
}

type matchSpace struct {
	pike pikeState
	bt   backtrackState
}

var matchPool = sync.Pool{New: func() any { return new(matchSpace) }}

// FindAt returns the first set of byte offsets at or after pos.
func (p *Pattern) FindAt(s string, pos int) ([]int, error) {
	return p.FindAtDeadline(s, pos, time.Time{})
}

// FindAtDeadline returns a match or stops when deadline has passed.
func (p *Pattern) FindAtDeadline(s string, pos int, deadline time.Time) ([]int, error) {
	return p.findAt(s, pos, pos, deadline)
}

// FindAtOrigin supplies a fixed position for \G when the search start changes.
func (p *Pattern) FindAtOrigin(s string, pos, origin int, deadline time.Time) ([]int, error) {
	return p.findAt(s, pos, origin, deadline)
}

// MatchAtDeadline searches without allocating a result slice.
func (p *Pattern) MatchAtDeadline(s string, pos int, deadline time.Time) (bool, error) {
	var scratch [maxCaptures*2 + 2]int
	return p.execDeadline(s, pos, pos, deadline, scratch[:])
}

func (p *Pattern) findAt(s string, pos, origin int, deadline time.Time) ([]int, error) {
	var scratch [maxCaptures*2 + 2]int
	ok, err := p.execDeadline(s, pos, origin, deadline, scratch[:])
	if err != nil || !ok {
		return nil, err
	}
	return append([]int(nil), scratch[:2*len(p.names)]...), nil
}

func (p *Pattern) execDeadline(s string, pos, origin int, deadline time.Time, out []int) (bool, error) {
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		return false, ErrMatchTimeout
	}
	ok, err := p.execRange(s, pos, origin, len(s), deadline, out)
	if !deadline.IsZero() && !time.Now().Before(deadline) {
		return false, ErrMatchTimeout
	}
	return ok, err
}

func (p *Pattern) execRange(s string, pos, origin, limit int, deadline time.Time, out []int) (bool, error) {
	if pos < 0 || pos > limit || p.anchor == anchorBOT && pos != 0 {
		return false, nil
	}
	if p.literal {
		for i := strings.Index(s[pos:], p.prefix); i >= 0; i = strings.Index(s[pos:], p.prefix) {
			at := pos + i
			if at > limit {
				break
			}
			if p.binary || !interior(s, at) {
				out[0], out[1] = at, at+len(p.prefix)
				return true, nil
			}
			pos = at + 1
		}
		return false, nil
	}
	if p.required != "" && !strings.Contains(s[pos:], p.required) {
		return false, nil
	}
	if p.anchor == anchorBOT {
		limit = 0
	}
	space := matchPool.Get().(*matchSpace)
	defer matchPool.Put(space)
	poll := matchPoll{deadline: deadline}
	if p.backtrack {
		return space.bt.run(p, s, pos, origin, limit, &poll, out)
	}
	return space.pike.run(p, s, pos, limit, &poll, out)
}

// FindLastAtDeadline is mruby's reverse search. The limit bounds where an
// attempt starts in bytes, while the attempt sees the whole subject.
func (p *Pattern) FindLastAtDeadline(s string, limit int, deadline time.Time) ([]int, error) {
	const probeSpan = 256
	limit = min(limit, len(s))
	if limit < 0 {
		return nil, nil
	}
	var capture, last [maxCaptures*2 + 2]int
	search := func(pos int) (bool, error) {
		if !deadline.IsZero() && !time.Now().Before(deadline) {
			return false, ErrMatchTimeout
		}
		ok, err := p.execRange(s, pos, pos, limit, deadline, capture[:])
		if !deadline.IsZero() && !time.Now().Before(deadline) {
			return false, ErrMatchTimeout
		}
		return ok, err
	}
	found := false
	for width := 1; ; width *= 2 {
		start := max(0, limit-width+1)
		if len(s)-start > probeSpan {
			break
		}
		ok, err := search(start)
		if err != nil {
			return nil, err
		}
		if ok {
			found = true
			break
		}
		if start == 0 {
			return nil, nil
		}
	}
	if !found {
		ok, err := search(0)
		if !ok || err != nil {
			return nil, err
		}
	}
	// Resume after the attempt's start to keep overlapping matches in view.
	for {
		last = capture
		pos := capture[p.keepSlot] + 1
		if pos > limit {
			break
		}
		ok, err := search(pos)
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
	}
	return append([]int(nil), last[:2*len(p.names)]...), nil
}

func (p *Pattern) copyMatch(out, caps []int) {
	copy(out, caps[:2*len(p.names)])
	if p.keepSlot != 0 {
		out[p.keepSlot] = out[0]
		if caps[p.keepSlot] >= 0 {
			out[0] = caps[p.keepSlot]
		}
	}
}

func resetCaptures(caps []int) {
	for i := range caps {
		caps[i] = -1
	}
}
