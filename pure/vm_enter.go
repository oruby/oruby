// Argument layout.
// Port of: src/vm.c (vm_op_enter, OP_ARGARY, OP_APOST, OP_BLKPUSH)

package pure

import "strconv"

// enterKwpos is the register of the keyword dictionary, from the frame's
// OP_ENTER (enter_kwpos).
func enterKwpos(ir *Irep) int {
	if len(ir.Iseq) < 4 || Opcode(ir.Iseq[0]) != OpENTER {
		return 1
	}
	a := MrbAspec(uint32(ir.Iseq[1])<<16 | uint32(ir.Iseq[2])<<8 | uint32(ir.Iseq[3]))
	return a.req() + a.opt() + a.rest() + a.post() + 1
}

// vmBlkpush reads the block of the method frame `lv` levels out
// (OP_BLKPUSH, 16=m5:r1:m5:d1:lv4).
func (mrb *MrbState) vmBlkpush(ci *CallInfo, regs []Value, b uint16) (Value, error) {
	m1 := int(b>>11) & 0x3f
	r := int(b>>10) & 1
	m2 := int(b>>5) & 0x1f
	kd := int(b>>4) & 1
	lv := int(b) & 0xf
	off := m1 + r + m2 + kd
	var v Value
	if lv == 0 {
		v = regs[1+off]
	} else {
		e := uvenv(ci, lv-1)
		if e == nil || e.n <= off+1 {
			return nilValue, mrb.errorf(mrb.localJumpError, "no block given (yield)")
		}
		v = e.get(1 + off)
	}
	if v.IsNil() {
		return nilValue, mrb.errorf(mrb.localJumpError, "no block given (yield)")
	}
	return v, nil
}

// vmArgary implements OP_ARGARY: the arguments of the method frame `lv`
// levels out, for a zsuper.
func (mrb *MrbState) vmArgary(ci *CallInfo, regs []Value, a int, b uint16) error {
	m1 := int(b>>11) & 0x3f
	r := int(b>>10) & 1
	m2 := int(b>>5) & 0x1f
	kd := int(b>>4) & 1
	lv := int(b) & 0xf
	if tc, mid := superScope(ci); mid == 0 || tc == nil {
		return mrb.errorf(mrb.noMethodError, "super called outside of method")
	}
	var e *REnv
	if lv != 0 {
		e = uvenv(ci, lv-1)
		if e == nil || e.n <= m1+r+m2+kd+1 {
			return mrb.errorf(mrb.noMethodError, "super called outside of method")
		}
	}
	get := func(i int) Value {
		if e != nil {
			return e.get(1 + i)
		}
		return regs[1+i]
	}
	// the arguments in one slice of the exact size (AryNewFrom keeps it)
	var rest []Value
	var front []Value
	if r != 0 {
		v := get(m1)
		if v.Type() != MrbTTArray {
			// the method assigned another value to *rest. Its to_a is Ruby
			// code, which may move the stack and assign to the parameters:
			// the ones in front are read before it, as MRI does
			for i := 0; i < m1; i++ {
				front = append(front, get(i))
				mrb.GCProtect(front[i])
			}
			var err error
			if v, err = mrb.splat(v); err != nil {
				return err
			}
			mrb.GCProtect(v)
			regs = mrb.c.stack[ci.base:]
		}
		rest = v.ary().slice()
	}
	out := make([]Value, 0, m1+len(rest)+m2)
	if front != nil {
		out = append(out, front...)
	} else {
		for i := 0; i < m1; i++ {
			out = append(out, get(i))
		}
	}
	out = append(out, rest...)
	for i := 0; i < m2; i++ {
		out = append(out, get(m1+r+i))
	}
	ary := mrb.AryNewFrom(out)
	if kd != 0 {
		k, blk := get(m1+r+m2), get(m1+r+m2+1)
		if k.IsNil() {
			// the method got no keywords (vmEnter leaves nil): super is
			// passed a packed, empty Hash
			k = newHash(mrb).Value()
		}
		regs[a] = ary
		regs[a+1] = k
		regs[a+2] = blk
	} else {
		blk := get(m1 + r + m2)
		regs[a] = ary
		regs[a+1] = blk
	}
	return nil
}

// kwGivenEmpty reports whether the call passed keywords that turned out to be none
// (m(**{})): not an argument to a method without keywords.
func (mrb *MrbState) kwGivenEmpty(ci *CallInfo, regs []Value) bool {
	kd := regs[mrb.kwIndex(ci)]
	return kd.Type() == MrbTTHash && kd.hash().size() == 0
}

// argnumErrorKeywords is the count error of a method with required keywords:
// "wrong number of arguments (given 1, expected 0; required keyword: a)".
func (mrb *MrbState) argnumErrorKeywords(argc, lo, hi int, rest bool, req []Value) error {
	want := strconv.Itoa(lo)
	if rest {
		want += "+"
	} else if hi > lo {
		want += ".." + strconv.Itoa(hi)
	}
	syms := make([]MrbSym, len(req))
	for i, k := range req {
		syms[i] = k.Sym()
	}
	return mrb.errorf(mrb.argumentError, "wrong number of arguments (given %d, expected %s%s)", argc, want, mrb.requiredNote(syms))
}

// vmEnter lays the arguments of the current frame out as the method's
// aspec says (vm_op_enter).
func (mrb *MrbState) vmEnter(ci *CallInfo, a MrbAspec) error {
	c := mrb.c
	ir := ci.proc.irep
	c.stackExtend(ci.base, int(ir.Nregs))
	regs := c.stack[ci.base:]
	argc := int(ci.n)
	m1 := a.req()
	if a&1 != 0 {
		// an &blk parameter: the block becomes a local Ruby code can keep,
		// unless the method only hands it on (code.go blockParamSafe)
		if blk := regs[ciBidx(ci)]; blk.Type() == MrbTTProc && !mrb.blockParamSafe(ir) {
			mrb.noteEscape(blk, "&blk param", ci.mid)
			escapeValue(blk)
		}
	}

	// fast path: required arguments only
	if a&^0x7c0001 == 0 && argc < 15 && ci.proc.strict() && !(ci.kw && mrb.kwGivenEmpty(ci, regs)) {
		given := argc
		if ci.kw {
			given++
		}
		if given != m1 {
			return mrb.argnumError(given, m1)
		}
		pos := m1 + 2
		if int(ir.Nlocals) > pos {
			clear(regs[pos:ir.Nlocals])
		}
		return nil
	}
	// fast path for a block taking required parameters only: missing ones
	// are nil, extra ones dropped, no copy of the arguments. A single Array
	// given to a block with two or more parameters is spread over them
	// (`|k, v|`), which the general path does.
	if a&^0x7c0001 == 0 && argc < 15 && !ci.kw && !(m1 > 1 && argc == 1 && regs[1].Type() == MrbTTArray) {
		blk := regs[argc+1]
		if argc < m1 {
			clear(regs[argc+1 : m1+1])
		}
		regs[m1+1] = blk
		ci.n = uint8(m1)
		pos := m1 + 2
		if int(ir.Nlocals) > pos {
			clear(regs[pos:ir.Nlocals])
		}
		return nil
	}

	o, r, m2 := a.opt(), a.rest(), a.post()
	kd := 0
	if a.key() > 0 || a.kdict() != 0 {
		kd = 1
	}
	ln := m1 + o + r + m2
	blk := regs[ciBidx(ci)]
	if a.noblock() && !blk.IsNil() {
		return mrb.errorf(mrb.argumentError, "no block accepted")
	}
	kdict := nilValue
	// kwFresh before ruby2_keywords below may take a positional Hash
	kwFresh := ci.kw && ci.kwFresh
	if ci.kw {
		kdict = regs[mrb.kwIndex(ci)]
	}
	if kd == 0 {
		if kdict.Type() == MrbTTHash && kdict.hash().size() > 0 {
			if ci.proc != nil && ci.proc.r2kw {
				kdict.basic().flags |= hashFlagRuby2Kw
			}
			switch {
			case argc < 14:
				regs[argc+1] = kdict
				ci.n++
				argc++
			case argc == 14:
				regs[1] = mrb.AryNewFrom(regs[1 : argc+2])
				argc = 15
				ci.n = 15
			default:
				mrb.aryPushVal(mrb.ary(regs[1]), kdict)
			}
		}
		kdict = nilValue
		ci.kw = false
	}

	argv := regs[1:]
	packed := false
	if argc == 15 {
		argv = regs[1].ary().slice()
		argc = len(argv)
		packed = true
	}
	if ci.proc.strict() {
		if argc < m1+m2 || (r == 0 && argc > ln) {
			if a.kdict() != 0 && ci.kw && irepNoKeywords(mrb, ir) {
				return mrb.errorf(mrb.argumentError, "no keywords accepted")
			}
			if a.key() != 0 {
				if req := requiredKeywords(mrb, ir); len(req) != 0 {
					return mrb.argnumErrorKeywords(argc, m1+m2, ln, r != 0, req)
				}
			}
			if r != 0 || o > 0 {
				hi := ln
				if r != 0 {
					hi = -1
				}
				return mrb.argnumErrorRange(argc, m1+m2, hi)
			}
			return mrb.argnumError(argc, m1+m2)
		}
	} else if ln > 1 && (m1+m2 > 0 || o > 1) && argc == 1 && // not |a=1, *b|
		argv[0].Type() == MrbTTArray && !(ci.kw && kd == 1) {
		argv = argv[0].ary().slice()
		argc = len(argv)
		packed = true
	}
	// src aliases the registers being written when the arguments are not
	// packed (argv is regs[1:]). No copy: each move below is a copy() (safe
	// on overlap) done before anything is written over its source (the rest
	// Array is a copy, and the clears follow the moves). Packed arguments
	// live in an Array's storage, not in regs.
	src := argv[:argc]
	_ = packed

	if argc < ln {
		mlen := m2
		if argc < m1+m2 {
			if m1 < argc {
				mlen = argc - m1
			} else {
				mlen = 0
			}
		}
		head := argc - mlen
		copy(regs[1:], src[:head])
		if argc < m1 {
			clear(regs[argc+1 : m1+1])
		}
		if mlen > 0 {
			copy(regs[ln-m2+1:], src[argc-mlen:])
		}
		if mlen < m2 {
			clear(regs[ln-m2+mlen+1 : ln+1])
		}
		// unfilled optionals stay for their initializers; clear them
		if head < m1+o {
			lo := head + 1
			if lo < m1+1 {
				lo = m1 + 1
			}
			if lo <= m1+o {
				clear(regs[lo : m1+o+1])
			}
		}
		if r != 0 {
			if m1+o < len(ir.Lv) && ir.Lv[m1+o] == mrb.sym.anonRest {
				regs[m1+o+1] = mrb.emptyRestAry()
			} else {
				regs[m1+o+1] = mrb.AryNew()
			}
		}
		if o > 0 && argc > m1+m2 {
			ci.pc = mrb.skipOptInit(ir, ci.pc, argc-m1-m2)
		}
	} else {
		copy(regs[1:], src[:m1+o])
		rnum := 0
		if r != 0 {
			// rnum >= 1 here (argc >= ln), so the posts start past R[m1+o+1]
			rnum = argc - m1 - o - m2
			regs[m1+o+1] = mrb.AryNewFrom(src[m1+o : m1+o+rnum])
		}
		if m2 > 0 && argc-m2 > m1 {
			copy(regs[m1+o+r+1:], src[m1+o+rnum:m1+o+rnum+m2])
		}
		ci.pc = mrb.skipOptInit(ir, ci.pc, o)
	}

	kwPos := ln + kd
	blkPos := kwPos + 1
	regs[blkPos] = blk
	if kd != 0 {
		if kdict.IsNil() {
			// no keywords given: KARG, KEY_P and KEYEND take nil as an
			// empty Hash; only a **rest parameter needs a Hash of its own
			if a.kdict() != 0 {
				if kwPos-1 < len(ir.Lv) && ir.Lv[kwPos-1] == mrb.sym.anonKwrest {
					kdict = mrb.emptyKwHash()
				} else {
					kdict = newHash(mrb).Value()
				}
			}
		} else if !kwFresh {
			// the callee deletes keys as it reads them (OP_KARG): a Hash
			// the caller may hold (**h, from Go) is copied; one packed for
			// this call (CallInfo.kwFresh) is consumed in place
			kdict = mrb.hashDup(kdict)
		}
		regs[kwPos] = kdict
		ci.kw = true
	}
	if ln < callMaxArgs {
		ci.n = uint8(ln)
	} else {
		ci.n = callMaxArgs
	}
	if int(ir.Nlocals) > blkPos+1 {
		clear(regs[blkPos+1 : ir.Nlocals])
	}
	return nil
}

// vmApost implements OP_APOST: *R[a],R[a+1]..R[a+c] = R[a][pre..].
func (mrb *MrbState) vmApost(v Value, regs []Value, pre, post int) Value {
	var src []Value
	if v.Type() == MrbTTArray {
		src = append([]Value(nil), v.ary().slice()...)
	} else {
		src = []Value{v}
	}
	n := len(src)
	var rest Value
	if n > pre+post {
		rest = mrb.AryNewFrom(src[pre : n-post])
		for i := 0; i < post; i++ {
			regs[1+i] = src[n-post+i]
		}
	} else {
		rest = mrb.AryNew()
		i := 0
		for ; i+pre < n; i++ {
			regs[1+i] = src[pre+i]
		}
		for ; i < post; i++ {
			regs[1+i] = nilValue
		}
	}
	return rest
}

// skipOptInit moves pc past the initializers of the n optional parameters
// the caller supplied: OP_ENTER is followed by one 3-byte OP_JMP per
// optional parameter (vm.c: ci->pc += n*3), counted here in bytes and
// converted back to an instruction index.
func (mrb *MrbState) skipOptInit(ir *Irep, pc, n int) int {
	if n == 0 {
		return pc
	}
	cd := mrb.irepCode(ir)
	return cd.indexAt(cd.byteAddr(pc) + n*3)
}

// emptyKwHash is mrb.emptyKw, made on first use.
func (mrb *MrbState) emptyKwHash() Value {
	if mrb.emptyKw == 0 {
		h := newHash(mrb)
		h.frozen = true
		mrb.emptyKw = h.Value()
		mrb.pinNursery(mrb.emptyKw)
	}
	return mrb.emptyKw
}

// emptyRestAry is mrb.emptyRest, made on first use.
func (mrb *MrbState) emptyRestAry() Value {
	if mrb.emptyRest == 0 {
		v := mrb.AryNew()
		v.basic().frozen = true
		mrb.emptyRest = v
		mrb.pinNursery(v)
	}
	return mrb.emptyRest
}
