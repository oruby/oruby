// Cached invokers: the fast call path of a call site.
// Port of: no mruby counterpart (the generic path is vm.c L_SENDB_SYM and
// vm_op_enter); the idea is MRI's per-call-site cc->call_ handler.

package pure

import "math"

// invoker runs the method a call site has cached, for a receiver whose
// class matched the cache. It takes the place of vmSendFrom and returns the
// same loop status.
//
// A site's invoker is chosen when the site resolves its method
// (pickInvoker). Everything that decides it is fixed for that site and
// method: the argument count of the instruction (no splat, no keywords, no
// block), the kind of send (for visibility), and the method's kind and
// argument spec. The class check before the call (vmSend) is all that is
// left per call, so the generic path's keyword packing, block conversion,
// visibility and arity checks, method_missing and OP_ENTER are skipped.
type invoker func(mrb *MrbState, cc *callCache, a int, recv Value) int

// pickInvoker chooses the fast path for a site that just resolved m, or nil
// to keep the generic path. argc is the instruction's argument count field.
func (mrb *MrbState) pickInvoker(kind int, cc uint16, withBlock bool, m Method) (invoker, bool) {
	if !m.Defined() {
		return nil, false
	}
	if m.Vis != VisPublic && kind != sendSelf && kind != sendCaseEq {
		return nil, false // the generic path raises (or checks the receiver)
	}
	if cc >= callMaxArgs {
		if !withBlock && kwInvokable(m, cc) {
			return invokeIrepKw, false
		}
		return nil, false
	}
	argc := int(cc)
	if withBlock {
		switch {
		case m.aot != nil && !m.aot.needCtx:
			return invokeAotBlock, false
		case m.Proc != nil && m.Proc.irep != nil:
			return invokeIrepBlock, mrb.enterSkippable(m.Proc, argc)
		case m.Func != nil:
			if !aspecFits(m.Aspec, argc) {
				return nil, false
			}
			return invokeGoBlock, false
		}
		return nil, false
	}
	switch {
	case m.special == methodClassNew:
		return invokeNew, false
	case m.special == methodAttrReader && argc == 0:
		return invokeAttrReader, false
	case m.special == methodAttrWriter && argc == 1:
		return invokeAttrWriter, false
	case m.special == methodProcCall:
		return invokeProcCall, false
	case m.aot != nil && !m.aot.needCtx:
		switch {
		case argc == 0 && m.aot.fn0 != nil:
			return invokeAot0, false
		case argc == 1 && m.aot.fn1 != nil:
			return invokeAot1, false
		case argc == 2 && m.aot.fn2 != nil:
			return invokeAot2, false
		default:
			return invokeAot, false
		}
	case m.Proc != nil && m.Proc.irep != nil:
		return invokeIrep, mrb.enterSkippable(m.Proc, argc)
	case m.Func != nil:
		if !aspecFits(m.Aspec, argc) {
			return nil, false // the generic path raises the ArgumentError
		}
		return invokeGo, false
	}
	return nil, false
}

// kwInvokable reports whether a send of n positional arguments and nk
// literal k: v pairs (cc = n | nk<<4, both under 15) can go to bytecode
// method m through invokeIrepKw: m takes exactly n required parameters and
// named keywords, nothing else (no optional, rest, post, **rest or &blk).
func kwInvokable(m Method, cc uint16) bool {
	n, nk := int(cc&0xf), int(cc>>4)&0xf
	p := m.Proc
	if n >= callMaxArgs || nk == 0 || nk >= callMaxArgs || cc>>8 != 0 || m.Func != nil || m.aot != nil ||
		p == nil || p.irep == nil || p.isGo() || !p.strict() || (p.snapshot != nil && p.snapshot.spec != nil) {
		return false
	}
	ir := p.irep
	if len(ir.Iseq) < 4 || Opcode(ir.Iseq[0]) != OpENTER {
		return false
	}
	a := MrbAspec(uint32(ir.Iseq[1])<<16 | uint32(ir.Iseq[2])<<8 | uint32(ir.Iseq[3]))
	return a&^0x7c007c == 0 && a.key() > 0 && a.req() == n
}

// invokeIrepKw calls a bytecode method with literal keyword arguments
// (kwInvokable): it does the generic path's unpacking (vmSendFrom: the
// pairs go to CallInfo.kwbuf, no Hash) and the OP_ENTER's layout, and
// starts after the ENTER.
func invokeIrepKw(mrb *MrbState, cc *callCache, a int, recv Value) int {
	c := mrb.c
	n, nk := int(cc.argc&0xf), int(cc.argc>>4)
	p := cc.m.Proc
	ir := p.irep
	base := c.cis[c.ci].base + a
	ci, ok := mrb.pushFrame(a, cc.owner, p, cc.name(), n)
	if !ok {
		return stRaise
	}
	nr := int(ir.Nregs)
	if need := n + 2*nk + 2; need > nr {
		nr = need
	}
	if nr < 4 {
		nr = 4
	}
	c.stackExtend(base, nr)
	regs := c.stack[base:]
	clear(ci.kwbuf) // the old keyword values stay unreachable
	ci.kwbuf = append(ci.kwbuf[:0], regs[n+1:n+1+2*nk]...)
	ci.nkw = uint8(nk)
	ci.kwUsed = 0
	ci.kw = true
	regs[n+1] = nilValue // the keyword Hash: none, the pairs are in kwbuf
	regs[n+2] = nilValue // no block
	if nl := int(ir.Nlocals); nl > n+3 {
		clear(regs[n+3 : nl])
	}
	ci.pc = 1
	return stJump
}

// enterSkippable reports whether the method's OP_ENTER would only check
// that argc required arguments came and clear the other locals (the fast
// path of vm_op_enter), so the invoker can do that and start after it.
func (mrb *MrbState) enterSkippable(p *RProc, argc int) bool {
	ir := p.irep
	if !p.strict() || len(ir.Iseq) < 4 || Opcode(ir.Iseq[0]) != OpENTER {
		return false
	}
	a := MrbAspec(uint32(ir.Iseq[1])<<16 | uint32(ir.Iseq[2])<<8 | uint32(ir.Iseq[3]))
	// an &blk parameter the method can keep is escaped by the ENTER
	// (vmEnter): only a method that just hands its block on may skip it
	return a&^0x7c0001 == 0 && a.req() == argc && (a&1 == 0 || mrb.blockParamSafe(ir))
}

// pushFrame pushes a frame for a call from bytecode with argc positional
// arguments and no block (cipush, writing each field once).
func (mrb *MrbState) pushFrame(a int, tc *RClass, proc *RProc, mid MrbSym, argc int) (*CallInfo, bool) {
	c := mrb.c
	if c.ci+1 >= len(c.cis) {
		return mrb.cipush(a, cinfoNone, tc, proc, nil, mid, uint16(argc))
	}
	prev := c.cis[c.ci]
	c.ci++
	ci := c.cis[c.ci]
	ci.n = uint8(argc)
	ci.kw = false
	ci.cci = cinfoNone
	ci.vis = 0
	ci.mid = mid
	ci.proc, ci.cd = proc, nil
	ci.blk = nil
	ci.lazyP = nil
	ci.base = prev.base + a
	ci.pc = 0
	ci.env = nil
	ci.svar = svarSlot{}
	ci.nkw = 0
	ci.kwFresh = false
	if len(ci.kwbuf) != 0 {
		clear(ci.kwbuf)
		ci.kwbuf = ci.kwbuf[:0]
	}
	if ci.using != nil {
		ci.using = nil
	}
	ci.tc = tc
	ci.acc = a
	return ci, true
}

// invokeIrep calls a bytecode method: push the frame and continue the loop
// in it. With cc.skipEnter it also does OP_ENTER's work and starts at the
// method's second instruction.
func invokeIrep(mrb *MrbState, cc *callCache, a int, recv Value) int {
	c := mrb.c
	argc := int(cc.argc)
	bidx := c.cis[c.ci].base + a + argc + 1
	c.stack[bidx] = nilValue // no block
	p := cc.m.Proc
	ci, ok := mrb.pushFrame(a, cc.owner, p, cc.name(), argc)
	if !ok {
		return stRaise
	}
	ir := p.irep
	n := int(ir.Nregs)
	if n < 4 {
		n = 4
	}
	c.stackExtend(ci.base, n)
	if cc.skipEnter && p.snapshot == nil {
		if pos := argc + 2; int(ir.Nlocals) > pos {
			clear(c.stack[ci.base+pos : ci.base+int(ir.Nlocals)])
		}
		ci.pc = 1
	}
	return stJump
}

func invokeSnapshotSpec(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	args := mrb.c.stack[base+1 : base+1+int(cc.argc)]
	if val, ok := cc.m.Proc.snapshot.spec(mrb, cc.m.Proc, recv, args, nilValue, nil); ok {
		if mrb.exc != nil {
			return stRaise
		}
		mrb.c.stack[base] = val
		return stNext
	}
	return invokeIrep(mrb, cc, a, recv)
}

func invokeSnapshotSpecBlock(mrb *MrbState, cc *callCache, a int, recv Value) int {
	base := mrb.c.cis[mrb.c.ci].base + a
	argc := int(cc.argc)
	args := mrb.c.stack[base+1 : base+1+argc]
	blkVal := mrb.c.stack[base+1+argc]
	var blk *RProc
	if blkVal.Type() == MrbTTProc {
		blk = blkVal.proc()
	}
	if val, ok := cc.m.Proc.snapshot.spec(mrb, cc.m.Proc, recv, args, nilValue, blk); ok {
		if mrb.exc != nil {
			return stRaise
		}
		mrb.c.stack[base] = val
		return stNext
	}
	return invokeIrepBlock(mrb, cc, a, recv)
}

// invokeGo calls a Go method whose argument count the site already checked.
func invokeGo(mrb *MrbState, cc *callCache, a int, recv Value) int {
	c := mrb.c
	argc := int(cc.argc)
	if !cc.m.isNeedsFrame() {
		// no frame: the method reads its arguments where the caller put
		// them (GetArgs and friends check mrb.fl), as C methods are called
		// in MRI. There is no block and no keyword hash at such a site.
		base := c.cis[c.ci].base + a
		saved := mrb.fl
		mrb.fl = framelessCall{c: c, ci: c.ci, args: c.stack[base+1 : base+1+argc], mid: cc.mid, active: true}
		res := mrb.callGoFrameless(cc.m.Func, recv, cc.mid)
		mrb.fl = saved
		if mrb.exc != nil {
			return stRaise
		}
		mrb.c.stack[base] = res
		return stNext
	}
	c.stack[c.cis[c.ci].base+a+argc+1] = nilValue // no block
	ci, ok := mrb.pushFrame(a, cc.owner, nil, cc.name(), argc)
	if !ok {
		return stRaise
	}
	c.stackExtend(ci.base, argc+2)
	res := mrb.callGo(cc.m.Func, recv)
	if mrb.exc != nil {
		return stRaise
	}
	c = mrb.c
	c.stack[c.cis[c.ci].base] = res
	mrb.cipop()
	return stNext
}

// invokeIrepBlock calls a cached bytecode method with a block operand.
func invokeIrepBlock(mrb *MrbState, cc *callCache, a int, recv Value) int {
	c := mrb.c
	argc := int(cc.argc)
	bidx := c.cis[c.ci].base + a + argc + 1
	bv := c.stack[bidx]
	var blk *RProc
	if !bv.IsNil() {
		if bv.Type() != MrbTTProc {
			kind := sendNormal
			if cc.m.Vis != VisPublic {
				kind = sendSelf
			}
			return mrb.vmSendFrom(kind, a, cc.mid, uint16(cc.argc), true, nil, cc)
		}
		blk = bv.proc()
	}
	p := cc.m.Proc
	ci, ok := mrb.pushFrame(a, cc.owner, p, cc.name(), argc)
	if !ok {
		return stRaise
	}
	ci.blk = blk
	ir := p.irep
	n := int(ir.Nregs)
	if n < 4 {
		n = 4
	}
	c.stackExtend(ci.base, n)
	if cc.skipEnter && p.snapshot == nil {
		if pos := argc + 2; int(ir.Nlocals) > pos {
			clear(c.stack[ci.base+pos : ci.base+int(ir.Nlocals)])
		}
		ci.pc = 1
	}
	return stJump
}

// invokeAot0 calls a cached compiled method with 0 arguments framelessly.
func invokeAot0(mrb *MrbState, cc *callCache, a int, recv Value) int {
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			mrb.exc = mrb.errExc(err)
			return stRaise
		}
	}
	am := cc.m.aot
	st.depth++
	res, err := am.fn0(mrb, recv, nilValue, am.cx)
	st.depth--
	if err != nil {
		if mrb.exc == nil {
			mrb.exc = mrb.errExc(err)
		}
		return stRaise
	}
	c := mrb.c
	c.stack[c.cis[c.ci].base+a] = res
	return stNext
}

// invokeAot1 calls a cached compiled method with 1 argument framelessly.
func invokeAot1(mrb *MrbState, cc *callCache, a int, recv Value) int {
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			mrb.exc = mrb.errExc(err)
			return stRaise
		}
	}
	c := mrb.c
	am := cc.m.aot
	st.depth++
	res, err := am.fn1(mrb, recv, nilValue, am.cx, c.stack[c.cis[c.ci].base+a+1])
	st.depth--
	if err != nil {
		if mrb.exc == nil {
			mrb.exc = mrb.errExc(err)
		}
		return stRaise
	}
	c = mrb.c
	c.stack[c.cis[c.ci].base+a] = res
	return stNext
}

// invokeAot2 calls a cached compiled method with 2 arguments framelessly.
func invokeAot2(mrb *MrbState, cc *callCache, a int, recv Value) int {
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			mrb.exc = mrb.errExc(err)
			return stRaise
		}
	}
	c := mrb.c
	base := c.cis[c.ci].base + a
	am := cc.m.aot
	st.depth++
	res, err := am.fn2(mrb, recv, nilValue, am.cx, c.stack[base+1], c.stack[base+2])
	st.depth--
	if err != nil {
		if mrb.exc == nil {
			mrb.exc = mrb.errExc(err)
		}
		return stRaise
	}
	c = mrb.c
	c.stack[c.cis[c.ci].base+a] = res
	return stNext
}

// invokeAot calls a cached compiled method (with optional/rest/kw-default args) framelessly.
func invokeAot(mrb *MrbState, cc *callCache, a int, recv Value) int {
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			mrb.exc = mrb.errExc(err)
			return stRaise
		}
	}
	c := mrb.c
	argc := int(cc.argc)
	var args []Value
	if argc > 0 {
		base := c.cis[c.ci].base + a
		args = c.stack[base+1 : base+1+argc]
	}
	am := cc.m.aot
	mrb.setEnterKw(args, false)
	st.depth++
	res, err := am.fn(mrb, recv, args, nilValue, am.cx, nil)
	st.depth--
	if err != nil {
		if mrb.exc == nil {
			mrb.exc = mrb.errExc(err)
		}
		return stRaise
	}
	c = mrb.c
	c.stack[c.cis[c.ci].base+a] = res
	return stNext
}

// invokeAotBlock calls a cached compiled method with a block operand framelessly.
func invokeAotBlock(mrb *MrbState, cc *callCache, a int, recv Value) int {
	c := mrb.c
	argc := int(cc.argc)
	base := c.cis[c.ci].base + a
	bv := c.stack[base+argc+1]
	if !bv.IsNil() && bv.Type() != MrbTTProc {
		kind := sendNormal
		if cc.m.Vis != VisPublic {
			kind = sendSelf
		}
		return mrb.vmSendFrom(kind, a, cc.mid, uint16(cc.argc), true, nil, cc)
	}
	st := mrb.aot
	if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
		if err := mrb.aotEnterSlow(st); err != nil {
			mrb.exc = mrb.errExc(err)
			return stRaise
		}
	}
	var args []Value
	if argc > 0 {
		args = c.stack[base+1 : base+1+argc]
	}
	am := cc.m.aot
	mrb.setEnterKw(args, false)
	st.depth++
	res, err := am.fn(mrb, recv, args, bv, am.cx, nil)
	st.depth--
	if err != nil {
		if mrb.exc == nil {
			mrb.exc = mrb.errExc(err)
		}
		return stRaise
	}
	c = mrb.c
	c.stack[c.cis[c.ci].base+a] = res
	return stNext
}

// invokeGoBlock calls a cached Go method with a block operand.
func invokeGoBlock(mrb *MrbState, cc *callCache, a int, recv Value) int {
	c := mrb.c
	argc := int(cc.argc)
	bidx := c.cis[c.ci].base + a + argc + 1
	bv := c.stack[bidx]
	var blk *RProc
	if !bv.IsNil() {
		if bv.Type() != MrbTTProc {
			kind := sendNormal
			if cc.m.Vis != VisPublic {
				kind = sendSelf
			}
			return mrb.vmSendFrom(kind, a, cc.mid, uint16(cc.argc), true, nil, cc)
		}
		blk = bv.proc()
	}
	ci, ok := mrb.pushFrame(a, cc.owner, nil, cc.name(), argc)
	if !ok {
		return stRaise
	}
	ci.blk = blk
	c.stackExtend(ci.base, argc+2)
	res := mrb.callGo(cc.m.Func, recv)
	if mrb.exc != nil {
		return stRaise
	}
	c = mrb.c
	c.stack[c.cis[c.ci].base] = res
	mrb.cipop()
	return stNext
}

// name is the frame's method name: the name the method was defined under
// (an alias runs under it), else the name it was called by.
func (cc *callCache) name() MrbSym {
	if cc.m.name != 0 {
		return cc.m.name
	}
	return cc.mid
}

// aspecFits reports whether argc positional arguments satisfy a Go
// method's argument spec (check_argument_count without keywords).
func aspecFits(a MrbAspec, argc int) bool {
	lo := a.req() + a.post()
	return argc >= lo && (a.rest() != 0 || argc <= lo+a.opt())
}

// invokeNew runs Class#new: allocate the object, then run initialize in
// this VM loop (a bytecode initialize gets a cinfoNew frame, whose return
// leaves the object in the caller's register) or call a Go initialize
// directly. Anything else (a block, or an initialize the arguments do not
// fit) goes through Class#new itself.
func invokeNew(mrb *MrbState, cc0 *callCache, a int, recv Value) int {
	klass := recv.class()
	argc := int(cc0.argc)
	if cc0.ext == nil {
		cc0.ext = &siteExt{}
	}
	cc := cc0.ext
	if cc.initFor != klass || cc.initSerial != klass.serial {
		m, owner := mrb.FindMethod(klass, mrb.sym.initialize)
		cc.initFor, cc.initSerial, cc.initM, cc.initOwner = klass, klass.serial, m, owner
		if mrb.nurseryStart != 0 && (mrb.isNurseryVal(klass.val) ||
			(owner != nil && mrb.isNurseryVal(owner.val)) ||
			(m.Proc != nil && mrb.isNurseryVal(m.Proc.val))) {
			mrb.noteDirtySiteExt(cc)
		}
		cc.initKind, cc.initSkip = 0, false
		switch {
		case m.aot != nil && !m.aot.needCtx:
			cc.initKind = 3
		case m.Proc != nil && m.Proc.irep != nil:
			cc.initKind, cc.initSkip = 1, mrb.enterSkippable(m.Proc, argc)
		case m.Func != nil && aspecFits(m.Aspec, argc):
			cc.initKind = 2
		}
	}
	c := mrb.c
	switch cc.initKind {
	case 1:
		obj := mrb.allocObject(klass)
		regs := c.stack[c.cis[c.ci].base+a:]
		regs[0] = obj
		regs[argc+1] = nilValue // no block
		p := cc.initM.Proc
		ci, ok := mrb.pushFrame(a, cc.initOwner, p, cc.initM.name, argc)
		if !ok {
			return stRaise
		}
		ci.cci = cinfoNew
		ir := p.irep
		n := int(ir.Nregs)
		if n < 4 {
			n = 4
		}
		c.stackExtend(ci.base, n)
		if cc.initSkip {
			if pos := argc + 2; int(ir.Nlocals) > pos {
				clear(c.stack[ci.base+pos : ci.base+int(ir.Nlocals)])
			}
			ci.pc = 1
		}
		return stJump
	case 2:
		obj := mrb.allocObject(klass)
		base := c.cis[c.ci].base + a
		c.stack[base] = obj
		c.stack[base+argc+1] = nilValue
		ci, ok := mrb.pushFrame(a, cc.initOwner, nil, cc.initM.name, argc)
		if !ok {
			return stRaise
		}
		c.stackExtend(ci.base, argc+2)
		mrb.callGo(cc.initM.Func, obj)
		if mrb.exc != nil {
			return stRaise
		}
		mrb.cipop()
		mrb.c.stack[base] = obj
		return stNext
	case 3:
		st := mrb.aot
		if st.depth >= aotMaxDepth || mrb.intr.Load() != 0 {
			if err := mrb.aotEnterSlow(st); err != nil {
				mrb.exc = mrb.errExc(err)
				return stRaise
			}
		}
		obj := mrb.allocObject(klass)
		base := c.cis[c.ci].base + a
		am := cc.initM.aot
		st.depth++
		var err error
		switch {
		case argc == 0 && am.fn0 != nil:
			_, err = am.fn0(mrb, obj, nilValue, am.cx)
		case argc == 1 && am.fn1 != nil:
			_, err = am.fn1(mrb, obj, nilValue, am.cx, c.stack[base+1])
		case argc == 2 && am.fn2 != nil:
			_, err = am.fn2(mrb, obj, nilValue, am.cx, c.stack[base+1], c.stack[base+2])
		default:
			var args []Value
			if argc > 0 {
				args = c.stack[base+1 : base+1+argc]
			}
			mrb.setEnterKw(args, false)
			_, err = am.fn(mrb, obj, args, nilValue, am.cx, nil)
		}
		st.depth--
		if err != nil {
			if mrb.exc == nil {
				mrb.exc = mrb.errExc(err)
			}
			return stRaise
		}
		mrb.c.stack[mrb.c.cis[mrb.c.ci].base+a] = obj
		return stNext
	}
	return invokeGo(mrb, cc0, a, recv)
}

// invokeAttrReader runs an attr_reader in place: no frame (mruby's attr
// accessor fast path in OP_SEND).
func invokeAttrReader(mrb *MrbState, cc *callCache, a int, recv Value) int {
	c := mrb.c
	if cc.ext == nil {
		cc.ext = &siteExt{}
	}
	c.stack[c.cis[c.ci].base+a] = mrb.getIV(&cc.ext.ivc, recv, cc.m.attr)
	return stNext
}

// invokeAttrWriter runs an attr_writer in place; the call's value is the
// argument.
func invokeAttrWriter(mrb *MrbState, cc *callCache, a int, recv Value) int {
	c := mrb.c
	base := c.cis[c.ci].base + a
	v := c.stack[base+1]
	if cc.ext == nil {
		cc.ext = &siteExt{}
	}
	if err := mrb.setIV(&cc.ext.ivc, recv, cc.m.attr, v); err != nil {
		mrb.exc = mrb.errExc(err)
		return stRaise
	}
	c.stack[base] = v
	return stNext
}

// invokeProcCall runs Proc#call, #[], #yield, or #=== for a bytecode proc
// (or a native curried Proc) directly in the current VM loop.
func invokeProcCall(mrb *MrbState, cc *callCache, a int, recv Value) int {
	if recv.Type() != MrbTTProc {
		return invokeGo(mrb, cc, a, recv)
	}
	p := recv.proc()
	c := mrb.c
	argc := int(cc.argc)
	if cp := p.curry; cp != nil {
		g := len(cp.given)
		total := g + argc
		base := c.cis[c.ci].base + a
		if total < cp.arity {
			combined := make([]Value, total)
			copy(combined, cp.given)
			copy(combined[g:], c.stack[base+1:base+1+argc])
			c.stack[base] = mrb.newCurriedProc(cp.orig, cp.arity, combined)
			return stNext
		}
		orig := cp.orig
		if total >= callMaxArgs || orig.irep == nil || orig.isGo() || orig.symMid != 0 || orig.aot != nil || orig.snapshot != nil {
			return invokeGo(mrb, cc, a, recv)
		}
		n := int(orig.irep.Nregs)
		if n < total+2 {
			n = total + 2
		}
		if n < 4 {
			n = 4
		}
		c.stackExtend(base, n)
		regs := c.stack[base:]
		copy(regs[1+g:1+total], regs[1:1+argc])
		copy(regs[1:1+g], cp.given)
		p = orig
		argc = total
	}
	if p.irep == nil || p.isGo() || p.symMid != 0 || p.aot != nil || p.snapshot != nil {
		return invokeGo(mrb, cc, a, recv)
	}
	if lazyCheck {
		checkLive(p)
	}
	var mid MrbSym
	if p.env != nil {
		mid = p.env.mid
	}
	ci, ok := mrb.pushFrame(a, p.targetClass(), p, mid, argc)
	if !ok {
		return stRaise
	}
	ir := p.irep
	n := int(ir.Nregs)
	if n < argc+2 {
		n = argc + 2
	}
	if n < 4 {
		n = 4
	}
	c.stackExtend(ci.base, n)
	regs := c.stack[ci.base:]
	regs[0] = procSelf(p)
	if nl := int(ir.Nlocals); nl > argc+1 {
		clear(regs[argc+1 : nl])
	} else {
		regs[argc+1] = nilValue
	}
	cd := ir.decoded(mrb)
	ci.cd = cd
	pc := 0
	if m1 := int(cd.sc.reqOnly); m1 >= 0 {
		switch {
		case argc == m1:
			pc = 1
		case p.strict():
			// let OP_ENTER raise ArgumentError
		case argc < m1:
			if argc != 1 || regs[1].Type() != MrbTTArray {
				clear(regs[argc+1 : m1+2])
				ci.n = uint8(m1)
				pc = 1
			}
		default:
			clear(regs[m1+1 : argc+1])
			ci.n = uint8(m1)
			pc = 1
		}
	}
	ci.pc = pc
	return stJump
}

// callGoPlain runs a plain frameless Go method (no special dispatch switch),
// keeping its stack frame tiny.
func (mrb *MrbState) callGoPlain(site *callCache, regs []Value, ra int) (Value, bool) {
	if rbProfEnabled {
		rbProfPoll(mrb)
	}
	recv := regs[ra]
	cid := mrb.classIDInline(recv)
	if cid == 0 {
		cid = classIDOf(mrb.ClassOf(recv))
	}
	if site.classID != cid || cid == 0 || site.serial != site.cls.serial {
		return nilValue, false
	}
	c := mrb.c
	saved := mrb.fl
	mrb.fl = framelessCall{c: c, ci: c.ci, args: regs[ra+1 : ra+1+int(site.argc)], mid: site.mid, active: true}
	res := mrb.callGoFrameless(site.m.Func, recv, site.mid)
	mrb.fl = saved
	return res, true
}

// callGoSpecial runs a frameless Go method with a special builtin fast path
// for a SEND/SSEND site whose cache matches the receiver (hit).
func (mrb *MrbState) callGoSpecial(site *callCache, regs []Value, ra int) (Value, bool) {
	if rbProfEnabled {
		rbProfPoll(mrb)
	}
	recv := regs[ra]
	cid := mrb.classIDInline(recv)
	if cid == 0 {
		cid = classIDOf(mrb.ClassOf(recv))
	}
	if site.classID != cid || cid == 0 || site.serial != site.cls.serial {
		return nilValue, false
	}
	cls := site.cls
	switch site.m.special {
	case methodObjNot:
		return BoolValue(!recv.Truthy()), true
	case methodObjNilP:
		return BoolValue(recv.IsNil()), true
	case methodObjEqual, methodIdentityEql:
		return BoolValue(recv.Identical(regs[ra+1])), true
	case methodObjNotEqual:
		// identity while the receiver's == is BasicObject's; any other ==
		// runs through the normal invoker
		if m, _ := mrb.FindMethod(cls, mrb.sym.eq); m.special == methodObjEqual {
			return BoolValue(!recv.Identical(regs[ra+1])), true
		}
	case methodObjIsA:
		kc := regs[ra+1].Class()
		if kc == nil {
			mrb.Raise(mrb.typeError, "class or module required")
			return nilValue, true
		}
		return BoolValue(mrb.IsKindOf(recv, kc)), true
	case methodObjClass:
		return mrb.ObjClass(recv).Value(), true
	case methodModEqq:
		return BoolValue(mrb.IsKindOf(regs[ra+1], recv.class())), true
	case methodHashAref:
		if recv.Type() == MrbTTHash {
			h := recv.hash()
			// Mixed keys or a default proc can run Ruby. Use the normal
			// invoker for those calls and look up the key only once.
			if h.kind != hashMixed && h.defProcID == 0 {
				if v, ok := h.get(mrb, regs[ra+1]); ok {
					return v, true
				}
				if mrb.exc != nil {
					return nilValue, true
				}
				return h.ifnone, true
			}
		}
	case methodHashDig:
		if argc := int(site.argc); argc > 0 && (recv.Type() == MrbTTHash || recv.Type() == MrbTTArray) {
			cur := recv
			args := regs[ra+1 : ra+1+argc]
			ok := true
			for i := 0; i < argc; i++ {
				if i > 0 && cur.IsNil() {
					return nilValue, true
				}
				key := args[i]
				if cur.Type() == MrbTTHash && mrb.ClassOf(cur) == mrb.hashClass {
					h := cur.hash()
					if h.kind != hashMixed && h.defProcID == 0 {
						v, found := h.get(mrb, key)
						if mrb.exc != nil {
							return nilValue, true
						}
						if found {
							cur = v
						} else {
							cur = h.ifnone
						}
						continue
					}
					ok = false
					break
				}
				if cur.Type() == MrbTTArray && mrb.ClassOf(cur) == mrb.arrayClass && key.IsInt() {
					idx := key.Int()
					el := cur.ary().slice()
					if idx < 0 {
						idx += int64(len(el))
					}
					if idx < 0 || idx >= int64(len(el)) {
						cur = nilValue
					} else {
						cur = el[idx]
					}
					continue
				}
				ok = false
				break
			}
			if ok {
				return cur, true
			}
		}
	case methodAryMin, methodAryMax:
		if site.argc == 0 && recv.Type() == MrbTTArray && mrb.ClassOf(recv) == mrb.arrayClass {
			if v, ok := mrb.aryExtremeFast(recv.ary().slice(), site.m.special == methodAryMin); ok {
				return v, true
			}
		}
	case methodIntAnd:
		if recv.IsInt() && regs[ra+1].IsInt() {
			return IntValue(recv.Int() & regs[ra+1].Int()), true
		}
	case methodIntOr:
		if recv.IsInt() && regs[ra+1].IsInt() {
			return IntValue(recv.Int() | regs[ra+1].Int()), true
		}
	case methodIntXor:
		if recv.IsInt() && regs[ra+1].IsInt() {
			return IntValue(recv.Int() ^ regs[ra+1].Int()), true
		}
	case methodRangeMin:
		if site.argc == 0 && recv.Type() == MrbTTRange {
			r := recv.rng()
			b, e := r.beg, r.end
			if b.IsInt() && e.IsInt() {
				if b.Int() > e.Int() || (b.Int() == e.Int() && r.excl) {
					return nilValue, true
				}
				return b, true
			}
			if b.IsFloat() && e.IsFloat() {
				bf, ef := b.Float(), e.Float()
				if bf == bf && ef == ef {
					if bf > ef || (bf == ef && r.excl) {
						return nilValue, true
					}
					return b, true
				}
			}
		}
	case methodHashKeyP:
		if recv.Type() == MrbTTHash && recv.hash().kind != hashMixed {
			_, found := recv.hash().get(mrb, regs[ra+1])
			return BoolValue(found), true
		}
	case methodHashEmptyP:
		if recv.Type() == MrbTTHash {
			return BoolValue(recv.hash().nlive == 0), true
		}
	case methodStrEmptyP:
		if recv.Type() == MrbTTString {
			return BoolValue(len(recv.str().bytes()) == 0), true
		}
	case methodStrToS:
		if cls == mrb.stringClass {
			return recv, true
		}
	case methodStrEq:
		// a non-String argument may answer through to_str (strEqOther)
		if o := regs[ra+1]; recv.Type() == MrbTTString && o.Type() == MrbTTString {
			return BoolValue(strEqual(recv.str(), o.str())), true
		}
	case methodAryEmptyP:
		if recv.Type() == MrbTTArray {
			return BoolValue(len(recv.ary().slice()) == 0), true
		}
	case methodAryAref:
		if recv.Type() == MrbTTArray && site.argc == 1 && regs[ra+1].IsInt() {
			a := recv.ary().slice()
			idx := int(regs[ra+1].Int())
			if idx < 0 {
				idx += len(a)
			}
			if idx < 0 || idx >= len(a) {
				return nilValue, true
			}
			return a[idx], true
		}
	case methodSymName:
		if recv.IsSym() {
			return mrb.fstring(mrb.Name(recv.Sym())), true
		}
	case methodOrubyRelit:
		arg := regs[ra+1]
		if arg.Type() == MrbTTInteger && arg&1 == 1 {
			// ids past 65536 (the hashed site ids of a bundle's files) are
			// in the Hash: the method looks there (kernelOrubyRelit)
			if idx := int(arg.Int()); idx >= 0 && idx < 65536 {
				if idx < len(mrb.relitVals) && mrb.relitVals[idx] != 0 {
					return mrb.relitVals[idx], true
				}
				return nilValue, true
			}
		}
	case methodOrubyKwsplat:
		arg := regs[ra+1]
		if arg.Type() == MrbTTHash {
			return arg, true
		}
		if arg.IsNil() {
			return mrb.HashNew(), true
		}
	case methodOrubyLiteralFreeze:
		str := regs[ra+1]
		if b := str.basic(); b != nil {
			b.frozen = true
		}
		return str, true
	case methodArySize:
		if recv.Type() == MrbTTArray {
			return IntValue(int64(len(recv.ary().slice()))), true
		}
	case methodHashSize:
		if recv.Type() == MrbTTHash {
			return IntValue(int64(recv.hash().nlive)), true
		}
	case methodObjInstanceOf:
		if site.argc == 1 {
			return BoolValue(mrb.ObjClass(recv) == regs[ra+1].Class()), true
		}
	case methodKernelArray:
		if site.argc == 1 && regs[ra+1].Type() == MrbTTArray {
			return regs[ra+1], true
		}
	case methodKernelHash:
		if site.argc == 1 && regs[ra+1].Type() == MrbTTHash {
			return regs[ra+1], true
		}
	case methodFloatPow:
		arg := regs[ra+1]
		if recv.IsFloat() && (arg.IsFloat() || arg.IsInt()) {
			x, y := recv.Float(), arg.Float()
			if y == 2 {
				return FloatValue(x * x), true
			}
			if y == 0.5 && x > 0 {
				return FloatValue(math.Sqrt(x)), true
			}
			if y == -1 {
				return FloatValue(1 / x), true
			}
			if x >= 0 || y == math.Trunc(y) || math.IsNaN(y) || math.IsInf(x, 0) {
				return FloatValue(math.Pow(x, y)), true
			}
		}
	case methodFloatDivmod:
		arg := regs[ra+1]
		if recv.IsFloat() && (arg.IsFloat() || arg.IsInt()) {
			return mrb.floatDivmod(recv.Float(), arg.Float()), true
		}
	}
	c := mrb.c
	saved := mrb.fl
	mrb.fl = framelessCall{c: c, ci: c.ci, args: regs[ra+1 : ra+1+int(site.argc)], mid: site.mid, active: true}
	res := mrb.callGoFrameless(site.m.Func, recv, site.mid)
	mrb.fl = saved
	return res, true
}
