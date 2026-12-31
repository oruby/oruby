// Method and block calls from bytecode.
// Port of: src/vm.c (OP_SEND, OP_SUPER, OP_BLKCALL, vm_call_proc, prepare_missing)

package pure

import (
	"slices"
	"strings"
)

// send kinds: how a call site was written, for visibility checks.
const (
	sendNormal = iota // recv.m (SEND*)
	sendSelf          // m / self.m (SSEND*, SUPER): private allowed
	sendOp            // an operator instruction's fallback
	sendCaseEq        // __oruby_case_equal -> === ignoring visibility
)

// vmSend calls method mid on R[a] with the argument layout cc (n | k<<4)
// (OP_SEND & co., L_SENDB_SYM).
func (mrb *MrbState) vmSend(kind int, a int, mid MrbSym, cc uint16, withBlock bool, site *callCache) int {
	if mid == mrb.sym.orubyCaseEqual {
		kind = sendCaseEq
		mid = mrb.sym.eqq
	}
	if callProfEnabled {
		c := mrb.c
		regs := c.stack[c.cis[c.ci].base+a:]
		cls := mrb.ClassOf(regs[0])
		mrb.callProfCount(cls, mid)
		if n, nk := int(cc&0xf), int(cc>>4)&0xf; nk > 0 {
			mrb.callProfShape(cls, mid, callProfKw)
			if nk < callMaxArgs {
				mrb.callProfVMKw(cls, mid)
			}
		} else if n > 0 && n < callMaxArgs && regs[n].Type() == MrbTTHash {
			mrb.callProfShape(cls, mid, callProfOptHash)
		}
	}
	if rbProfEnabled {
		// before the cached paths, which return without vmSendFrom: every
		// send, cached or not, can take the sample (inline sends in the
		// VM loop poll where they push their frame)
		rbProfPoll(mrb)
	}
	if site.picked && (!mrb.hasRefinements || len(mrb.c.CI().refinementScope()) == 0) {
		c := mrb.c
		recv := c.stack[c.cis[c.ci].base+a]
		cid := mrb.classIDInline(recv)
		if cid == 0 {
			cid = classIDOf(mrb.ClassOf(recv))
		}
		if site.classID == cid && cid != 0 && site.serial == site.cls.serial {
			if site.invoke != nil {
				return site.invoke(mrb, site, a, recv)
			}
		} else if site.ext != nil && site.ext.picLen > 0 {
			for i := uint8(0); i < site.ext.picLen; i++ {
				e := &site.ext.pic[i]
				if e.classID == cid && cid != 0 && e.serial == e.cls.serial && e.mid == site.mid {
					swapPicEntry(site, e)
					if site.invoke != nil {
						return site.invoke(mrb, site, a, recv)
					}
					break
				}
			}
		}
	}
	return mrb.vmSendFrom(kind, a, mid, cc, withBlock, nil, site)
}

// splatKeywords splits the arguments of a call written f(*args): a last Hash
// that a ruby2_keywords method marked is passed as keywords (a copy without
// the mark). Only the splat does this: f(args.last) passes the Hash itself.
func (mrb *MrbState) splatKeywords(args []Value) ([]Value, Value, bool) {
	if !endsInMarkedKw(args) {
		return args, nilValue, false
	}
	n := len(args) - 1
	return args[:n:n], mrb.hashDup(args[n]), true
}

func endsInMarkedKw(args []Value) bool {
	if len(args) == 0 {
		return false
	}
	h := args[len(args)-1]
	return h.Type() == MrbTTHash && h.basic().flags&hashFlagRuby2Kw != 0
}

func (mrb *MrbState) vmSendFrom(kind int, a int, mid MrbSym, cc uint16, withBlock bool, superFrom *RClass, site *callCache) int {
	if rbProfEnabled {
		rbProfPoll(mrb)
	}
	c := mrb.c
	ci := c.cis[c.ci]
	regs := c.stack[ci.base:]
	origCC := cc
	var bidx, n, nk, kidx int
	kwFresh := false
	if cc < callMaxArgs {
		bidx = a + int(cc) + 1
	} else {
		n = int(cc & 0xf)
		nk = int(cc>>4) & 0xf
		if n == callMaxArgs && nk == 0 {
			// f(*args): a ruby2_keywords Hash at the end is the keywords
			if rest, kw, ok := mrb.splatKeywords(regs[a+1].ary().slice()); ok {
				c.stackExtend(ci.base, a+5)
				regs = c.stack[ci.base:]
				regs[a+3] = regs[a+2]
				regs[a+1], regs[a+2] = mrb.AryNewFrom(slices.Clone(rest)), kw
				nk = callMaxArgs
				cc |= callMaxArgs << 4
				kwFresh = true
			}
		}
		bidx = a + bidxOf(n, nk)
		kidx = a + 1
		if n == callMaxArgs {
			kidx++
		} else {
			kidx += n
		}
		if nk == callMaxArgs {
			if regs[kidx].Type() != MrbTTHash {
				v, err := mrb.convertType(regs[kidx], MrbTTHash, "Hash", "to_hash")
				if err != nil {
					mrb.exc = mrb.errExc(err)
					return stRaise
				}
				regs = c.stack[ci.base:]
				regs[kidx] = v
			}
		}
	}
	var blk *RProc
	if !withBlock {
		regs[bidx] = nilValue
	} else {
		bv := regs[bidx]
		if !bv.IsNil() && bv.Type() != MrbTTProc {
			v, err := mrb.toProc(bv)
			if err != nil {
				mrb.exc = mrb.errExc(err)
				return stRaise
			}
			regs = c.stack[ci.base:]
			regs[bidx] = v
			bv = v
		}
		if bv.Type() == MrbTTProc {
			blk = bv.proc()
		}
	}

	recv := regs[a]
	var cls *RClass
	if superFrom != nil {
		cls = superFrom
	} else {
		cls = mrb.ClassOf(recv)
	}
	scope := ci.refinementScope()
	var m Method
	var owner *RClass
	if len(scope) != 0 {
		var skip *RClass
		if superFrom != nil && ci.tc != nil && ci.tc.refinedTarget != nil {
			skip = ci.tc
		}
		m, owner = lookupRefinedMethod(scope, cls, mid, skip)
	} else {
		m, owner = mrb.lookupAt(site, cls, mid)
	}
	unpacked := false
	if nk > 0 && nk < callMaxArgs {
		// literal k: v pairs: a bytecode method with declared keywords takes
		// them without a Hash (CallInfo.kwbuf); anything else gets a Hash
		// packed for this call
		blkv := regs[bidx]
		if mrb.kwUnpackTarget(m, kind) {
			unpacked = true
			mrb.kwScratch = append(mrb.kwScratch[:0], regs[kidx:kidx+2*nk]...)
			cc = uint16(n)
			bidx = a + bidxOf(n, 0) // n == 15: one packed positional Array
		} else {
			kwFresh = true
			h := newHashCap(mrb, nk)
			for i := 0; i < nk; i++ {
				h.set(mrb, regs[kidx+2*i], regs[kidx+2*i+1])
			}
			regs = c.stack[ci.base:]
			regs[kidx] = h.Value()
			cc = uint16(n) | callMaxArgs<<4
			bidx = a + bidxOf(n, callMaxArgs)
		}
		regs[bidx] = blkv
	}
	if site != nil && superFrom == nil && len(scope) == 0 && !site.picked {
		// the site holds this lookup now: choose its fast path once (from
		// the call as written: a keyword call takes no fast path)
		if inv := mrb.pickIdiomInvoker(site.cls, kind, mid, origCC, withBlock, m); inv != nil {
			site.invoke = inv
			site.skipEnter = false
			site.argc = uint8(origCC)
			site.inlineKind = inlineNone
			site.leaf = false
		} else if !withBlock && origCC < callMaxArgs && m.Proc != nil && m.Proc.snapshot != nil && m.Proc.snapshot.spec != nil &&
			int(origCC) >= m.Proc.snapshot.minArity && int(origCC) <= m.Proc.snapshot.maxArity && (m.Vis == VisPublic || kind == sendSelf) {
			site.invoke = invokeSnapshotSpec
			site.skipEnter = false
			site.argc = uint8(origCC)
			site.inlineKind = inlineNone
			site.leaf = false
		} else if withBlock && origCC < callMaxArgs && m.Proc != nil && m.Proc.snapshot != nil && m.Proc.snapshot.spec != nil &&
			m.Proc.snapshot.acceptsBlock && int(origCC) >= m.Proc.snapshot.minArity && int(origCC) <= m.Proc.snapshot.maxArity && (m.Vis == VisPublic || kind == sendSelf) {
			site.invoke = invokeSnapshotSpecBlock
			site.skipEnter = false
			site.argc = uint8(origCC)
			site.inlineKind = inlineNone
			site.leaf = false
		} else {
			site.invoke, site.skipEnter = mrb.pickInvoker(kind, origCC, withBlock, m)
			site.argc = uint8(origCC)
			site.leaf = false
			// with a block that is invokeIrepBlock, which SENDB does inline
			if site.invoke != nil && origCC < callMaxArgs && m.Proc != nil && m.Proc.irep != nil {
				site.inlineKind = inlineIrep
				site.cd = m.Proc.irep.decoded(mrb)
			} else if !withBlock && site.invoke != nil && m.special == methodAttrReader && origCC == 0 {
				if site.ext == nil {
					site.ext = &siteExt{}
				}
				site.inlineKind = inlineAttrReader
			} else if !withBlock && site.invoke != nil && m.special == methodAttrWriter && origCC == 1 {
				if site.ext == nil {
					site.ext = &siteExt{}
				}
				site.inlineKind = inlineAttrWriter
			} else if !withBlock && site.invoke != nil && m.frameless() {
				site.leaf = m.isLeaf()
				if m.special != methodPlain {
					site.inlineKind = inlineGoSpecial
				} else if origCC == 0 && m.isNoFL() {
					site.inlineKind = inlineGoNoFL
				} else {
					site.inlineKind = inlineGoPlain
				}
			} else {
				site.inlineKind = inlineNone
			}
		}
		site.picked = true
	}
	if nk > 0 && n < callMaxArgs && superFrom == nil && len(scope) == 0 && m.Defined() &&
		m.Proc != nil && m.Proc.snapshot != nil && m.Proc.snapshot.spec != nil &&
		m.Proc.snapshot.acceptsKw && n >= m.Proc.snapshot.minArity && n <= m.Proc.snapshot.maxArity &&
		(blk == nil || m.Proc.snapshot.acceptsBlock) &&
		(m.Vis == VisPublic || kind == sendSelf || (m.Vis == VisProtected && mrb.IsKindOf(ci.selfValue(c), realOwner(owner)))) {
		if val, ok := m.Proc.snapshot.spec(mrb, m.Proc, recv, regs[a+1:a+1+n], regs[kidx], blk); ok {
			if mrb.exc != nil {
				return stRaise
			}
			mrb.c.stack[ci.base+a] = val
			return stNext
		}
	}
	nci, ok := mrb.cipush(a, cinfoNone, owner, nil, blk, mid, cc)
	if !ok {
		return stRaise
	}
	nci.kwFresh = kwFresh
	if unpacked {
		nci.kwbuf = append(nci.kwbuf, mrb.kwScratch...)
		nci.nkw = uint8(nk)
	}
	if !m.Defined() {
		var err error
		m, owner, err = mrb.prepareMissing(nci, recv, mid, superFrom != nil)
		if err != nil {
			mrb.exc = mrb.errExc(err)
			if kind == sendSelf {
				_ = mrb.IVSet(objValue(mrb.exc), mrb.Intern("@private_call"), trueValue) // NoMethodError#private_call?
			}
			return stRaise
		}
		nci.tc = owner
	} else if kind != sendCaseEq && (m.Vis != VisPublic && kind == sendNormal || m.Vis != VisPublic && kind == sendOp && !recv.Identical(regs[0])) {
		if m.Vis == VisPrivate || !mrb.IsKindOf(ci.selfValue(c), realOwner(owner)) {
			// a call that breaks visibility goes to a method_missing written
			// in Ruby, as MRI's; the builtin one raises the NoMethodError below
			if mm, _ := mrb.FindMethod(mrb.ClassOf(recv), mrb.sym.methodMissing); mm.Defined() && mm.rubyCode() {
				var err error
				m, owner, err = mrb.prepareMissing(nci, recv, mid, false)
				if err != nil {
					mrb.exc = mrb.errExc(err)
					return stRaise
				}
				nci.tc = owner
				return mrb.vmInvoke(nci, m, recv)
			}
			mrb.exc = mrb.errExc(mrb.visibilityErr(recv, mid, m.Vis, mrb.frameArgs(nci)))
			return stRaise
		}
	}
	if m.name != 0 {
		nci.mid = m.name // an alias runs under its original name
	}
	return mrb.vmInvoke(nci, m, recv)
}

// kwUnpackTarget reports whether method m, sent as kind, takes literal
// keyword arguments without a Hash: a bytecode method (not Go, not
// compiled) whose OP_ENTER declares keywords and no **rest, reached
// without a visibility failure (which goes to method_missing with the
// arguments packed).
func (mrb *MrbState) kwUnpackTarget(m Method, kind int) bool {
	p := m.Proc
	if p == nil || p.irep == nil || p.isGo() || m.Func != nil || m.aot != nil || m.isUndef() || (p.snapshot != nil && p.snapshot.spec != nil) {
		return false
	}
	if m.Vis != VisPublic && kind != sendSelf && kind != sendCaseEq {
		return false
	}
	cd := p.irep.decoded(mrb)
	if len(cd.insns) == 0 || cd.insns[0].op() != OpENTER {
		return false
	}
	asp := cd.insns[0].aspec()
	return asp.key() > 0 && asp.kdict() == 0
}

// vmInvoke runs method m in the frame just pushed: a bytecode method
// becomes the current frame; a Go method runs to completion.
func (mrb *MrbState) vmInvoke(ci *CallInfo, m Method, recv Value) int {
	c := mrb.c
	if m.Proc != nil && !m.Proc.isGo() {
		p := m.Proc
		ci.proc, ci.cd = p, nil
		ir := p.irep
		n := int(ir.Nregs)
		if n < 4 {
			n = 4
		}
		c.stackExtend(ci.base, n)
		ci.pc = 0
		return stJump
	}
	fn := m.Func
	if fn == nil && m.Proc != nil {
		fn = m.Proc.fn
		ci.proc, ci.cd = m.Proc, nil
	}
	if m.Func != nil {
		if err := mrb.checkArgc(ci, m.Aspec, m.aot); err != nil {
			mrb.exc = mrb.errExc(err)
			return stRaise
		}
	}
	c.stackExtend(ci.base, ciBidx(ci)+1)
	res := mrb.callGo(fn, recv)
	if mrb.exc != nil {
		return stRaise
	}
	c = mrb.c
	cur := c.cis[c.ci]
	c.stack[cur.base] = res
	mrb.cipop()
	return stNext
}

// callGo runs a Go method directly (panics are caught at the vmExec boundary).
func (mrb *MrbState) callGo(fn MrbFuncV, self Value) Value {
	if rbProfEnabled {
		v := fn(mrb, self)
		rbProfPollGo(mrb, 0) // its frame is the top one
		return v
	}
	return fn(mrb, self)
}

// callGoFrameless is callGo for a Go method mid called without a frame.
func (mrb *MrbState) callGoFrameless(fn MrbFuncV, self Value, mid MrbSym) Value {
	if rbProfEnabled {
		v := fn(mrb, self)
		rbProfPollGo(mrb, mid)
		return v
	}
	return fn(mrb, self)
}

// callGoRecover runs a Go method from Go-to-Go dispatch, turning a Go panic into a Ruby exception.
func (mrb *MrbState) callGoRecover(fn MrbFuncV, self Value) (res Value) {
	defer func() {
		if r := recover(); r != nil {
			if re, ok := r.(*RubyError); ok {
				mrb.exc = re.exc
			} else {
				mrb.exc = mrb.goPanicExc(r).basic()
			}
			res = nilValue
		}
	}()
	return fn(mrb, self)
}

// checkArgc checks a Go method's argument count against its aspec
// (check_argument_count).
func (mrb *MrbState) checkArgc(ci *CallInfo, aspec MrbAspec, am *aotMethod) error {
	argc := mrb.ciArgc(ci)
	if ci.kw && aspec.key() == 0 && aspec.kdict() == 0 {
		kw := mrb.c.stack[ci.base+ciBidx(ci)-1]
		if kw.Type() != MrbTTHash || kw.hash().size() > 0 {
			argc++
		}
	}
	lo := aspec.req() + aspec.post()
	hi := lo + aspec.opt()
	if aspec.rest() != 0 {
		hi = -1
	}
	if argc < lo || (hi >= 0 && argc > hi) {
		if am != nil {
			// a compiled method: the errors of its own entry
			if ci.kw && strings.Contains(am.params, "nokey") && !mrb.kwGivenEmpty(ci, mrb.c.stack[ci.base:]) {
				return mrb.errorf(mrb.argumentError, "no keywords accepted")
			}
			var req []Value
			for _, p := range strings.Split(am.params, ";") {
				if name, ok := strings.CutPrefix(p, "keyreq:"); ok {
					req = append(req, SymbolValue(mrb.Intern(name)))
				}
			}
			if len(req) > 0 {
				return mrb.argnumErrorKeywords(argc, lo, hi, hi < 0, req)
			}
		}
		return mrb.argnumErrorRange(argc, lo, hi)
	}
	return nil
}

// prepareMissing rewrites the frame to call method_missing(mid, *args)
// (prepare_missing).
func (mrb *MrbState) prepareMissing(ci *CallInfo, recv Value, mid MrbSym, isSuper bool) (Method, *RClass, error) {
	mm := mrb.sym.methodMissing
	if callProfEnabled {
		mrb.callProfMissing(mrb.ClassOf(recv), mid)
	}
	m, owner := mrb.FindMethod(mrb.ClassOf(recv), mm)
	if !m.Defined() || m.Func != nil && owner == mrb.basicObjectClass {
		if isSuper {
			return Method{}, nil, mrb.noSuperErr(recv, mid, mrb.frameArgs(ci))
		}
		if err := mrb.vcallErr(recv, mid); err != nil {
			return Method{}, nil, err
		}
		return Method{}, nil, mrb.noMethodErrArgs(recv, mid, mrb.frameArgs(ci))
	}
	c := mrb.c
	regs := c.stack[ci.base:]
	args := mrb.frameArgs(ci)
	kw := nilValue
	if ci.kw {
		kw = regs[mrb.kwIndex(ci)]
	}
	blk := regs[ciBidx(ci)]
	all := make([]Value, 0, len(args)+1)
	all = append(all, SymbolValue(mid))
	all = append(all, args...)
	c.stackExtend(ci.base, 4)
	regs = c.stack[ci.base:]
	regs[1] = mrb.AryNewFrom(all)
	ci.n = callMaxArgs
	if ci.kw {
		regs[2] = kw
		regs[3] = blk
	} else {
		regs[2] = blk
	}
	ci.mid = mm
	return m, owner, nil
}

// vmBlkCall implements OP_BLKCALL: call the block in R[a] with b arguments.
func (mrb *MrbState) vmBlkCall(a, argc int) int {
	c := mrb.c
	ci := c.cis[c.ci]
	v := c.stack[ci.base+a]
	if v.Type() != MrbTTProc {
		mrb.exc = mrb.newExc(mrb.typeError, "wrong type "+mrb.ClassName(mrb.ObjClass(v))+" (expected Proc)").basic()
		return stRaise
	}
	nci, ok := mrb.cipush(a, cinfoNone, nil, nil, nil, 0, uint16(argc))
	if !ok {
		return stRaise
	}
	// `yield` passes no block, and its register is not written by the
	// caller: clear it, or a compiled block (which reads its block
	// argument) gets whatever a stale register holds
	bidx := ciBidx(nci)
	c.stackExtend(nci.base, bidx+1)
	c.stack[nci.base+bidx] = nilValue
	return mrb.vmCallProc(nci, v.proc(), argc+1)
}

// vmCallSelfProc implements OP_CALL: run the proc in R0 in place.
func (mrb *MrbState) vmCallSelfProc() int {
	c := mrb.c
	ci := c.cis[c.ci]
	v := c.stack[ci.base]
	if v.Type() != MrbTTProc {
		mrb.exc = mrb.newExc(mrb.typeError, "wrong type (expected Proc)").basic()
		return stRaise
	}
	return mrb.vmCallProc(ci, v.proc(), ciBidx(ci)+1)
}

// vmCallProc enters proc p in frame ci, whose arguments are in place
// (vm_call_proc).
func (mrb *MrbState) vmCallProc(ci *CallInfo, p *RProc, nargs int) int {
	if lazyCheck {
		checkLive(p)
	}
	c := mrb.c
	if p.env != nil {
		ci.mid = p.env.mid
	}
	ci.tc = p.targetClass()
	ci.proc, ci.cd = p, nil
	if p.isGo() {
		c.stackExtend(ci.base, nargs+1)
		if p.aot != nil {
			c.stack[ci.base] = p.aot.self
		}
		res := mrb.callGo(p.fn, c.stack[ci.base])
		if mrb.exc != nil {
			return stRaise
		}
		cur := c.cis[c.ci]
		if cur.cci == cinfoSkip || cur.cci == cinfoDirect {
			// not reached from bytecode
		}
		c.stack[cur.base] = res
		mrb.cipop()
		return stNext
	}
	ir := p.irep
	if nargs < int(ir.Nregs) {
		c.stackExtend(ci.base, int(ir.Nregs))
		clear(c.stack[ci.base+nargs : ci.base+int(ir.Nregs)])
	}
	if p.env != nil {
		c.stack[ci.base] = p.env.get(0)
	}
	ci.pc = 0
	return stJump
}

// vmSuper implements OP_SUPER.
// superScope is the class and the name a super written in ci's code goes up
// from (mrb_vm_super_scope): those of the method around it. A block's own
// frame has others when instance_eval, class_exec, ... ran it (a singleton
// class, their own name), so they are read off the envs it closes over.
func superScope(ci *CallInfo) (*RClass, MrbSym) {
	tc, mid := ci.tc, ci.mid
	for p := ci.proc; p != nil && p.env != nil && p.flags&procMethodBody == 0; p = p.upper {
		if p.isScope() && p.flags&procEvalTarget == 0 {
			break // a method body; a block given a class is marked a scope too
		}
		tc = p.env.tc
		if p.env.mid != 0 {
			mid = p.env.mid
		}
	}
	return tc, mid
}

// superSelfOK reports whether a super written in a method of tc can run with
// recv as self. A module's method bound to an object (bind_call) can.
func (mrb *MrbState) superSelfOK(recv Value, tc *RClass) bool {
	return tc.tt == MrbTTModule || mrb.includes(mrb.ClassOf(recv), realOwner(tc))
}

// superAtClass reports whether a super with nothing above tc finds mid from
// recv's own class on: tc is a module, whose method was bound to an object
// without it (bind_call), which MRI treats as in front of the class.
func (mrb *MrbState) superAtClass(recv Value, tc *RClass, mid MrbSym) bool {
	if tc.tt != MrbTTModule {
		return false
	}
	m, _ := mrb.FindMethod(mrb.ClassOf(recv), mid)
	return m.Defined()
}

// superSelfExc is the TypeError of a super that recv cannot run; home is the
// self of the method the super is in, which tells the class that includes
// the method's module.
func (mrb *MrbState) superSelfExc(recv Value, tc *RClass, home Value) Value {
	want := realOwner(tc)
	if tc.tt == MrbTTIClass {
		var includer *RClass
		for k := mrb.ClassOf(home); k != nil; k = k.super {
			if k == tc {
				if includer != nil {
					want = includer
				}
				break
			}
			if k.tt != MrbTTIClass {
				includer = k
			}
		}
	}
	return mrb.newExc(mrb.typeError, "self has wrong type to call super in this context: "+
		mrb.ClassName(mrb.ObjClass(recv))+" (expected "+mrb.ClassName(want)+")")
}

func (mrb *MrbState) vmSuper(a int, b uint16, site *callCache) int {
	c := mrb.c
	ci := c.cis[c.ci]
	tc, mid := superScope(ci)
	if mid == 0 || tc == nil {
		mrb.exc = mrb.newExc(mrb.noMethodError, "super called outside of method").basic()
		return stRaise
	}
	recv := c.stack[ci.base]
	if tc != ci.tc && !mrb.superSelfOK(recv, tc) {
		// a block run with another object as self
		home := recv
		for p := ci.proc; p != nil && p.env != nil; p = p.upper {
			home = p.env.get(0)
		}
		mrb.exc = mrb.superSelfExc(recv, tc, home).basic()
		return stRaise
	}
	c.stack[ci.base+a] = recv
	if callProfEnabled {
		mrb.callProfCount(tc, mid) // counted under the class that calls super
	}
	parent := tc.super
	if tc.refinedTarget != nil {
		parent = tc.refinedTarget
	}
	if parent == nil && !mrb.superAtClass(recv, tc, mid) {
		if m, owner := mrb.FindMethod(mrb.ClassOf(recv), mrb.sym.methodMissing); !m.Defined() || m.Func != nil && owner == mrb.basicObjectClass {
			mrb.exc = mrb.errExc(mrb.noSuperErr(recv, mid, nil))
			return stRaise
		}
	}
	return mrb.vmSendFrom(sendSelf, a, mid, b, true, parent, site)
}

func (mrb *MrbState) defineMethodVM(target *RClass, mid MrbSym, p *RProc, ci *CallInfo) {
	vis := ci.vis
	if target != mrb.crefClass(ci) {
		// `def obj.x` (OP_SCLASS + OP_DEF when the irep index does not fit
		// OP_SDEF): the scope's visibility is for the scope's class alone
		vis = VisPublic
	}
	if target == mrb.objectClass && ci.proc != nil && ci.proc.upper == nil {
		// a top-level def is private, as in CRuby
		vis = VisPrivate
	}
	if mid == mrb.sym.initialize || mid == mrb.sym.initializeCopy || mid == mrb.sym.respondToMissing {
		vis = VisPrivate
	}
	m := Method{Proc: p}
	if p != nil && p.irep != nil && p.irep.aotBody != nil {
		m = mrb.vmCompiledMethod(target, mid, p)
	}
	if vis == visModuleFunc {
		sm := m
		sm.Vis = VisPublic
		mrb.DefineMethodRaw(mrb.singletonClassOf(&target.RBasic), mid, sm)
		vis = VisPrivate
	}
	m.Vis = vis
	mrb.DefineMethodRaw(target, mid, m)
	mrb.noteRedefinition(target, mid)
}

// noteRedefinition turns off the arithmetic fast paths once a core
// operator they inline is redefined (mrb->bop_redefined). Only the pairs a
// fast path covers count: the flag is global, and a core method that a
// library defines in Ruby (Hash#<, String#[]=) must not send every Integer
// comparison in the program through method dispatch.
// bopCovers reports whether a fast path (fastArith, fastCompare, fastAref,
// fastAset, the inline Integer opcodes, compiled code) evaluates target's
// operator name without a method call.
func (mrb *MrbState) bopCovers(target *RClass, name string) bool {
	switch target {
	case mrb.integerClass, mrb.floatClass:
		switch name {
		case "+", "-", "*", "/", "==", "<", "<=", ">", ">=":
			return true
		}
	case mrb.stringClass:
		return name == "+" || name == "=="
	case mrb.arrayClass, mrb.hashClass:
		return name == "[]" || name == "[]=" || name == "=="
	case mrb.symbolClass:
		return name == "=="
	}
	return false
}

func (mrb *MrbState) noteRedefinition(target *RClass, mid MrbSym) {
	if target != mrb.integerClass && target != mrb.floatClass && target != mrb.stringClass &&
		target != mrb.arrayClass && target != mrb.hashClass && target != mrb.symbolClass {
		return
	}
	name := mrb.Name(mid)
	if mrb.bopCovers(target, name) {
		mrb.bopRedefined, mrb.bopInt = true, true
		mrb.bopOrRefined = true
	}
	switch name {
	case "%", "&", "|", "^", "<<", ">>", "**", "<=>":
		// compiled code evaluates these inline on Integers (aot.go)
		if target == mrb.integerClass {
			mrb.bopIntBits, mrb.bopInt = true, true
		}
		if target == mrb.arrayClass && mrb.Name(mid) == "<<" {
			mrb.bopAryPush = true
		}
	case "push":
		if target == mrb.arrayClass {
			mrb.bopAryPush = true
		}
	}
}
