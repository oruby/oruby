// Port of: mrbgems/mruby-regexp/src/re_compile.c (atoms).
// See mruby's LICENSE.

package mrbre

import (
	"strings"
	"unicode/utf8"
)

func (c *compiler) compileAtom() {
	switch ch := c.nextChar(); ch {
	case '[':
		c.compileCharclass()
	case '.':
		op := reAny
		if c.flags&flagDotAll != 0 {
			op = reAnyNL
		}
		c.emit(op, 0, 0)
	case '^':
		c.emit(reBOL, 0, 0)
	case '$':
		c.emit(reEOL, 0, 0)
	case '\\':
		c.compileEscape()
	case '{':
		if _, _, _, ok := c.parseQuantifier(); ok {
			c.fail("target of repeat operator is not specified")
		}
		c.emit(reChar, '{', 0)
	case '*', '+', '?':
		c.fail("target of repeat operator is not specified")
	default:
		c.emitSourceChar(byte(ch))
	}
}

func (c *compiler) compileEscape() {
	ch := c.peek()
	if '1' <= ch && ch <= '9' {
		n, end := 0, c.pos
		for ; end < len(c.source) && digit(c.source[end]); end++ {
			if n <= 0xffff {
				n = n*10 + int(c.source[end]-'0')
			}
		}
		if n <= 9 || n <= c.numGroups {
			c.pos = end
			c.emitBackref(c.absoluteBackref(n), 0)
			return
		}
	}
	switch ch {
	case 'd', 'D', 'w', 'W', 's', 'S', 'h', 'H':
		c.pos++
		var cc charClass
		c.addShorthand(&cc, &cc, ch)
		c.emit(reClass, 0, c.addClass(cc))
		return
	case 'A', 'z', 'Z', 'b', 'B', 'G':
		c.pos++
		var op opcode
		var mode uint8
		switch ch {
		case 'A':
			op = reBOT
		case 'z':
			op = reEOT
		case 'Z':
			op = reEOTNL
		case 'b':
			op, mode = reWBound, c.boundaryMode()
		case 'B':
			op, mode = reNWBound, c.boundaryMode()
		case 'G':
			op = reGPos
			c.backtrack = true
		}
		c.emit(op, mode, 0)
		return
	case 'K':
		if c.inside(levelLookahead) || c.inside(levelLookbehind) || c.inside(levelAbsent) {
			c.fail(`\K inside a look-around or an absent operator is not supported`)
		}
		c.pos++
		c.emit(reSave, 0, keepPending)
		c.hasKeep = true
		return
	case 'k', 'g':
		if c.pos+1 < len(c.source) && (c.source[c.pos+1] == '<' || c.source[c.pos+1] == '\'') {
			c.pos++
			if ch == 'g' {
				c.emitCall()
			} else {
				group, set, ref := c.parseGroupRef()
				if ref == nil {
					c.emitBackref(group, set)
				} else {
					c.emitNestedBackref(group, set, *ref)
				}
			}
			return
		}
	case 'p', 'P':
		if c.pos+1 < len(c.source) && c.source[c.pos+1] == '{' {
			var cc, ascii charClass
			neg := c.classAddProperty(&cc, &ascii, true)
			cross := cc
			c.classUnion(&cc, &ascii)
			c.finishCharclass(cc, cross, neg)
			return
		}
	case 'X':
		if !c.rubyOptions {
			c.fail(`\X is not supported`)
		}
		if c.inside(levelLookbehind) {
			c.fail("invalid pattern in look-behind")
		}
		c.pos++
		c.emit(reGrapheme, 0, 0)
		c.backtrack = true
		return
	case 'R':
		if c.inside(levelLookbehind) {
			c.fail("invalid pattern in look-behind")
		}
		c.pos++
		source, pos, synthetic := c.source, c.pos, c.synthetic
		c.source, c.pos, c.synthetic = `(?>\r\n|[\n\v\f\r\u0085\u2028\u2029])`, 0, true
		if c.binary || c.encoding != CharacterUTF8 {
			c.source = `(?>\r\n|[\n\v\f\r])`
		}
		c.compileLevels()
		c.source, c.pos, c.synthetic = source, pos, synthetic
		return
	case 'u':
		c.pos++
		cp, more := c.unicodeEscape()
		for more {
			next, ok := c.unicodeEscapeNext()
			if !ok {
				break
			}
			c.emitCodepoint(cp)
			c.atomStart = uint32(len(c.code))
			cp = next
		}
		c.emitCodepoint(cp)
		return
	}
	if ch >= 0xc0 {
		c.pos++
		c.emitSourceChar(byte(ch))
		return
	}
	v := c.parseEscape()
	if v >= 128 {
		c.emitEscapedByte(byte(v))
	} else {
		c.emitCodepoint(uint32(v))
	}
}

func (c *compiler) emitSourceChar(ch byte) {
	if ch < 128 {
		c.emitCodepoint(uint32(ch))
		return
	}
	if !c.binary {
		r, width := utf8.DecodeRuneInString(c.source[c.pos-1:])
		if width > 1 {
			c.pos += width - 1
			c.emitCodepoint(uint32(r))
			return
		}
	}
	c.emit(reByte, ch, 0)
}

func (c *compiler) emitEscapedByte(ch byte) {
	width := 1
	if !c.binary {
		switch {
		case 0xc2 <= ch && ch <= 0xdf:
			width = 2
		case 0xe0 <= ch && ch <= 0xef:
			width = 3
		case 0xf0 <= ch && ch <= 0xf4:
			width = 4
		}
	}
	if width > 1 {
		save := c.pos
		buf := [4]byte{ch}
		n := 1
		for n < width && c.take('\\') {
			esc := c.peek()
			if esc != 'x' && !(esc >= '0' && esc <= '7') {
				break
			}
			b := c.parseEscape()
			if b < 0x80 || b > 0xbf {
				break
			}
			buf[n] = byte(b)
			n++
		}
		if n == width {
			r, size := utf8.DecodeRune(buf[:n])
			if size == n {
				c.emitCodepoint(uint32(r))
				return
			}
		}
		c.pos = save
	}
	c.emit(reByte, ch, 0)
}

func (c *compiler) emitCodepoint(cp uint32) {
	if c.flags&flagIgnoreCase != 0 {
		var buf [4]uint32
		others := buf[:0]
		if c.encoding.japanese() {
			others = japaneseCaseUnfold(cp, c.encoding, others)
		} else {
			others = caseUnfold(cp, others)
		}
		if len(others) > 0 {
			if c.literalIDs == nil {
				c.literalIDs = make(map[uint32]uint32)
			}
			id, ok := c.literalIDs[cp]
			if !ok {
				var cc charClass
				cc.addMember(cp, 0)
				for _, other := range others {
					cc.addMember(other, 0)
				}
				id = c.addClass(cc)
				c.literalIDs[cp] = id
			}
			c.emit(reClass, 0, id)
			return
		}
	}
	if cp < 128 {
		c.emit(reChar, byte(cp), 0)
		return
	}
	if c.encoding.japanese() {
		if cp >= 0x100000 {
			c.emit(reChar, 0x8f, 0)
			c.emit(reChar, byte(cp>>8), 0)
			c.emit(reChar, byte(cp), 0)
			return
		}
		if cp >= 0xf0000 {
			code := cp - 0xf0000
			if code > 0xff {
				c.emit(reChar, byte(code>>8), 0)
			}
			c.emit(reChar, byte(code), 0)
			return
		}
	}
	var buf [4]byte
	n := utf8.EncodeRune(buf[:], rune(cp))
	for _, b := range buf[:n] {
		c.emit(reChar, b, 0)
	}
}

// Pattern is an immutable compiled regexp safe for concurrent searches.
type Pattern struct {
	code                        []inst
	classes                     []charClass
	names                       []string
	binary                      bool
	encoding                    CharacterEncoding
	nestedRepeat                bool
	usesProperty                bool
	nestedRefs                  []nestedRef
	nestedGroups                uint32
	backtrack                   bool
	keepSlot                    int
	prefix, required            string
	firstSet                    [32]byte
	firstBytes                  [3]byte
	firstCount                  int
	hasFirst, literal           bool
	anchor, endAnchor, endReach int
	loopDepth                   uint32
	// lastSets[k] holds the bytes a match can have k bytes before its end,
	// for a pattern whose every match ends at an end anchor (hasLast, with
	// nLast such sets; see computeLastSets)
	lastSets [4][32]byte
	nLast    int
	hasLast  bool
	// lastWide: bit k is set when the character k bytes back can be wider
	// than a byte; a byte from 0x80 up there ends the check
	lastWide uint8
	// whole is the class of \A[class]*\z or \A[class]+\z, nil for any other
	// pattern; wholeMin is 0 or 1, the characters it needs (computeWhole)
	whole    *charClass
	wholeMin int
}

func (p *Pattern) NestedRepeat() bool { return p.nestedRepeat }

func (p *Pattern) UsesProperty() bool { return p.usesProperty }

func (p *Pattern) NumSubexp() int { return len(p.names) - 1 }

func (p *Pattern) SubexpNames() []string { return append([]string(nil), p.names...) }

// Compile takes the Regexp options used by ORuby. Errors carry the same
// diagnostic and source as mruby's compiler.
func Compile(source string, options int) (*Pattern, error) {
	return compile(source, options, CharacterUTF8, false)
}

// CompileRuby enables MRI syntax extensions and the selected character
// encoding. The Ruby adapter converts Japanese input to a reversible UTF-8
// representation before compilation and matching.
func CompileRuby(source string, options int, encoding CharacterEncoding) (*Pattern, error) {
	if options&flagNoEncoding != 0 {
		encoding = CharacterBinary
	}
	return compile(source, options, encoding, true)
}

func compile(source string, options int, encoding CharacterEncoding, rubyOptions bool) (_ *Pattern, err error) {
	defer func() {
		if failure := recover(); failure != nil {
			ce, ok := failure.(compileError)
			if !ok {
				panic(failure)
			}
			err = ce
		}
	}()
	flags := uint32(options) & 1
	if options&2 != 0 {
		flags |= flagExtended
	}
	if options&4 != 0 {
		flags |= flagDotAll
	}
	c := compiler{
		original: source, source: preprocessPattern(source, flags&flagExtended != 0, rubyOptions),
		flags: flags, origFlags: flags, binary: options&flagNoEncoding != 0 || encoding == CharacterBinary,
		names: []string{""}, encoding: encoding, rubyOptions: rubyOptions,
	}
	c.dontCapture = strings.Contains(c.source, "(?") && hasNamedGroup(c.source)
	c.emit(reSave, 0, 0)
	c.compileLevels()
	if c.pos < len(c.source) {
		c.fail("unmatched close parenthesis")
	}
	if c.maxBackref > c.numGroups {
		c.fail("invalid backref number/name")
	}
	keepSlot := 0
	if c.hasKeep {
		if c.hasCall {
			c.fail(`\K in a pattern that calls a group (\g) is not supported`)
		}
		keepSlot = len(c.names) * 2
		for i := range c.code {
			in := &c.code[i]
			if in.op == reSave && in.offset == keepPending {
				in.offset = uint32(keepSlot)
			}
		}
	}
	c.emit(reSave, 0, 1)
	c.emit(reMatch, 0, 0)
	if c.hasCall {
		c.resolveCalls()
	}
	pattern := &Pattern{
		code: c.code, classes: c.classes, names: c.names, binary: c.binary,
		backtrack: c.backtrack || c.hasBackref, keepSlot: keepSlot,
		encoding: c.encoding, nestedRepeat: c.nestedRepeat, usesProperty: c.usesProperty, nestedRefs: c.nestedRefs, nestedGroups: c.nestedGroups,
	}
	pattern.analyze()
	return pattern, nil
}
