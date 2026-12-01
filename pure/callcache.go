// Call-site (inline) method caches.
// Port of: no mruby counterpart (mruby has one global method cache,
// vm.c/class.c mrb_method_cache); the scheme is MRI's per-call-site cache.

package pure

// callCache remembers the method a send instruction found last time: for
// receiver class cls at cls.serial, under name mid. A hit costs three
// compares and skips FindMethod entirely; any change that could alter the
// lookup moves cls.serial (methodsChanged), so a stale entry never matches.
type callCache struct {
	cls    *RClass
	serial uint32
	mid    MrbSym // super reuses one site under the names a method is called by
	m      Method
	owner  *RClass
}

// isSendOp reports whether op can send a method (so gets a call site).
func isSendOp(op Opcode) bool {
	switch op {
	case OpSEND, OpSEND0, OpSENDB, OpSSEND, OpSSEND0, OpSSENDB, OpSUPER,
		OpGETIDX, OpGETIDX0, OpSETIDX,
		OpADD, OpSUB, OpMUL, OpDIV, OpADDI, OpSUBI,
		OpEQ, OpLT, OpLE, OpGT, OpGE:
		return true
	}
	return false
}

// callSite returns the cache of the send instruction at addr (its first
// byte, an OP_EXTn prefix included). Sites are numbered the first time the
// irep sends anything: one decode pass over the iseq.
//
// An Irep belongs to the state that loaded it (its symbols are that state's),
// so the caches need no locking.
func (ir *Irep) callSite(addr int) *callCache {
	if ir.siteIndex == nil {
		ir.numberCallSites()
	}
	i := ir.siteIndex[addr]
	if i < 0 {
		return nil
	}
	return &ir.sites[i]
}

func (ir *Irep) numberCallSites() {
	idx := make([]int32, len(ir.Iseq))
	n := 0
	for pc := 0; pc < len(ir.Iseq); {
		in := Decode(ir.Iseq, pc)
		idx[pc] = -1
		if in.Invalid {
			for ; pc < len(idx); pc++ {
				idx[pc] = -1
			}
			break
		}
		if isSendOp(in.Op) {
			idx[pc] = int32(n)
			n++
		}
		for p := pc + 1; p < in.Next && p < len(idx); p++ {
			idx[p] = -1
		}
		pc = in.Next
	}
	ir.sites = make([]callCache, n)
	ir.siteIndex = idx
}

// lookupAt is FindMethod behind the call-site cache cc (nil for sends that
// come from Go).
func (mrb *MrbState) lookupAt(cc *callCache, cls *RClass, mid MrbSym) (Method, *RClass) {
	if cc != nil && cc.cls == cls && cc.serial == cls.serial && cc.mid == mid {
		return cc.m, cc.owner
	}
	m, owner := mrb.FindMethod(cls, mid)
	if cc != nil {
		*cc = callCache{cls: cls, serial: cls.serial, mid: mid, m: m, owner: owner}
	}
	return m, owner
}
