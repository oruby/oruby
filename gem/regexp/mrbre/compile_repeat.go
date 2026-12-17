// Port of: mrbgems/mruby-regexp/src/re_compile.c (quantifiers).
// See mruby's LICENSE.

package mrbre

func (c *compiler) repeatCount() (n int, digits bool) {
	for ch := c.peek(); '0' <= ch && ch <= '9'; ch = c.peek() {
		n = n*10 + c.nextChar() - '0'
		digits = true
		if n > maxRepeat {
			c.fail("too big number for repeat range")
		}
	}
	return
}

func (c *compiler) parseQuantifier() (lo, hi int, ranged, ok bool) {
	save := c.pos
	var hasLo, hasHi bool
	lo, hasLo = c.repeatCount()
	hi = lo
	if c.take(',') {
		ranged = true
		hi, hasHi = c.repeatCount()
		if !hasHi {
			hi = -1
		}
	}
	if !(hasLo || hasHi) || !c.take('}') {
		c.pos = save
		return 0, 0, false, false
	}
	if hi >= 0 && hi < lo {
		c.fail("upper is smaller than lower in repeat range")
	}
	return lo, hi, ranged, true
}

func (c *compiler) skipQuantifiers() {
	for {
		c.skipExtendedSpace()
		switch c.peek() {
		case '*', '+', '?':
			c.pos++
		case '{':
			save := c.pos
			c.pos++
			if _, _, _, ok := c.parseQuantifier(); !ok {
				c.pos = save
				return
			}
		default:
			return
		}
		c.take('?')
	}
}

func idempotentAssertion(code []inst, start, end uint32) bool {
	if end == start+1 {
		switch code[start].op {
		case reBOL, reEOL, reBOT, reEOT, reEOTNL, reGPos, reWBound, reNWBound:
			return true
		}
		return false
	}
	switch code[start].op {
	case reLookahead, reNegLookahead, reLookbehind, reNegLookbehind:
		if code[start].offset != end {
			return false
		}
	default:
		return false
	}
	for _, in := range code[start+1 : end] {
		if in.op == reSave || in.op == reCall {
			return false
		}
	}
	return true
}

func (c *compiler) nextCut() uint32 {
	if c.cuts == 0xffff {
		c.fail("too many atomic groups and lookarounds")
	}
	c.cuts++
	return uint32(c.cuts)
}

func (c *compiler) compileQuantifiers(begin, start uint32) {
	if uint32(len(c.code)) == begin {
		c.skipQuantifiers()
		return
	}
	assertion := idempotentAssertion(c.code, start, uint32(len(c.code)))
	greedyRep := false
	for {
		c.skipExtendedSpace()
		ch := c.peek()
		if greedyRep && ch == '+' {
			c.pos++
			cut := c.nextCut()
			c.insertInst(begin, reAtomic, 0, cut)
			c.emit(reAtomicEnd, 0, cut)
			c.backtrack = true
			greedyRep = false
			start = begin
			continue
		}
		switch ch {
		case '*', '+', '?':
			c.pos++
			lazy := c.take('?')
			if assertion {
				if ch != '+' {
					c.code = c.code[:start]
					c.altCount = 0
					c.skipQuantifiers()
					return
				}
				if !lazy {
					c.take('+')
				}
				greedyRep = false
				start = begin
				continue
			}
			op := reSplit
			if lazy {
				op = reSplitNG
				c.backtrack = true
			}
			if ch == '+' {
				if lazy {
					c.emit(reSplit, 0, start)
				} else {
					c.emit(reSplitNG, 0, start)
				}
			} else {
				c.insertInst(start, op, 0, 0)
				if ch == '*' {
					c.emit(reJmp, 0, start)
				}
				c.patch(start, uint32(len(c.code)))
			}
			greedyRep = !lazy
		case '{':
			save := c.pos
			c.pos++
			lo, hi, ranged, ok := c.parseQuantifier()
			if !ok {
				c.pos = save
				return
			}
			lazy := ranged && c.take('?')
			if c.rubyOptions && c.peek() == '+' {
				c.nestedRepeat = true
			}
			if assertion {
				if lo == 0 {
					c.code = c.code[:start]
					c.altCount = 0
					c.skipQuantifiers()
					return
				}
			} else {
				op := reSplit
				if lazy {
					op = reSplitNG
					c.backtrack = true
				}
				c.emitRepeat(start, lo, hi, op)
			}
			greedyRep = false
			if uint32(len(c.code)) == begin {
				c.skipQuantifiers()
				return
			}
		default:
			return
		}
		start = begin
	}
}

func (c *compiler) emitRepeat(start uint32, lo, hi int, split opcode) {
	if hi == 0 {
		for _, in := range c.code[start:] {
			if in.op == reSave {
				// The inline occurrence vanishes but a call may still
				// enter this capture's body.
				c.insertInst(start, reJmp, 0, 0)
				c.patch(start, uint32(len(c.code)))
				return
			}
		}
		c.code = c.code[:start]
		c.altCount = 0
		return
	}
	wrapOptional := lo == 0
	lo = max(1, lo)
	size := uint32(len(c.code)) - start
	for i := 1; i < lo; i++ {
		c.emitAtomCopy(start, size)
	}
	if hi < 0 {
		loop := c.emit(split, 0, 0)
		c.emitAtomCopy(start, size)
		c.emit(reJmp, 0, loop)
		c.patch(loop, uint32(len(c.code)))
	} else {
		// the optional copies nest, x(x(x)?)?, not x?x?x?: each SPLIT leaves
		// for the end of the copies (oruby's patch of re_compile.c,
		// regexp_compiler). The same strings match, but a failing match no
		// longer backtracks through every subset of the copies.
		splits := make([]uint32, 0, hi-lo)
		for i := lo; i < hi; i++ {
			splits = append(splits, c.emit(split, 0, 0))
			c.emitAtomCopy(start, size)
		}
		for _, optional := range splits {
			c.patch(optional, uint32(len(c.code)))
		}
	}
	if wrapOptional {
		c.insertInst(start, split, 0, 0)
		c.patch(start, uint32(len(c.code)))
	}
}
