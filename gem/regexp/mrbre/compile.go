// Port of: mrbgems/mruby-regexp/src/re_compile.c and include/re_internal.h.
// See mruby's LICENSE.

package mrbre

import "strings"

type opcode uint8

const (
	reChar opcode = iota
	reByte
	reAny
	reAnyNL
	reClass
	reNClass
	reMatch
	reJmp
	reSplit
	reSplitNG
	reSave
	reBOL
	reEOL
	reBOT
	reEOT
	reEOTNL
	reWBound
	reNWBound
	reBackref
	reCond
	reLookahead
	reNegLookahead
	reLookbehind
	reNegLookbehind
	reLBWidth
	reAtomic
	reAtomicEnd
	reLookEnd
	reCall
	reReturn
	reAbsentStart
	reAbsent
	reAbsentEnd
	reGPos
	reGrapheme
	reBackrefLevel
)

const (
	flagIgnoreCase = 1
	flagDotAll     = 4
	flagExtended   = 8
	flagNoEncoding = 32
	flagASCIIRange = 1 << 8
	flagFullRange  = 1 << 9
	flagRangeMask  = flagASCIIRange | flagFullRange

	maxCodeLen    = 0xffffff
	maxRepeat     = 32768
	maxCaptures   = 32
	maxClasses    = 65535
	maxParseDepth = 4096
	keepPending   = 0xffff
	jmpBranch     = 1
)

type inst struct {
	op     opcode
	a      uint8
	offset uint32
}

type compiler struct {
	source       string
	original     string
	pos          int
	flags        uint32
	origFlags    uint32
	code         []inst
	cuts         uint16
	altCount     uint32
	altFrom      uint32
	altTo        uint32
	backtrack    bool
	classes      []charClass
	literalIDs   map[uint32]uint32
	levels       []level
	names        []string
	pending      []pendingCall
	numGroups    int
	maxBackref   int
	atomStart    uint32
	binary       bool
	rubyOptions  bool
	encoding     CharacterEncoding
	synthetic    bool
	dontCapture  bool
	hasKeep      bool
	hasBackref   bool
	hasCall      bool
	nestedRepeat bool
	usesProperty bool
	nestedRefs   []nestedRef
	nestedGroups uint32
}

type compileError string

func (e compileError) Error() string { return string(e) }

func (c *compiler) fail(msg string) {
	var suffix strings.Builder
	if c.origFlags&flagDotAll != 0 {
		suffix.WriteByte('m')
	}
	if c.origFlags&flagIgnoreCase != 0 {
		suffix.WriteByte('i')
	}
	if c.origFlags&flagExtended != 0 {
		suffix.WriteByte('x')
	}
	panic(compileError(msg + ": /" + c.original + "/" + suffix.String()))
}

func (c *compiler) emit(op opcode, a uint8, offset uint32) uint32 {
	if len(c.code) == maxCodeLen {
		c.fail("regexp too large")
	}
	pos := uint32(len(c.code))
	c.code = append(c.code, inst{op: op, a: a, offset: offset})
	return pos
}

func (c *compiler) patch(pos, offset uint32) {
	c.code[pos].offset = offset
}

func holdsCodeIndex(op opcode) bool {
	switch op {
	case reJmp, reSplit, reSplitNG, reLookahead, reNegLookahead,
		reLookbehind, reNegLookbehind, reAbsent, reCond:
		return true
	}
	// A call holds the pending-reference index until resolveCalls.
	return false
}

func (c *compiler) insertInsts(pos, count uint32) {
	// The alternation record contains indices into the unshifted code.
	c.altCount = 0
	for range count {
		c.emit(reJmp, 0, 0)
	}

	copy(c.code[pos+count:], c.code[pos:uint32(len(c.code))-count])
	for i := pos; i < pos+count; i++ {
		c.code[i] = inst{op: reJmp}
	}
	for i := range c.code {
		pc := uint32(i)
		if pos <= pc && pc < pos+count {
			continue
		}
		in := &c.code[i]
		// A target at pos moves with the original instruction only when
		// the jump comes from code that moved too.
		if holdsCodeIndex(in.op) && (in.offset > pos || in.offset == pos && pc >= pos+count) {
			in.offset += count
		}
	}
}

func (c *compiler) insertInst(pos uint32, op opcode, a uint8, offset uint32) {
	c.insertInsts(pos, 1)
	c.code[pos] = inst{op: op, a: a, offset: offset}
}

func (c *compiler) emitAtomCopy(start, size uint32) {
	delta := uint32(len(c.code)) - start
	for i := start; i < start+size; i++ {
		in := c.code[i]
		if holdsCodeIndex(in.op) && start <= in.offset && in.offset <= start+size {
			in.offset += delta
		}
		c.emit(in.op, in.a, in.offset)
	}
}

func (c *compiler) closeAlternation(start, branches uint32) {
	if branches == 0 {
		return
	}
	c.insertInsts(start, branches)
	first := start + branches
	end := uint32(len(c.code))
	k := uint32(0)
	for pc := first; pc < end; pc++ {
		in := &c.code[pc]
		if in.op != reJmp || in.a != jmpBranch {
			continue
		}
		in.a = 0
		in.offset = end
		k++
		c.code[first-k] = inst{op: reSplit, offset: pc + 1}
	}
	c.altCount = branches + 1
	c.altFrom = start
	c.altTo = end
}

func (c *compiler) peek() int {
	if c.pos == len(c.source) {
		return -1
	}
	return int(c.source[c.pos])
}

func (c *compiler) nextChar() int {
	ch := c.peek()
	if ch >= 0 {
		c.pos++
	}
	return ch
}

func (c *compiler) take(ch int) bool {
	if c.peek() != ch {
		return false
	}
	c.pos++
	return true
}

func extendedSpace(ch int) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\f'
}

func (c *compiler) skipExtendedSpace() {
	if c.flags&flagExtended != 0 {
		for extendedSpace(c.peek()) {
			c.pos++
		}
	}
}

func (c *compiler) parseInlineFlags() uint32 {
	var on, off uint32
	mode := c.flags & flagRangeMask
	negate := false
	for {
		var bit uint32
		switch c.peek() {
		case 'i':
			bit = flagIgnoreCase
		case 'm':
			bit = flagDotAll
		case 'x':
			bit = flagExtended
		case 'a', 'd', 'u':
			if !c.rubyOptions || negate {
				c.fail("undefined group option")
			}
			switch c.nextChar() {
			case 'a':
				mode = flagASCIIRange
			case 'd':
				mode = 0
			case 'u':
				mode = flagFullRange
			}
			continue
		case '-':
			negate = true
			c.pos++
			continue
		default:
			return ((c.flags | on) &^ (off | flagRangeMask)) | mode
		}
		if negate {
			off |= bit
		} else {
			on |= bit
		}
		c.pos++
	}
}
