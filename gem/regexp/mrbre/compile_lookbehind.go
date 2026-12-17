// Port of: mrbgems/mruby-regexp/src/re_compile.c (lookbehind widths).
// See mruby's LICENSE.

package mrbre

import "unicode/utf8"

type fixedWidth struct{ bytes, chars int }

type widthFrame struct {
	pc    uint32
	other uint32
	add   fixedWidth
	fork  bool
}

func (c *compiler) fixedLen(start, end uint32, depth int) (fixedWidth, bool) {
	if depth > maxCaptures {
		return fixedWidth{}, false
	}
	memo := make(map[uint32]fixedWidth)
	active := make(map[uint32]bool)
	stack := []widthFrame{}
	pc := start
	for {
		width, known := memo[pc]
		if !known && pc != end {
			if active[pc] || pc >= uint32(len(c.code)) {
				return fixedWidth{}, false
			}
			active[pc] = true
			frame := widthFrame{pc: pc}
			in := c.code[pc]
			next := pc + 1
			switch in.op {
			case reChar:
				var buf [utf8.UTFMax]byte
				n := 0
				for n < len(buf) && pc+uint32(n) < end && c.code[pc+uint32(n)].op == reChar {
					buf[n] = c.code[pc+uint32(n)].a
					n++
				}
				_, size := utf8.DecodeRune(buf[:n])
				frame.add = fixedWidth{size, 1}
				next = pc + uint32(size)
			case reByte, reClass, reNClass, reAny, reAnyNL:
				frame.add = fixedWidth{1, 1}
			case reSave, reBOL, reEOL, reBOT, reEOT, reEOTNL, reGPos, reWBound, reNWBound, reLBWidth:
			case reJmp:
				next = in.offset
			case reSplit, reSplitNG:
				frame.fork = true
				frame.other = in.offset
			case reLookEnd:
				memo[pc] = fixedWidth{}
				continue
			case reCall:
				last := in.offset
				for ; last < uint32(len(c.code)); last++ {
					op := c.code[last]
					if op.op == reReturn && op.a == in.a {
						break
					}
				}
				if last == uint32(len(c.code)) {
					return fixedWidth{}, false
				}
				var ok bool
				frame.add, ok = c.fixedLen(in.offset, last, depth+1)
				if !ok {
					return fixedWidth{}, false
				}
			default:
				return fixedWidth{}, false
			}
			stack = append(stack, frame)
			pc = next
			continue
		}

		if len(stack) == 0 {
			return width, true
		}
		frame := &stack[len(stack)-1]
		if frame.fork {
			frame.fork = false
			frame.add = width
			pc = frame.other
			frame.other = ^uint32(0)
			continue
		}
		if frame.other == ^uint32(0) {
			if frame.add != width {
				return fixedWidth{}, false
			}
		} else {
			width.bytes += frame.add.bytes
			width.chars += frame.add.chars
		}
		pc = frame.pc
		delete(active, pc)
		memo[pc] = width
		stack = stack[:len(stack)-1]
	}
}

func (c *compiler) packWidth(w fixedWidth) uint32 {
	if w.bytes > 255 {
		c.fail("lookbehind too long (max 255 bytes)")
	}
	return uint32(w.bytes<<8 | w.chars)
}

func (c *compiler) lookbehindWidth(start, end uint32) uint32 {
	w, ok := c.fixedLen(start, end, 0)
	if !ok {
		c.fail("invalid pattern in look-behind")
	}
	return c.packWidth(w)
}

func (c *compiler) branchHead(from, count, i uint32) uint32 {
	if i == 0 {
		return from + count - 1
	}
	return c.code[from+count-1-i].offset
}

func (c *compiler) addLookbehindWidths(head, start, end uint32) {
	if width, ok := c.fixedLen(start, end, 0); ok {
		c.code[head].a = 1
		c.insertInst(start, reLBWidth, 0, c.packWidth(width))
		return
	}
	if c.altCount <= 1 || c.altFrom != start || c.altTo != end-1 {
		c.fail("invalid pattern in look-behind")
	}
	n := c.altCount
	c.code[end-1].a |= lookLanding
	for i := n; i > 0; i-- {
		c.insertInst(c.branchHead(start, n, i-1), reLBWidth, 0, 0)
	}
	for i := uint32(0); i < n; i++ {
		pc := c.branchHead(start, n, i)
		c.code[pc].offset = c.lookbehindWidth(pc+1, end+n)
	}
	c.code[head].a = 1
}
