// Returns, breaks, raises and ensure clauses.
// Port of: src/vm.c (L_RETURN, L_RAISE, OP_JMPUW, OP_BREAK, CHECKPOINT_*)

package pure

// Break tags (RBREAK_TAG_*).
const (
	breakTagBreak = iota
	breakTagJump
	breakTagStop
	breakTagInlineBreak
)

// RBreak carries a non-local exit (break, return through ensure, a jump
// out of an ensure) while frames unwind (struct RBreak).
type RBreak struct {
	RBasic
	tag     int
	ciIndex int
	val     Value
}

// catch filters
const (
	catchFilterRescue = 1 << CatchRescue
	catchFilterEnsure = 1 << CatchEnsure
	catchFilterAll    = catchFilterRescue | catchFilterEnsure
)

// catchHandlerFind finds the innermost handler of filter's types covering
// pc, the offset of the next instruction (catch_handler_find).
func (mrb *MrbState) catchHandlerFind(ir *Irep, pc int, filter int) *CatchHandler {
	cd := ir.decoded(mrb)
	if pc < 0 || pc > len(cd.insns) {
		return nil
	}
	for i := len(cd.sc.catch) - 1; i >= 0; i-- {
		e := &cd.sc.catch[i]
		if (1<<e.Type)&filter != 0 && pc > int(e.Begin) && pc <= int(e.End) {
			return e
		}
	}
	return nil
}

// vmReturn returns retval from the current frame down to frame returnCI,
// running the ensure clauses on the way (OP_RETURN, L_RETURN).
func (mrb *MrbState) vmReturn(returnCI int, retval Value) (int, Value) {
	c := mrb.c
	for {
		ci := c.cis[c.ci]
		if ci.proc != nil && ci.proc.irep != nil && len(ci.proc.irep.Catch) > 0 {
			if h := mrb.catchHandlerFind(ci.proc.irep, ci.pc, catchFilterEnsure); h != nil {
				mrb.exc = mrb.newBreak(breakTagBreak, returnCI, retval)
				ci.pc = int(h.Target)
				c.stackExtend(ci.base, int(ci.proc.irep.Nregs))
				return stJump, nilValue
			}
		}
		if c.ci == returnCI {
			break
		}
		popped := ci
		mrb.cipop()
		if popped.cci != cinfoNone && popped.cci != cinfoNew {
			mrb.exc = mrb.newBreak(breakTagBreak, returnCI, retval)
			return stDone, nilValue
		}
	}
	mrb.exc = nil
	ci := c.cis[c.ci]
	if c.ci == 0 {
		if c == mrb.rootC {
			return stDone, retval
		}
		return mrb.fiberTerminate(retval)
	}
	acc := ci.cci
	base := ci.base
	mrb.cipop()
	if acc == cinfoSkip || acc == cinfoDirect {
		return stDone, retval
	}
	if acc == cinfoNew {
		return stNext, nilValue // R[a] already holds the new object (the frame's self)
	}
	c.stack[base] = retval
	return stNext, nilValue
}

func (mrb *MrbState) newBreak(tag, ciIndex int, val Value) *RBasic {
	if mrb.exc != nil && mrb.exc.tt == MrbTTBreak {
		b := (*RBreak)(unsafePointer(mrb.exc))
		b.tag = tag
		return mrb.exc
	}
	b := &RBreak{tag: tag, ciIndex: ciIndex, val: val}
	b.tt = MrbTTBreak
	mrb.registerObj(&b.RBasic)
	return &b.RBasic
}

// vmReturnInlineBreak unwinds a break targeting a vmInlineIntTimes /
// vmInlineAryEach frame, running any ensure clauses on the way and returning
// breakTagInlineBreak to the Go loop instead of silently finishing the block.
func (mrb *MrbState) vmReturnInlineBreak(returnCI int, retval Value) (int, Value) {
	c := mrb.c
	for {
		ci := c.cis[c.ci]
		if ci.proc != nil && ci.proc.irep != nil && len(ci.proc.irep.Catch) > 0 {
			if h := mrb.catchHandlerFind(ci.proc.irep, ci.pc, catchFilterEnsure); h != nil {
				mrb.exc = mrb.newBreak(breakTagInlineBreak, returnCI, retval)
				ci.pc = int(h.Target)
				c.stackExtend(ci.base, int(ci.proc.irep.Nregs))
				return stJump, nilValue
			}
		}
		if c.ci == returnCI {
			break
		}
		popped := ci
		mrb.cipop()
		if popped.cci != cinfoNone && popped.cci != cinfoNew {
			mrb.exc = mrb.newBreak(breakTagInlineBreak, returnCI, retval)
			return stDone, nilValue
		}
	}
	mrb.exc = mrb.newBreak(breakTagInlineBreak, returnCI, retval)
	mrb.cipop()
	return stDone, nilValue
}

// dispatchBreak resumes the operation a pending RBreak stands for, after an
// ensure clause ran or a Go method passed it on (the CHECKPOINT labels).
func (mrb *MrbState) dispatchBreak() (int, Value) {
	b := (*RBreak)(unsafePointer(mrb.exc))
	c := mrb.c
	if b.ciIndex > c.ci {
		// the target frame is gone (a Go caller dropped it)
		mrb.exc = mrb.newExc(mrb.localJumpError, "break from proc-closure").basic()
		return stRaise, nilValue
	}
	switch b.tag {
	case breakTagJump:
		return mrb.vmJumpUW(int(b.val.Int())), nilValue
	case breakTagStop:
		return mrb.vmStop()
	case breakTagInlineBreak:
		return mrb.vmReturnInlineBreak(b.ciIndex, b.val)
	default:
		return mrb.vmReturn(b.ciIndex, b.val)
	}
}

// vmJumpUW jumps to target, running the ensure clauses the jump leaves
// (OP_JMPUW).
func (mrb *MrbState) vmJumpUW(target int) int {
	c := mrb.c
	ci := c.cis[c.ci]
	ir := ci.proc.irep
	if len(ir.Catch) > 0 {
		if h := mrb.catchHandlerFind(ir, ci.pc, catchFilterEnsure); h != nil {
			if target < int(h.Begin) || target > int(h.End) {
				mrb.exc = mrb.newBreak(breakTagJump, c.ci, IntValue(int64(target)))
				ci.pc = int(h.Target)
				return stJump
			}
		}
	}
	mrb.exc = nil
	ci.pc = target
	return stJump
}

// vmStop ends the run (OP_STOP), running enclosing ensure clauses.
func (mrb *MrbState) vmStop() (int, Value) {
	c := mrb.c
	ci := c.cis[c.ci]
	v := nilValue
	if mrb.exc != nil && mrb.exc.tt == MrbTTBreak {
		v = (*RBreak)(unsafePointer(mrb.exc)).val
	}
	if ir := ci.proc.irep; len(ir.Catch) > 0 {
		if h := mrb.catchHandlerFind(ir, ci.pc, catchFilterEnsure); h != nil {
			mrb.exc = mrb.newBreak(breakTagStop, c.ci, v)
			ci.pc = int(h.Target)
			return stJump, nilValue
		}
	}
	if !v.IsNil() {
		mrb.exc = v.basic()
		return stDone, v
	}
	mrb.exc = nil
	return stDone, c.stack[ci.base+int(ci.proc.irep.Nlocals)]
}

// vmUnwindRaise pops frames until a rescue or ensure handler covers the
// frame's pc (L_RAISE). It returns stJump at the handler, or stDone when the
// exception leaves this loop.
func (mrb *MrbState) vmUnwindRaise() int {
	c := mrb.c
	if mrb.exc != nil && mrb.exc.tt == MrbTTException {
		e := (*RException)(unsafePointer(mrb.exc))
		if !e.noBacktrace && e.backtrace.IsNil() && len(e.rawBT) == 0 {
			e.rawBT = mrb.captureRawBacktrace()
		}
	}
	for {
		ci := c.cis[c.ci]
		if ci.proc != nil && ci.proc.irep != nil && len(ci.proc.irep.Catch) > 0 {
			if h := mrb.catchHandlerFind(ci.proc.irep, ci.pc, catchFilterAll); h != nil {
				ci.pc = int(h.Target)
				c.stackExtend(ci.base, int(ci.proc.irep.Nregs))
				return stJump
			}
		}
		if c.ci > 0 {
			popped := ci
			mrb.cipop()
			if popped.cci == cinfoSkip || popped.cci == cinfoDirect {
				return stDone
			}
			continue
		}
		if c == mrb.rootC {
			return stDone
		}
		st, _ := mrb.fiberTerminate(nilValue)
		if st == stDone {
			return stDone
		}
	}
}

// vmBreak implements OP_BREAK: leave the method that yielded to the block.
func (mrb *MrbState) vmBreak(a int) (int, Value) {
	c := mrb.c
	ci := c.cis[c.ci]
	p := ci.proc
	retval := c.stack[ci.base+a]
	if p.strict() {
		return mrb.vmReturn(c.ci, retval)
	}
	if !p.isOrphan() && p.env != nil && p.env.cxt == c {
		dst := p.upper
		for i := c.ci; i > 0; i-- {
			if c.cis[i-1].proc == dst {
				if c.cis[i].inlineIter {
					return mrb.vmReturnInlineBreak(i, retval)
				}
				return mrb.vmReturn(i, retval)
			}
		}
	}
	mrb.exc = mrb.newExc(mrb.localJumpError, "break from proc-closure").basic()
	return stRaise, nilValue
}

// vmReturnBlk implements OP_RETURN_BLK: `return` inside a block returns
// from the method the block was written in.
func (mrb *MrbState) vmReturnBlk(a int) (int, Value) {
	c := mrb.c
	ci := c.cis[c.ci]
	p := ci.proc
	retval := c.stack[ci.base+a]
	if p.env == nil || p.strict() {
		return mrb.vmReturn(c.ci, retval)
	}
	env := ci.env
	dst := p
	for dst.upper != nil {
		// instance_exec and the like run a copy of the block that is a scope
		// for def alone
		if dst.isScope() && dst.flags&procEvalTarget == 0 || dst.strict() {
			break
		}
		env = dst.env
		dst = dst.upper
	}
	if dst.env == nil || dst.env.cxt == c {
		for i := c.ci; i >= 0; i-- {
			if c.cis[i].env == env && env != nil {
				return mrb.vmReturn(i, retval)
			}
		}
	}
	mrb.exc = mrb.newExc(mrb.localJumpError, "unexpected return").basic()
	return stRaise, nilValue
}
