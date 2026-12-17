// Port of: mrbgems/mruby-regexp/src/re_compile.c (class operands).
// See mruby's LICENSE.

package mrbre

import (
	"strings"
	"unicode/utf8"
)

type classLevel struct {
	class, operand, ascii, cross charClass
	first, negated, intersecting bool
}

const (
	classEnd = iota
	classMore
	classNest
)

func (c *compiler) addClass(cc charClass) uint32 {
	if len(c.classes) >= maxClasses {
		c.fail("too many character classes")
	}
	id := uint32(len(c.classes))
	c.classes = append(c.classes, cc)
	return id
}

func (c *compiler) finishCharclass(cc, cross charClass, negated bool) {
	if c.flags&flagIgnoreCase != 0 {
		if c.encoding.japanese() {
			cc.closeJapaneseFolding(cross, c.encoding)
		} else {
			cc.closeFolding(cross)
		}
	}
	op := reClass
	if negated {
		op = reNClass
	}
	c.emit(op, 0, c.addClass(cc))
}

func (c *compiler) compileCharclass() {
	negated := c.take('^')
	cc, cross := c.parseClassLevels()
	c.finishCharclass(cc, cross, negated)
}

func (c *compiler) parseClassLevels() (charClass, charClass) {
	levels := []classLevel{{first: true}}
	for {
		i := len(levels) - 1
		lv := &levels[i]
		ended := c.parseClassOperand(lv)
		if ended == classNest {
			if len(levels)+len(c.levels) > maxParseDepth {
				c.fail("parse depth limit over")
			}
			c.pos++
			levels = append(levels, classLevel{first: true, negated: c.take('^')})
			continue
		}
		for j := range lv.operand.bitmap {
			b := lv.operand.bitmap[j]
			if lv.intersecting {
				lv.cross.bitmap[j] &= b
			} else {
				lv.cross.bitmap[j] = b
			}
			lv.operand.bitmap[j] = b | lv.ascii.bitmap[j]
		}
		lv.operand.utf8Any = lv.operand.utf8Any || lv.ascii.utf8Any
		if lv.intersecting {
			c.classIntersect(&lv.class, &lv.operand)
		} else {
			lv.class = lv.operand
		}
		if ended == classMore {
			lv.intersecting = true
			lv.operand, lv.ascii = charClass{}, charClass{}
			continue
		}
		if i == 0 {
			return lv.class, lv.cross
		}
		outer := &levels[i-1]
		if lv.negated {
			c.classComplement(&lv.class)
		} else {
			for j := range lv.class.bitmap {
				outer.ascii.bitmap[j] |= lv.class.bitmap[j] &^ lv.cross.bitmap[j]
				lv.class.bitmap[j] &= lv.cross.bitmap[j]
			}
		}
		c.classUnion(&outer.operand, &lv.class)
		levels = levels[:i]
		if c.take('-') {
			outer.operand.setBit('-')
		}
	}
}

func atShorthand(s string) bool {
	return len(s) >= 2 && s[0] == '\\' && strings.IndexByte("dDwWsShH", s[1]) >= 0
}

func (c *compiler) rejectSetAsRangeStart() {
	if c.pos+1 < len(c.source) && c.source[c.pos] == '-' && c.source[c.pos+1] != ']' {
		c.fail("unmatched range specifier in char-class")
	}
}

func (c *compiler) parseClassOperand(lv *classLevel) int {
	cc := &lv.operand
	for c.peek() != ']' || lv.first {
		if c.peek() < 0 {
			c.fail("premature end of char-class")
		}
		lv.first = false
		tail := c.source[c.pos:]
		if strings.HasPrefix(tail, "&&") {
			c.pos += 2
			return classMore
		}
		if len(tail) > 1 && tail[0] == '[' {
			switch tail[1] {
			case '.':
				c.fail("POSIX collating element is not supported")
			case '=':
				c.fail("POSIX equivalence class is not supported")
			case ':':
				c.pos += 2
				neg := c.take('^')
				name := c.pos
				for c.peek() >= 0 && c.peek() != ':' && c.peek() != ']' {
					c.pos++
				}
				if !strings.HasPrefix(c.source[c.pos:], ":]") {
					c.fail("premature end of char-class")
				}
				if !c.classAddPosix(cc, &lv.ascii, c.source[name:c.pos], neg, "", true) {
					c.fail("invalid POSIX bracket type")
				}
				c.pos += 2
				c.rejectSetAsRangeStart()
				continue
			default:
				return classNest
			}
		}
		if atProperty(tail) {
			c.pos++
			c.classAddProperty(cc, &lv.ascii, false)
			c.rejectSetAsRangeStart()
			continue
		}
		if atShorthand(tail) {
			c.addShorthand(cc, &lv.ascii, int(tail[1]))
			c.pos += 2
			c.rejectSetAsRangeStart()
			continue
		}
		lo, loTag := c.readClassAtom(cc, false)
		tail = c.source[c.pos:]
		if len(tail) >= 2 && tail[0] == '-' && tail[1] != ']' && !strings.HasPrefix(tail[1:], "&&") {
			c.pos++
			tail = tail[1:]
			if atShorthand(tail) || atProperty(tail) ||
				len(tail) > 1 && tail[0] == '[' && strings.IndexByte(":.=", tail[1]) < 0 {
				c.fail("char-class value at end of range")
			}
			hi, hiTag := c.readClassAtom(cc, true)
			if lo >= 128 && hi >= 128 && loTag != hiTag {
				c.fail("character class range mixes a byte and a character")
			}
			if lo > hi {
				c.fail("empty range in char class")
			}
			for ; lo <= hi && lo < 128; lo++ {
				cc.setBit(lo)
			}
			if lo <= hi {
				cc.addRange(lo|hiTag, hi|hiTag)
			}
		} else {
			cc.addMember(lo, loTag)
		}
	}
	c.pos++
	return classEnd
}

func (cc *charClass) addMember(cp, tag uint32) {
	if cp < 128 {
		cc.setBit(cp)
	} else {
		cc.addRange(cp|tag, cp|tag)
	}
}

func (c *compiler) readClassAtom(cc *charClass, closesRange bool) (uint32, uint32) {
	if c.take('\\') {
		if c.take('u') {
			cp, more := c.unicodeEscape()
			for more {
				next, ok := c.unicodeEscapeNext()
				if !ok {
					break
				}
				if closesRange {
					cc.addMember(next, 0)
				} else {
					cc.addMember(cp, 0)
					cp = next
				}
			}
			return cp, 0
		}
		if c.peek() < 0xc0 {
			esc := uint32(c.parseEscape())
			if esc >= 128 {
				return esc, classByte
			}
			return esc, 0
		}
	}
	ch := c.source[c.pos]
	if ch < 128 {
		c.pos++
		return uint32(ch), 0
	}
	r, width := utf8.DecodeRuneInString(c.source[c.pos:])
	c.pos += width
	if width == 1 {
		return uint32(ch), classByte
	}
	return uint32(r), 0
}
