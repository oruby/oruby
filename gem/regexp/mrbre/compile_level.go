// Port of: mrbgems/mruby-regexp/src/re_compile.c (group levels).
// See mruby's LICENSE.

package mrbre

const (
	levelPattern = iota
	levelGroup
	levelLookahead
	levelLookbehind
	levelAtomic
	levelAbsent
	levelOption
	levelToggle
	levelCond
)

const (
	lookNegated = 1
	lookLanding = 2
)

type level struct {
	kind                                 int
	state                                bool
	num, flags, head, aux                uint32
	begin, atomStart, altStart, branches uint32
}

func (c *compiler) openLevel(kind int, begin, outer uint32) *level {
	if len(c.levels) >= maxParseDepth {
		c.fail("parse depth limit over")
	}
	c.levels = append(c.levels, level{
		kind: kind, flags: c.flags, begin: begin, atomStart: outer,
		altStart: uint32(len(c.code)),
	})
	return &c.levels[len(c.levels)-1]
}

func (c *compiler) compileLevels() {
	c.openLevel(levelPattern, uint32(len(c.code)), c.atomStart)
	for {
		c.skipExtendedSpace()
		ch := c.peek()
		lv := &c.levels[len(c.levels)-1]
		if ch == '|' {
			c.pos++
			if lv.kind == levelCond {
				if lv.state {
					c.fail("invalid conditional pattern")
				}
				lv.aux = c.emit(reJmp, 0, 0)
				c.patch(lv.head, uint32(len(c.code)))
				lv.state = true
			} else {
				c.emit(reJmp, jmpBranch, 0)
				lv.branches++
			}
			continue
		}
		if ch < 0 || ch == ')' {
			closed := *lv
			c.closeLevel(closed)
			if closed.kind == levelPattern {
				return
			}
			c.compileQuantifiers(closed.begin, closed.begin)
			c.atomStart = closed.atomStart
			continue
		}
		begin, outer := uint32(len(c.code)), c.atomStart
		c.atomStart = begin
		if ch == '(' {
			c.pos++
			c.openGroup(begin, outer)
			continue
		}
		c.compileAtom()
		c.compileQuantifiers(begin, c.atomStart)
		c.atomStart = outer
	}
}

func (c *compiler) openGroup(begin, outer uint32) {
	capturing := true
	var name string
	if c.take('?') {
		switch ch := c.nextChar(); ch {
		case ':':
			capturing = false
		case '<':
			if c.peek() != '=' && c.peek() != '!' {
				if c.peek() < 0 {
					c.fail("end pattern with unmatched parenthesis")
				}
				name = c.readGroupName('>')
				c.validateGroupName(name)
				break
			}
			neg := c.nextChar() == '!'
			op := reLookbehind
			if neg {
				op = reNegLookbehind
			}
			head := c.emit(op, 0, 0)
			c.altCount = 0
			lv := c.openLevel(levelLookbehind, begin, outer)
			lv.state, lv.num, lv.head, lv.aux = neg, c.nextCut(), head, head+1
			return
		case '\'':
			name = c.readGroupName('\'')
			c.validateGroupName(name)
		case '=', '!':
			op := reLookahead
			if ch == '!' {
				op = reNegLookahead
			}
			head := c.emit(op, 0, 0)
			lv := c.openLevel(levelLookahead, begin, outer)
			lv.state, lv.num, lv.head = ch == '!', c.nextCut(), head
			return
		case '>':
			cut := c.nextCut()
			c.emit(reAtomic, 0, cut)
			c.openLevel(levelAtomic, begin, outer).num = cut
			return
		case '~':
			c.emit(reAbsentStart, 0, 0)
			head := c.emit(reAbsent, 0, 0)
			c.openLevel(levelAbsent, begin, outer).head = head
			return
		case '(':
			group := c.parseCondition()
			head := c.emit(reCond, uint8(group), 0)
			c.openLevel(levelCond, begin, outer).head = head
			return
		case 'i', 'm', 'x', '-', 'a', 'd', 'u':
			if !c.rubyOptions && (ch == 'a' || ch == 'd' || ch == 'u') {
				c.fail("undefined group option")
			}
			c.pos--
			flags := c.parseInlineFlags()
			switch c.nextChar() {
			case ':':
				c.openLevel(levelOption, begin, outer)
			case ')':
				c.openLevel(levelToggle, begin, outer)
			case -1:
				c.fail("end pattern in group")
			default:
				c.fail("undefined group option")
			}
			c.flags = flags
			return
		case '#', -1:
			c.fail("end pattern in group")
		default:
			c.fail("undefined group option")
		}
	}
	if capturing && c.numGroups < 0xffff {
		c.numGroups++
	}
	lvGroup := uint32(0)
	if capturing && (!c.dontCapture || name != "") {
		if len(c.names) >= maxCaptures {
			c.fail("too many capture groups are specified")
		}
		lvGroup = uint32(len(c.names))
		c.names = append(c.names, name)
		c.emit(reSave, 0, lvGroup*2)
	}
	c.openLevel(levelGroup, begin, outer).num = lvGroup
}

func (c *compiler) closeLevel(lv level) {
	if lv.kind != levelCond {
		c.closeAlternation(lv.altStart, lv.branches)
	}
	switch lv.kind {
	case levelGroup:
		c.closeParen()
		if lv.num != 0 {
			c.emit(reSave, 0, lv.num*2+1)
		}
	case levelLookahead, levelLookbehind:
		var a uint8
		if lv.state {
			a = lookNegated
		}
		c.emit(reLookEnd, a, lv.num)
		if lv.kind == levelLookbehind {
			deferred := false
			for _, in := range c.code[lv.aux:] {
				if in.op == reCall {
					deferred = true
				}
				if in.op == reSave && lv.state {
					c.fail("invalid pattern in look-behind")
				}
			}
			if deferred {
				c.insertInst(lv.aux, reLBWidth, 0, 0)
			} else {
				c.addLookbehindWidths(lv.head, lv.aux, uint32(len(c.code)))
			}
		}
		c.patch(lv.head, uint32(len(c.code)))
		c.closeParen()
		c.backtrack = true
	case levelAtomic:
		c.emit(reAtomicEnd, 0, lv.num)
		c.closeParen()
		c.backtrack = true
	case levelAbsent:
		c.emit(reAbsentEnd, 0, 0)
		c.closeParen()
		c.patch(lv.head, uint32(len(c.code)))
		c.backtrack = true
	case levelOption:
		c.closeParen()
	case levelCond:
		target := lv.head
		if lv.state {
			target = lv.aux
		}
		c.patch(target, uint32(len(c.code)))
		c.closeParen()
		c.backtrack = true
	}
	c.flags = lv.flags
	c.levels = c.levels[:len(c.levels)-1]
}

func (c *compiler) closeParen() {
	if !c.take(')') {
		c.fail("end pattern with unmatched parenthesis")
	}
}

func (c *compiler) inside(kind int) bool {
	for _, lv := range c.levels {
		if lv.kind == kind {
			return true
		}
	}
	return false
}
