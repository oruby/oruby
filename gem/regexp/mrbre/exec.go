// Port of: mrbgems/mruby-regexp/src/re_exec.c (search and shared operations).
// See mruby's LICENSE.

package mrbre

import (
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/oruby/oruby/gem/regexp/internal/jis"
)

var (
	ErrMatchTimeout = errors.New("regexp match timeout")
	errEngineLimit  = errors.New("regexp match timeout: native engine limit exceeded")
)

const (
	stepLimit  = 1000000
	stackLimit = 2048
)

// matchPoll is how a running match notices its deadline: it reads the clock
// once every 256 steps. With a timeout instead of a deadline the clock first
// starts at that first poll, so a match that ends sooner never reads it.
type matchPoll struct {
	deadline time.Time
	timeout  time.Duration
	left     uint8
}

func (m *matchPoll) expired() bool {
	if m.deadline.IsZero() {
		if m.timeout > 0 {
			m.left--
			if m.left == 0 {
				m.deadline = time.Now().Add(m.timeout)
			}
		}
		return false
	}
	m.left--
	return m.left == 0 && !time.Now().Before(m.deadline)
}

func jisEncName(enc CharacterEncoding) string {
	switch enc {
	case CharacterEUCJP:
		return "EUC-JP"
	case CharacterShiftJIS:
		return "Shift_JIS"
	default:
		return "Windows-31J"
	}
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

func decodeEncoded(s string, sp int, binary bool, enc CharacterEncoding) (uint32, int) {
	b := s[sp]
	if b < 128 || binary {
		return uint32(b), 1
	}
	if enc.japanese() {
		w := max(1, jis.Width(s[sp:], jisEncName(enc)))
		return jis.Pack(s[sp : sp+w]), w
	}
	r, width := utf8.DecodeRuneInString(s[sp:])
	if width == 1 {
		return uint32(b), 1
	}
	return uint32(r), width
}

// jisSyncAnchor finds a byte offset <= sp guaranteed to lie on a character
// boundary: < 0x80 for EUC-JP, < 0x40 for Shift_JIS / Windows-31J.
func jisSyncAnchor(s string, sp int, enc CharacterEncoding) int {
	limit := byte(0x40)
	if enc == CharacterEUCJP {
		limit = 0x80
	}
	i := sp
	for i > 0 && s[i-1] >= limit {
		i--
	}
	return i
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

func interiorEncoded(s string, sp int, enc CharacterEncoding) bool {
	if !enc.japanese() {
		return interior(s, sp)
	}
	if sp <= 0 || sp >= len(s) {
		return false
	}
	if enc == CharacterEUCJP {
		if s[sp] < 0x80 || s[sp-1] < 0x80 {
			return false
		}
	} else if s[sp] < 0x40 || s[sp-1] < 0x80 {
		return false
	}
	name := jisEncName(enc)
	i := jisSyncAnchor(s, sp, enc)
	for i < sp {
		i += max(1, jis.Width(s[i:], name))
	}
	return i > sp
}

func rewind(s string, sp int, packed uint32, binary bool) int {
	return rewindEncoded(s, sp, packed, binary, CharacterUTF8)
}

func rewindEncoded(s string, sp int, packed uint32, binary bool, enc CharacterEncoding) int {
	if binary {
		return max(-1, sp-int(packed>>8))
	}
	if enc.japanese() {
		n := int(packed & 0xff)
		if n == 0 {
			return sp
		}
		name := jisEncName(enc)
		// Walk backward by collecting character start positions from a safe anchor.
		anchor := jisSyncAnchor(s, sp, enc)
		for anchor > 0 {
			var starts []int
			i := anchor
			for i < sp {
				starts = append(starts, i)
				i += max(1, jis.Width(s[i:], name))
			}
			if len(starts) >= n {
				return starts[len(starts)-n]
			}
			n -= len(starts)
			sp = anchor
			anchor = jisSyncAnchor(s, sp-1, enc)
		}
		var starts []int
		for i := 0; i < sp; {
			starts = append(starts, i)
			i += max(1, jis.Width(s[i:], name))
		}
		if len(starts) < n {
			return -1
		}
		return starts[len(starts)-n]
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

func assertion(op opcode, mode uint8, s string, sp int, binary bool, origin int, enc CharacterEncoding) bool {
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
			before := false
			if sp > 0 {
				if japanese && enc.japanese() && enc != CharacterEUCJP && s[sp-1] >= 0x40 && s[sp-1] < 0x80 {
					prev := rewindEncoded(s, sp, 1, false, enc)
					if prev >= 0 {
						cp, _ := decodeEncoded(s, prev, false, enc)
						before = cp >= 128 || isWordChar(cp)
					}
				} else {
					ch := s[sp-1]
					before = isWordChar(uint32(ch)) || japanese && ch >= 128
				}
			}
			after := false
			if sp < len(s) {
				ch := s[sp]
				after = isWordChar(uint32(ch)) || japanese && ch >= 128
			}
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
		a, aw := decodeEncoded(subject, i, binary, encoding)
		b, bw := decodeEncoded(captured, j, binary, encoding)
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
	if p.anchor != anchorNone && !assertion(reBOL, 0, s, sp, p.binary, 0, p.encoding) {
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

// endCanMatch reports whether a match from pos can end where the end
// anchor allows, by the bytes before each such place (lastSets). A subject
// with a line break after pos under $ is left to the engine.
func (p *Pattern) endCanMatch(s string, pos int) bool {
	n := len(s)
	ends := func(end int) bool {
		for k := range p.nLast {
			i := end - 1 - k
			if i < pos || p.lastSets[k][s[i]>>3]&(1<<(s[i]&7)) == 0 {
				return false
			}
			if s[i] >= 0x80 && p.lastWide&(1<<k) != 0 {
				return true // a wider character: bytes back from here are not characters
			}
		}
		return true
	}
	switch p.endAnchor {
	case endEOT:
		return ends(n)
	case endEOTNL:
		return ends(n) || n > 0 && s[n-1] == '\n' && ends(n-1)
	case endEOL:
		return strings.IndexByte(s[pos:], '\n') >= 0 || ends(n)
	}
	return true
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
	return p.execRange(s, pos, pos, len(s), matchPoll{deadline: deadline}, scratch[:])
}

// FindAtOriginTimeout is FindAtOrigin given a time budget rather than a
// deadline. The clock starts only once the match runs long (see matchPoll),
// so the caller need not read it before every search: Rails sets
// Regexp.timeout, and most searches end within a few steps.
func (p *Pattern) FindAtOriginTimeout(s string, pos, origin int, timeout time.Duration) ([]int, error) {
	return p.findPoll(s, pos, origin, matchPoll{timeout: timeout})
}

// MatchAtTimeout is MatchAtDeadline given a time budget (FindAtOriginTimeout).
func (p *Pattern) MatchAtTimeout(s string, pos int, timeout time.Duration) (bool, error) {
	var scratch [maxCaptures*2 + 2]int
	return p.execRange(s, pos, pos, len(s), matchPoll{timeout: timeout}, scratch[:])
}

// FindHereTimeout returns the match that begins at pos, or nil, without
// searching on (mrb_re_exec_at).
func (p *Pattern) FindHereTimeout(s string, pos int, timeout time.Duration) ([]int, error) {
	if pos < 0 || pos > len(s) || !p.canBegin(s, pos) {
		return nil, nil
	}
	var scratch [maxCaptures*2 + 2]int
	ok, err := p.execRange(s, pos, pos, pos, matchPoll{timeout: timeout}, scratch[:])
	if err != nil || !ok {
		return nil, err
	}
	return append([]int(nil), scratch[:2*len(p.names)]...), nil
}

// canBegin is candidate asked about sp alone: false when no match begins
// there, by its first bytes.
func (p *Pattern) canBegin(s string, sp int) bool {
	if p.anchor != anchorNone && !assertion(reBOL, 0, s, sp, p.binary, 0, p.encoding) {
		return false
	}
	if p.prefix != "" {
		return strings.HasPrefix(s[sp:], p.prefix)
	}
	return !p.hasFirst || sp < len(s) && p.firstOK(s[sp])
}

func (p *Pattern) findAt(s string, pos, origin int, deadline time.Time) ([]int, error) {
	return p.findPoll(s, pos, origin, matchPoll{deadline: deadline})
}

func (p *Pattern) findPoll(s string, pos, origin int, poll matchPoll) ([]int, error) {
	var scratch [maxCaptures*2 + 2]int
	ok, err := p.execRange(s, pos, origin, len(s), poll, scratch[:])
	if err != nil || !ok {
		return nil, err
	}
	return append([]int(nil), scratch[:2*len(p.names)]...), nil
}

// execRange runs the match; the engines poll the deadline as they step
// (matchPoll), so a match reads the clock only when it runs long.
func (p *Pattern) execRange(s string, pos, origin, limit int, poll matchPoll, out []int) (bool, error) {
	if pos < 0 || pos > limit || p.anchor == anchorBOT && pos != 0 {
		return false, nil
	}
	if p.whole != nil {
		if !p.matchWhole(s) {
			return false, nil
		}
		out[0], out[1] = 0, len(s)
		return true, nil
	}
	if p.literal {
		for i := strings.Index(s[pos:], p.prefix); i >= 0; i = strings.Index(s[pos:], p.prefix) {
			at := pos + i
			if at > limit {
				break
			}
			if p.binary || !interiorEncoded(s, at, p.encoding) {
				out[0], out[1] = at, at+len(p.prefix)
				return true, nil
			}
			pos = at + 1
		}
		return false, nil
	}
	// what a glance at the whole rest may rule out; not worth it for one position
	if pos < limit && p.required != "" && !strings.Contains(s[pos:], p.required) {
		return false, nil
	}
	if pos < limit && p.hasLast && !p.endCanMatch(s, pos) {
		return false, nil
	}
	if p.anchor == anchorBOT {
		limit = 0
	}
	space := matchPool.Get().(*matchSpace)
	defer matchPool.Put(space)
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
		ok, err := p.execRange(s, pos, pos, limit, matchPoll{deadline: deadline}, capture[:])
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
