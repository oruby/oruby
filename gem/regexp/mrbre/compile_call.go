// Port of: mrbgems/mruby-regexp/src/re_compile.c (backreferences and calls).
// See mruby's LICENSE.

package mrbre

import (
	"math"
	"math/bits"
	"strings"
)

const callPending = 255

type pendingCall struct {
	name  string
	group int // -1 for a named call
}

func digit(ch byte) bool { return '0' <= ch && ch <= '9' }

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if !digit(s[i]) {
			return false
		}
	}
	return true
}

func (c *compiler) groupNumber(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		d := int(s[i] - '0')
		if n > (math.MaxInt32-d)/10 {
			c.fail("too big number")
		}
		n = n*10 + d
	}
	return n
}

func (c *compiler) invalidName(name string) { c.fail("invalid group name <" + name + ">") }

func (c *compiler) readGroupName(close int) string {
	start := c.pos
	for c.peek() >= 0 && c.peek() != close {
		if c.peek() == ')' && c.pos != start {
			c.invalidName(c.source[start:])
		}
		c.pos++
	}
	if start == c.pos {
		c.fail("group name is empty")
	}
	name := c.source[start:c.pos]
	if !c.take(close) {
		c.invalidName(name)
	}
	return name
}

func (c *compiler) validateGroupName(name string) {
	if name[0] == '-' || digit(name[0]) {
		c.invalidName(name)
	}
}

func (c *compiler) numberedAllowed() {
	if c.dontCapture {
		c.fail("numbered backref/call is not allowed. (use name)")
	}
}

func (c *compiler) absoluteBackref(n int) int {
	c.numberedAllowed()
	n = min(n, maxCaptures)
	c.maxBackref = max(c.maxBackref, n)
	return n
}

func (c *compiler) relativeBackref(n int) int {
	group := c.numGroups + 1 - n
	if group < 1 {
		c.fail("invalid backref number/name")
	}
	c.numberedAllowed()
	return group
}

func (c *compiler) readGroupRef() string {
	if c.take('<') {
		return c.readGroupName('>')
	}
	c.pos++ // apostrophe
	return c.readGroupName('\'')
}

type nestedRef struct {
	groups uint32
	level  int
	fold   bool
}

func (c *compiler) parseGroupRef() (group int, set uint32, ref *nestedRef) {
	name := c.readGroupRef()
	if i := strings.IndexAny(name[1:], "+-"); i >= 0 {
		i++
		digits := name[i+1:]
		if !allDigits(digits) {
			c.invalidName(name)
		}
		if !c.rubyOptions {
			c.fail("backreference with nest level is not supported")
		}
		level := c.groupNumber(digits)
		if name[i] == '-' {
			level = -level
		}
		ref = &nestedRef{level: level, fold: c.flags&flagIgnoreCase != 0}
		name = name[:i]
	}

	if digit(name[0]) || name[0] == '-' {
		digits := strings.TrimPrefix(name, "-")
		if !allDigits(digits) {
			c.invalidName(name)
		}
		n := c.groupNumber(digits)
		if n == 0 {
			c.invalidName(name)
		}
		if name[0] == '-' {
			return c.relativeBackref(n), 0, ref
		}
		return c.absoluteBackref(n), 0, ref
	}

	for i, known := range c.names {
		if known == name {
			set |= 1 << i
		}
	}
	if set == 0 {
		c.fail("undefined name <" + name + "> reference")
	}
	return bits.TrailingZeros32(set), set, ref
}

func (c *compiler) parseCondition() int {
	ch := c.peek()
	if ch < 0 {
		c.fail("undefined group option")
	}
	if ch == '<' || ch == '\'' {
		// MRI accepts a level suffix here and tests the ordinary capture.
		group, _, _ := c.parseGroupRef()
		if !c.take(')') {
			c.fail("undefined group option")
		}
		return group
	}
	if !digit(byte(ch)) {
		c.fail("invalid conditional pattern")
	}
	start := c.pos
	for c.peek() >= 0 && c.peek() != ')' {
		c.pos++
	}
	digits := c.source[start:c.pos]
	if !c.take(')') || !allDigits(digits) {
		c.invalidName(digits)
	}
	n := c.groupNumber(digits)
	if n == 0 {
		c.invalidName(digits)
	}
	return c.absoluteBackref(n)
}

func (c *compiler) emitNestedBackref(group int, groups uint32, ref nestedRef) {
	if groups == 0 {
		groups = 1 << group
	}
	ref.groups = groups
	c.nestedGroups |= groups
	c.hasBackref = true
	c.emit(reBackrefLevel, 0, uint32(len(c.nestedRefs)))
	c.nestedRefs = append(c.nestedRefs, ref)
}

func (c *compiler) emitBackref(group int, set uint32) {
	var fold uint32
	if c.flags&flagIgnoreCase != 0 {
		fold = 1
	}
	c.hasBackref = true
	if bits.OnesCount32(set) <= 1 {
		c.emit(reBackref, uint8(group), fold)
		return
	}
	cut := c.nextCut()
	c.emit(reAtomic, 0, cut)
	var taken [maxCaptures]uint32
	n := 0
	for set != 0 {
		g := bits.Len32(set) - 1
		set &^= 1 << g
		if set == 0 {
			c.emit(reBackref, uint8(g), fold)
			break
		}
		fork := c.emit(reSplit, 0, 0)
		c.emit(reBackref, uint8(g), fold)
		taken[n] = c.emit(reJmp, 0, 0)
		n++
		c.patch(fork, uint32(len(c.code)))
	}
	for _, pc := range taken[:n] {
		c.patch(pc, uint32(len(c.code)))
	}
	c.emit(reAtomicEnd, 0, cut)
}

func (c *compiler) parkCall(name string, group int) {
	if len(c.pending) >= 0xffff {
		c.fail("too many subexpression calls")
	}
	c.emit(reCall, callPending, uint32(len(c.pending)))
	c.pending = append(c.pending, pendingCall{name, group})
}

func (c *compiler) emitCall() {
	c.hasCall, c.backtrack = true, true
	name := c.readGroupRef()
	if !(digit(name[0]) || name[0] == '-' || name[0] == '+') {
		c.parkCall(name, -1)
		return
	}
	digits := name
	if name[0] == '-' || name[0] == '+' {
		digits = name[1:]
	}
	if !allDigits(digits) {
		c.fail("invalid char in group name <" + name + ">")
	}
	n := c.groupNumber(digits)
	switch {
	case n == 0:
		if len(digits) != len(name) {
			c.invalidName(strings.TrimPrefix(name, "+"))
		}
	case name[0] == '-':
		n = c.relativeBackref(n)
	default:
		c.numberedAllowed()
		if name[0] == '+' {
			n += c.numGroups
		}
		if n > c.numGroups {
			c.parkCall(digits, n)
			return
		}
	}
	c.emit(reCall, uint8(n), 0)
}

func (c *compiler) resolveCalls() {
	for i, p := range c.pending {
		if p.group >= 0 {
			if p.group > c.numGroups {
				c.fail("undefined group <" + p.name + "> reference")
			}
			continue
		}
		group := -1
		for g, name := range c.names {
			if p.name == name {
				if group >= 0 {
					c.fail("multiplex definition name <" + p.name + "> call")
				}
				group = g
			}
		}
		if group < 0 {
			c.fail("undefined name <" + p.name + "> reference")
		}
		c.pending[i].group = group
	}

	var called uint32
	for i, in := range c.code {
		if in.op != reCall {
			continue
		}
		if in.a == callPending {
			in.a, in.offset = uint8(c.pending[in.offset].group), 0
			c.code[i] = in
		}
		called |= 1 << in.a
	}
	var entry [maxCaptures]uint32
	parsed := uint32(len(c.code))
	for pc := uint32(0); pc < parsed; pc++ {
		in := c.code[pc]
		if in.op != reSave || in.offset&1 != 0 {
			continue
		}
		group := in.offset / 2
		if called&(1<<group) == 0 {
			continue
		}
		close := pc + 1
		for ; close < parsed; close++ {
			in := c.code[close]
			if in.op == reSave && in.offset == group*2+1 {
				break
			}
		}
		trampoline := c.emit(reCall, uint8(group), 0)
		c.emit(reJmp, 0, close+1)
		c.code[pc] = inst{op: reJmp, offset: trampoline}
		c.code[close] = inst{op: reReturn, a: uint8(group)}
		if entry[group] == 0 {
			entry[group] = pc + 1
		}
	}
	for i := range c.code {
		in := &c.code[i]
		if in.op == reCall {
			in.offset = entry[in.a]
		}
	}
	c.neverEndingCheck(called, &entry)
	for i, in := range c.code {
		if (in.op == reLookbehind || in.op == reNegLookbehind) && in.a == 0 {
			c.code[i+1].offset = c.lookbehindWidth(uint32(i+2), in.offset)
			c.code[i].a = 1
		}
	}
}

type callWalker struct {
	code  []inst
	seen  []uint32
	mark  uint32
	stack []uint32
}

func (w *callWalker) walk(start uint32, empty, lookForks bool, walls, pass uint32, group uint8) (calls uint32, returned bool) {
	w.mark++
	stack := append(w.stack[:0], start)
	for len(stack) > 0 {
		pc := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for pc < uint32(len(w.code)) && w.seen[pc] != w.mark {
			w.seen[pc] = w.mark
			in := w.code[pc]
			switch in.op {
			case reChar, reByte, reClass, reNClass, reAny, reAnyNL, reGrapheme:
				if empty {
					break
				}
				pc++
				continue
			case reSave, reBOL, reEOL, reBOT, reEOT, reEOTNL, reWBound, reNWBound,
				reAtomic, reAtomicEnd, reBackref, reBackrefLevel, reLookEnd, reLBWidth, reAbsentStart, reAbsentEnd:
				pc++
				continue
			case reJmp:
				pc = in.offset
				continue
			case reSplit, reSplitNG, reCond:
				stack = append(stack, in.offset)
				pc++
				continue
			case reLookahead, reNegLookahead, reLookbehind, reNegLookbehind, reAbsent:
				if lookForks {
					stack = append(stack, in.offset)
				}
				pc++
				continue
			case reCall:
				bit := uint32(1) << in.a
				if walls&bit != 0 {
					break
				}
				calls |= bit
				if pass&bit == 0 {
					break
				}
				pc++
				continue
			case reReturn:
				returned = returned || group == in.a
			}
			break
		}
	}
	w.stack = stack
	return calls, returned
}

func (c *compiler) neverEndingCheck(called uint32, entry *[maxCaptures]uint32) {
	w := callWalker{code: c.code, seen: make([]uint32, len(c.code))}
	var empty, ends uint32
	for {
		before := empty
		for k := range entry {
			bit := uint32(1) << k
			if (called&^empty)&bit != 0 {
				_, yes := w.walk(entry[k], true, true, 0, empty, uint8(k))
				if yes {
					empty |= bit
				}
			}
		}
		if empty == before {
			break
		}
	}
	var eps [maxCaptures]uint32
	for k := range entry {
		if called&(1<<k) != 0 {
			eps[k], _ = w.walk(entry[k], true, true, 0, empty, uint8(k))
		}
	}
	for k := range eps {
		for i := range eps {
			if eps[i]&(1<<k) != 0 {
				eps[i] |= eps[k]
			}
		}
	}
	for k := range eps {
		if eps[k]&(1<<k) != 0 {
			c.fail("never ending recursion")
		}
	}
	for {
		before := ends
		for k := range entry {
			bit := uint32(1) << k
			if (called&^ends)&bit != 0 {
				_, yes := w.walk(entry[k], false, false, ^ends, ^uint32(0), uint8(k))
				if yes {
					ends |= bit
				}
			}
		}
		if ends == before {
			break
		}
	}
	if called&^ends != 0 {
		c.fail("never ending recursion")
	}
}
