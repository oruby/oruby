// The RiteVM interpreter loop, executing mruby bytecode as mrbc writes it.
// Frames, registers and the catch-handler protocol follow vm.c; where vm.c
// longjmps, this loop returns a status and the caller continues unwinding:
//
//   - a Ruby-to-Ruby call pushes a frame and keeps looping (no Go recursion);
//   - a Go method is called directly; a raise in it is a pending exception
//     (mrb.exc) that the loop unwinds once it returns;
//   - Go calling Ruby (Funcall, Yield) pushes a frame marked cinfoDirect and
//     runs a nested loop, which returns when that frame returns or an
//     exception or break unwinds past it.
//
// The send, argument, unwind and fast-path helpers are in vm_*.go.
// Port of: src/vm.c (mrb_vm_exec)

package pure

// OpHook implements an extension opcode (a byte >= NumOpcodes).
type OpHook func(mrb *MrbState, ci *CallInfo, regs []Value, in Insn) error

// DebugHook handles OP_DEBUG a,b,c whose b is the registered tag; oruby's
// compiler emits tagged OP_DEBUG as an in-band extension (chilled strings).
type DebugHook func(mrb *MrbState, ci *CallInfo, regs []Value, a uint32, c uint16) error

type extOp struct {
	name string
	fmt  OperandFormat
	hook OpHook
}

// RegisterOpcode adds an extension instruction. mruby's own opcodes cannot
// be replaced; a compiler that emits op must agree on its operand format.
func (mrb *MrbState) RegisterOpcode(op Opcode, name string, f OperandFormat, h OpHook) bool {
	if op < NumOpcodes || h == nil {
		return false
	}
	if mrb.opHooks == nil {
		mrb.opHooks = make(map[Opcode]extOp)
	}
	mrb.opHooks[op] = extOp{name, f, h}
	return true
}

// RegisterDebugTag routes OP_DEBUG instructions with b == tag to h.
func (mrb *MrbState) RegisterDebugTag(tag uint16, h DebugHook) {
	if mrb.debugHooks == nil {
		mrb.debugHooks = make(map[uint16]DebugHook)
	}
	mrb.debugHooks[tag] = h
}

// loop statuses of the helpers the interpreter delegates to
const (
	stNext  = iota // continue with the next instruction of the current frame
	stJump         // the current frame changed (pushed, popped, or pc moved)
	stRaise        // mrb.exc holds an exception or break: unwind
	stDone         // leave the loop (returned to Go, or unwound past it)
)

// vmExec runs the current frame until it returns past a Go boundary
// (cinfoDirect/cinfoSkip frame) or the root, or an exception escapes. The
// result is the returned value; an escaping exception stays in mrb.exc.
func (mrb *MrbState) vmExec() (result Value) {
	if rbProfEnabled {
		rbProfRegister(mrb)
	}
	startRaise := false
	for {
		var panicked bool
		var res Value
		savedFL := mrb.fl
		func() {
			defer func() {
				if r := recover(); r != nil {
					mrb.fl = savedFL
					if re, ok := r.(*RubyError); ok {
						mrb.exc = re.exc
					} else {
						mrb.exc = mrb.newExc(mrb.runtimeError, "Go panic: "+toString(r)).basic()
					}
					panicked = true
				}
			}()
			res = mrb.vmExecLoop(startRaise)
		}()
		if !panicked {
			return res
		}
		if startRaise || mrb.c.ci < 0 {
			return nilValue
		}
		startRaise = true
	}
}

func (mrb *MrbState) vmExecLoop(startRaise bool) (result Value) {
	c := mrb.c
	ci := c.cis[c.ci]
	var irep *Irep
	var cd *code
	var regs []Value
	var pc int
	if !startRaise {
		irep = ci.proc.irep
		cd = irep.decoded(mrb)
		regs = c.stack[ci.base:]
		pc = ci.pc
	}
	vmArena := len(mrb.gcArena)
	var st int

	for {
		if startRaise {
			startRaise = false
			goto raise
		}
		if pc >= len(cd.insns) {
			// ran off the end (no RETURN): behave as RETNIL
			st, result = mrb.vmReturn(c.ci, nilValue)
			goto status
		}
		{
			in := &cd.insns[pc]
			op, a, b, cc := in.op, in.a, in.b, in.c
			npc := pc + 1
			ra := int(a)

			switch op {
			case OpNOP:
			case OpMOVE:
				regs[ra] = regs[b]
			case opMovePair:
				next := &cd.insns[npc]
				regs[ra] = regs[b]
				regs[next.a] = regs[next.b]
				npc++
			case OpLOADL:
				p := &irep.Pool[b]
				switch p.Type {
				case PoolInt32, PoolInt64:
					regs[ra] = mrb.IntValue(p.Int)
				case PoolFloat:
					regs[ra] = mrb.FloatValue(p.Float)
				case PoolBigint:
					regs[ra] = mrb.bigValue(p.BigInt())
				default:
					regs[ra] = nilValue
				}
			case OpLOADI8:
				regs[ra] = IntValue(int64(b))
			case OpLOADINEG:
				regs[ra] = IntValue(-int64(b))
			case OpLOADI__1, OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7:
				regs[ra] = IntValue(int64(op) - int64(OpLOADI_0))
			case OpLOADI16:
				regs[ra] = IntValue(int64(int16(b)))
			case OpLOADI32:
				regs[ra] = IntValue(int64(int32(uint32(b)<<16 | uint32(cc))))
			case OpLOADSYM:
				regs[ra] = SymbolValue(irep.Syms[b])
			case OpLOADNIL:
				regs[ra] = nilValue
			case OpLOADSELF:
				regs[ra] = regs[0]
			case OpLOADTRUE:
				regs[ra] = trueValue
			case OpLOADFALSE:
				regs[ra] = falseValue
			case OpGETGV, OpGETSV:
				regs[ra] = mrb.GVGet(irep.Syms[b])
			case OpSETGV, OpSETSV:
				mrb.GVSet(irep.Syms[b], regs[ra])
			case OpGETIV:
				regs[ra] = mrb.getIV(&cd.ivc[in.x], regs[0], irep.Syms[b])
			case OpSETIV:
				ci.pc = npc
				if err := mrb.setIV(&cd.ivc[in.x], regs[0], irep.Syms[b], regs[ra]); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpGETCV:
				ci.pc = npc
				v, err := mrb.cvGet(ci, irep.Syms[b])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				regs[ra] = v
			case OpSETCV:
				mrb.cvSet(ci, irep.Syms[b], regs[ra])
			case OpGETCONST:
				kc := &cd.constc[in.x]
				scope := scopeProc(ci)
				if kc.serial == mrb.constSerial && kc.scope == scope && scope != nil {
					regs[ra] = kc.val
					break
				}
				ci.pc = npc
				v, err := mrb.vmConstGet(ci, irep.Syms[b])
				regs = c.stack[ci.base:]
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				kc.serial, kc.scope, kc.val = mrb.constSerial, scope, v
				mrb.pinNursery(v)
				if scope != nil {
					mrb.pinNursery(scope.val)
				}
				regs[ra] = v
			case OpSETCONST:
				ci.pc = npc
				mrb.ConstSet(mrb.lexicalClass(ci), irep.Syms[b], regs[ra])
				// a const_added hook ran Ruby: the stack may have moved, and
				// an exception it raised is pending
				regs = c.stack[ci.base:]
				if mrb.exc != nil {
					goto raise
				}
			case OpGETMCNST:
				ci.pc = npc
				cls := regs[ra].Class()
				if cls == nil {
					mrb.exc = mrb.newExc(mrb.typeError, mrb.inspectString(regs[ra])+" is not a class/module").basic()
					goto raise
				}
				v, err := mrb.ConstGet(cls, irep.Syms[b])
				regs = c.stack[ci.base:]
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				regs[ra] = v
			case OpSETMCNST:
				ci.pc = npc
				cls := regs[ra+1].Class()
				if cls == nil {
					mrb.exc = mrb.newExc(mrb.typeError, mrb.inspectString(regs[ra+1])+" is not a class/module").basic()
					goto raise
				}
				mrb.ConstSet(cls, irep.Syms[b], regs[ra])
				regs = c.stack[ci.base:]
				if mrb.exc != nil {
					goto raise
				}
			case OpGETUPVAR:
				if e := uvenv(ci, int(cc)); e != nil {
					regs[ra] = e.get(int(b))
				} else {
					regs[ra] = nilValue
				}
			case OpSETUPVAR:
				if e := uvenv(ci, int(cc)); e != nil {
					e.set(int(b), regs[ra])
					mrb.wb(&e.RBasic, regs[ra])
				}
			case OpGETIDX:
				ci.pc = npc
				if v, ok := mrb.vmFastAref(ci, regs[ra], regs[ra+1]); ok {
					regs = c.stack[ci.base:]
					regs[ra] = v
					break
				}
				st = mrb.vmSend(sendOp, ra, Sym_aref(mrb), 1, false, &cd.sites[in.x])
				goto status
			case OpGETIDX0:
				ci.pc = npc
				if v, ok := mrb.vmFastAref(ci, regs[b], IntValue(0)); ok {
					regs = c.stack[ci.base:]
					regs[ra] = v
					break
				}
				regs[ra] = regs[b]
				regs[ra+1] = IntValue(0)
				st = mrb.vmSend(sendOp, ra, Sym_aref(mrb), 1, false, &cd.sites[in.x])
				goto status
			case OpSETIDX:
				ci.pc = npc
				if mrb.vmFastAset(ci, regs[ra], regs[ra+1], regs[ra+2]) {
					break
				}
				st = mrb.vmSend(sendOp, ra, Sym_aset(mrb), 2, false, &cd.sites[in.x])
				goto status
			case OpJMP:
				npc = int(in.x)
				ci.pc = npc
			case OpJMPIF:
				if regs[ra].Truthy() {
					npc = int(in.x)
					ci.pc = npc
				}
			case OpJMPNOT:
				if !regs[ra].Truthy() {
					npc = int(in.x)
					ci.pc = npc
				}
			case OpJMPNIL:
				if regs[ra].IsNil() {
					npc = int(in.x)
					ci.pc = npc
				}
			case OpJMPUW:
				ci.pc = npc
				st = mrb.vmJumpUW(int(in.x))
				goto status
			case OpEXCEPT:
				regs[ra] = objValue(mrb.exc)
				mrb.exc = nil
			case OpRESCUE:
				ci.pc = npc
				ec := regs[b].Class()
				if ec == nil {
					mrb.exc = mrb.newExc(mrb.typeError, "class or module required for rescue clause").basic()
					goto raise
				}
				ex := regs[ra]
				regs[b] = BoolValue(ex.Type() != MrbTTBreak && mrb.IsKindOf(ex, ec))
			case OpRAISEIF:
				ci.pc = npc
				v := regs[ra]
				if v.IsNil() {
					mrb.exc = nil
					break
				}
				mrb.exc = v.basic()
				if v.Type() == MrbTTBreak {
					st, result = mrb.dispatchBreak()
					goto status
				}
				goto raise
			case OpMATCHERR:
				ci.pc = npc
				if !regs[ra].Truthy() {
					mrb.exc = mrb.newExc(mrb.errClass("NoMatchingPatternError", mrb.standardError), "pattern not matched").basic()
					goto raise
				}
			case opMoveSend0:
				regs[ra] = regs[b]
				in = &cd.insns[npc]
				op, b, cc = in.op, in.b, in.c
				npc++
				ci.pc = npc
				fallthrough
			case OpSEND, OpSEND0, OpSSEND, OpSSEND0:
				ci.pc = npc
				kind := sendNormal
				if op == OpSSEND || op == OpSSEND0 {
					regs[ra] = regs[0]
					kind = sendSelf
				}
				site := &cd.sites[in.x]
				// a cached Go method that runs frameless: call it here
				// (invokeGo without the status trip)
				if site.inlineGo {
					if res, hit := mrb.callGoSite(site, regs, ra); hit {
						if callProfEnabled {
							mrb.callProfCount(site.cls, site.mid)
						}
						if mrb.exc != nil {
							goto raise
						}
						regs = c.stack[ci.base:] // the method may have run Ruby code
						regs[ra] = res
						mrb.gcArena = mrb.gcArena[:vmArena]
						pc = npc
						continue
					}
				}
				// a cached bytecode method: push its frame and continue in it
				// here (invokeIrep without the call and the status trip)
				if site.inlineIrep && c.ci+1 < len(c.cis) {
					cls := mrb.ClassOf(regs[ra])
					if site.cls == cls && site.serial == cls.serial {
						if callProfEnabled {
							mrb.callProfCount(cls, site.mid)
						}
						argc := int(site.argc)
						regs[ra+argc+1] = nilValue // no block
						p := site.m.Proc
						base := ci.base + ra
						c.ci++
						ci = c.cis[c.ci]
						*ci = CallInfo{
							n:     uint8(argc),
							kwbuf: ci.kwbuf[:0],
							mid:   site.name(),
							proc:  p,
							base:  base,
							tc:    site.owner,
							acc:   ra,
						}
						irep = p.irep
						cd = irep.decoded(mrb)
						n := int(irep.Nregs)
						if n < 4 {
							n = 4
						}
						c.stackExtend(base, n)
						regs = c.stack[base:]
						if site.skipEnter && p.snapshot == nil {
							if pos := argc + 2; int(irep.Nlocals) > pos {
								clear(regs[pos:irep.Nlocals])
							}
							ci.pc = 1
						}
						pc = ci.pc
						continue
					}
				}
				st = mrb.vmSend(kind, ra, irep.Syms[b], cc, false, site)
				goto status
			case OpSSENDB:
				ci.pc = npc
				regs[ra] = regs[0]
				st = mrb.vmSend(sendSelf, ra, irep.Syms[b], cc, true, &cd.sites[in.x])
				goto status
			case OpSENDB:
				ci.pc = npc
				st = mrb.vmSend(sendNormal, ra, irep.Syms[b], cc, true, &cd.sites[in.x])
				goto status
			case OpCALL:
				ci.pc = npc
				st = mrb.vmCallSelfProc()
				goto status
			case OpBLKCALL:
				ci.pc = npc
				// a bytecode block: push its frame and continue in it here
				// (vm_call_proc without the call and the status trip)
				if v := regs[ra]; v.Type() == MrbTTProc && v.proc().irep != nil && c.ci+1 < len(c.cis) {
					p := v.proc()
					if lazyCheck {
						checkLive(p)
					}
					argc := int(b)
					base := ci.base + ra
					c.ci++
					ci = c.cis[c.ci]
					ci.n, ci.kw, ci.cci, ci.vis = uint8(argc), false, cinfoNone, 0
					ci.mid, ci.proc, ci.blk, ci.lazyP = 0, p, nil, nil
					ci.base, ci.pc, ci.env, ci.tc, ci.acc = base, 0, nil, p.targetClass(), ra
					ci.svar, ci.nkw, ci.kwFresh = svarSlot{}, 0, false
					irep = p.irep
					cd = irep.decoded(mrb)
					c.stackExtend(base, int(irep.Nregs)+1)
					regs = c.stack[base:]
					// the block slot and the locals start nil; registers past
					// the locals are written before they are read
					if nl := int(irep.Nlocals); nl > argc+1 {
						clear(regs[argc+1 : nl])
					} else {
						regs[argc+1] = nilValue
					}
					if p.env != nil {
						ci.mid = p.env.mid
						regs[0] = p.env.get(0)
					}
					pc = 0
					continue
				}
				st = mrb.vmBlkCall(ra, int(b))
				goto status
			case OpSUPER:
				ci.pc = npc
				st = mrb.vmSuper(ra, b, &cd.sites[in.x])
				goto status
			case OpARGARY:
				if err := mrb.vmArgary(ci, regs, ra, b); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpENTER:
				ci.pc = npc
				if err := mrb.vmEnter(ci, MrbAspec(a)); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				if leaf := ci.proc.snapshot; leaf != nil && leaf.run != nil {
					if callProfEnabled {
						callProfNote("snapshot: " + leaf.name)
					}
					var args []Value
					if leaf.chain != nil && leaf.chain.spec.IVar != "" {
						args = c.stack[ci.base+1 : ci.base+2]
					}
					v, err := leaf.run(mrb, c.stack[ci.base], args, nilValue, mrb.AotTopCtx(), nil)
					if err != nil {
						mrb.exc = mrb.errExc(err)
						goto raise
					}
					st, result = mrb.vmReturn(c.ci, v)
					goto status
				}
				npc = ci.pc // vmEnter skips the initializers of given optionals
			case OpKEY_P:
				kd := regs[enterKwpos(irep)]
				ok := false
				if ci.nkw > 0 {
					ok = ci.kwFind(SymbolValue(irep.Syms[b])) >= 0
				} else if kd.Type() == MrbTTHash {
					_, ok = kd.hash().get(mrb, SymbolValue(irep.Syms[b]))
				}
				regs = c.stack[ci.base:]
				regs[ra] = BoolValue(ok)
			case OpKARG:
				k := SymbolValue(irep.Syms[b])
				if ci.nkw > 0 {
					// keywords passed without a Hash (CallInfo.kwbuf)
					v, ok := ci.kwTake(k)
					if !ok {
						mrb.exc = mrb.newExc(mrb.argumentError, "missing keyword: "+mrb.inspectString(k)).basic()
						goto raise
					}
					regs[ra] = v
					break
				}
				kd := regs[enterKwpos(irep)]
				if kd.Type() != MrbTTHash {
					mrb.exc = mrb.newExc(mrb.argumentError, "missing keyword: "+mrb.inspectString(k)).basic()
					goto raise
				}
				v, ok := kd.hash().delete(mrb, k)
				if !ok {
					mrb.exc = mrb.newExc(mrb.argumentError, "missing keyword: "+mrb.inspectString(k)).basic()
					goto raise
				}
				regs = c.stack[ci.base:]
				regs[ra] = v
			case OpKEYEND:
				if ci.nkw > 0 {
					if k, ok := ci.kwUnused(); ok {
						mrb.exc = mrb.newExc(mrb.argumentError, "unknown keyword: "+mrb.inspectString(k)).basic()
						goto raise
					}
					break
				}
				kd := regs[enterKwpos(irep)]
				if kd.Type() == MrbTTHash && kd.hash().size() > 0 {
					aspec := MrbAspec(uint32(irep.Iseq[1])<<16 | uint32(irep.Iseq[2])<<8 | uint32(irep.Iseq[3]))
					if aspec.kdict() != 0 {
						mrb.exc = mrb.newExc(mrb.argumentError, "no keywords accepted").basic()
					} else {
						mrb.exc = mrb.newExc(mrb.argumentError, "unknown keyword: "+mrb.inspectString(kd.hash().keyAt(0))).basic()
					}
					goto raise
				}
			case OpRETURN:
				v := regs[ra]
				// a plain frame entered from Go (Yield, Funcall) returns
				// straight to it
				if ci.cci == cinfoDirect && ci.env == nil && ci.blk == nil && len(cd.sc.catch) == 0 {
					ci.proc = nil
					c.ci--
					mrb.exc = nil
					mrb.gcArena = mrb.gcArena[:vmArena]
					mrb.GCProtect(v)
					return v
				}
				// a plain frame (called from bytecode, nothing captured, no
				// ensure) returns in place; the rest unwinds
				// (cinfoNew frames too: an in-place path for them measured
				// no gain and slowed other returns)
				if ci.cci == cinfoNone && ci.env == nil && len(cd.sc.catch) == 0 && c.ci > 0 {
					base := ci.base
					if ci.blk != nil {
						c.dropBlock(ci)
					}
					ci.proc = nil
					c.ci--
					c.stack[base] = v
					mrb.exc = nil
					mrb.gcArena = mrb.gcArena[:vmArena]
					if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
						mrb.FullGC()
					}
					ci = c.cis[c.ci]
					irep = ci.proc.irep
					cd = irep.decoded(mrb)
					regs = c.stack[ci.base:]
					pc = ci.pc
					continue
				}
				ci.pc = npc
				st, result = mrb.vmReturn(c.ci, v)
				goto status
			case OpRETSELF, OpRETNIL, OpRETTRUE, OpRETFALSE:
				v := regs[0]
				switch op {
				case OpRETNIL:
					v = nilValue
				case OpRETTRUE:
					v = trueValue
				case OpRETFALSE:
					v = falseValue
				}
				if ci.cci == cinfoNone && ci.env == nil && len(cd.sc.catch) == 0 && c.ci > 0 {
					base := ci.base
					if ci.blk != nil {
						c.dropBlock(ci)
					}
					ci.proc = nil
					c.ci--
					c.stack[base] = v
					mrb.exc = nil
					mrb.gcArena = mrb.gcArena[:vmArena]
					if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
						mrb.FullGC()
					}
					ci = c.cis[c.ci]
					irep = ci.proc.irep
					cd = irep.decoded(mrb)
					regs = c.stack[ci.base:]
					pc = ci.pc
					continue
				}
				ci.pc = npc
				st, result = mrb.vmReturn(c.ci, v)
				goto status
			case OpRETURN_BLK:
				ci.pc = npc
				st, result = mrb.vmReturnBlk(ra)
				goto status
			case OpBREAK:
				st, result = mrb.vmBreak(ra)
				goto status
			case OpBLKPUSH:
				ci.pc = npc
				v, err := mrb.vmBlkpush(ci, regs, b)
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				if cc == 0 {
					// not just `yield` (BLKPUSH+BLKCALL, code.go c=1): the
					// block becomes a value Ruby code can keep
					mrb.noteEscape(v, "BLKPUSH", ci.mid)
					escapeValue(v)
				}
				regs[ra] = v
			case OpADD, OpSUB, OpMUL, OpDIV:
				if x, y := regs[ra], regs[ra+1]; x.IsInt() && y.IsInt() && !mrb.bopRedefined && len(ci.refinementScope()) == 0 {
					if z, ok := intAddSub(op, x.Int(), y.Int()); ok {
						regs[ra] = IntValue(z)
						break
					}
				}
				if v, ok := mrb.vmFastArith(ci, op, regs[ra], regs[ra+1]); ok {
					regs[ra] = v
					if mrb.exc != nil {
						ci.pc = npc
						goto raise
					}
					break
				}
				ci.pc = npc
				st = mrb.vmSend(sendOp, ra, arithSym(mrb, op), 1, false, &cd.sites[in.x])
				goto status
			case OpADDI, OpSUBI:
				aop := OpADD
				if op == OpSUBI {
					aop = OpSUB
				}
				if x := regs[ra]; x.IsInt() && !mrb.bopRedefined && len(ci.refinementScope()) == 0 {
					if z, ok := intAddSub(aop, x.Int(), int64(b)); ok {
						regs[ra] = IntValue(z)
						break
					}
				}
				if v, ok := mrb.vmFastArith(ci, aop, regs[ra], IntValue(int64(b))); ok {
					regs[ra] = v
					break
				}
				regs[ra+1] = IntValue(int64(b))
				ci.pc = npc
				st = mrb.vmSend(sendOp, ra, arithSym(mrb, aop), 1, false, &cd.sites[in.x])
				goto status
			case OpADDILV, OpSUBILV:
				ci.pc = npc
				if err := mrb.addILV(op == OpSUBILV, ra, cc); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpEQ, OpLT, OpLE, OpGT, OpGE:
				if x, y := regs[ra], regs[ra+1]; x.IsInt() && y.IsInt() && !mrb.bopRedefined && len(ci.refinementScope()) == 0 {
					regs[ra] = BoolValue(intCompare(op, x.Int(), y.Int()))
					break
				}
				if v, ok := mrb.vmFastCompare(ci, op, regs[ra], regs[ra+1]); ok {
					regs[ra] = v
					break
				}
				ci.pc = npc
				st = mrb.vmSend(sendOp, ra, arithSym(mrb, op), 1, false, &cd.sites[in.x])
				goto status
			case opCmpJmpIf, opCmpJmpNot:
				cop := Opcode(cc)
				var v Value
				var ok bool
				if x, y := regs[ra], regs[ra+1]; x.IsInt() && y.IsInt() && !mrb.bopRedefined && len(ci.refinementScope()) == 0 {
					v, ok = BoolValue(intCompare(cop, x.Int(), y.Int())), true
				} else {
					v, ok = mrb.vmFastCompare(ci, cop, regs[ra], regs[ra+1])
				}
				if !ok {
					// the operator method runs; the jump after it then runs
					// as an instruction of its own (ci.pc is pc+1)
					ci.pc = npc
					st = mrb.vmSend(sendOp, ra, arithSym(mrb, cop), 1, false, &cd.sites[in.x])
					goto status
				}
				regs[ra] = v
				if v.Truthy() == (op == opCmpJmpIf) {
					npc = int(cd.insns[pc+1].x)
				} else {
					npc = pc + 2
				}
				ci.pc = npc
			case opMoveCmpImm:
				src := regs[b]
				if src.IsInt() && !mrb.bopRedefined && len(ci.refinementScope()) == 0 {
					li, cj := &cd.insns[pc+1], &cd.insns[pc+2]
					imm := int64(li.x)
					r := intCompare(Opcode(cj.c), src.Int(), imm)
					regs[ra] = BoolValue(r)
					regs[ra+1] = IntValue(imm)
					if r == (cj.op == opCmpJmpIf) {
						npc = int(cd.insns[pc+3].x)
					} else {
						npc = pc + 4
					}
					ci.pc = npc
					break
				}
				regs[ra] = src // only the MOVE; LOADI and compare+jump follow
			case opMoveCmpReg:
				x, y := regs[b], regs[cd.insns[pc+1].b]
				if x.IsInt() && y.IsInt() && !mrb.bopRedefined && len(ci.refinementScope()) == 0 {
					cj := &cd.insns[pc+2]
					r := intCompare(Opcode(cj.c), x.Int(), y.Int())
					regs[ra] = BoolValue(r)
					regs[ra+1] = y
					if r == (cj.op == opCmpJmpIf) {
						npc = int(cd.insns[pc+3].x)
					} else {
						npc = pc + 4
					}
					ci.pc = npc
					break
				}
				regs[ra] = x // only the first MOVE
			case opMoveAddImm:
				src := regs[b]
				if src.IsInt() && !mrb.bopRedefined && len(ci.refinementScope()) == 0 {
					ai := &cd.insns[pc+1]
					aop := OpADD
					if ai.op == OpSUBI {
						aop = OpSUB
					}
					if z, ok := intAddSub(aop, src.Int(), int64(ai.b)); ok {
						regs[ra] = IntValue(z)
						npc = pc + 2
						ci.pc = npc
						break
					}
				}
				regs[ra] = src // only the MOVE
			case opMoveArith:
				x, y := regs[ra-1], regs[b]
				if x.IsInt() && y.IsInt() && !mrb.bopRedefined && len(ci.refinementScope()) == 0 {
					if z, ok := intAddSub(cd.insns[pc+1].op, x.Int(), y.Int()); ok {
						regs[ra-1] = IntValue(z)
						regs[ra] = y
						npc = pc + 2
						ci.pc = npc
						break
					}
				}
				regs[ra] = y // only the MOVE
			case opAddILvJmp, opSubILvJmp:
				if x := regs[ra]; x.IsInt() && !mrb.bopRedefined && len(ci.refinementScope()) == 0 {
					aop := OpADD
					if op == opSubILvJmp {
						aop = OpSUB
					}
					if z, ok := intAddSub(aop, x.Int(), int64(cc)); ok {
						regs[ra] = IntValue(z)
						npc = int(cd.insns[pc+1].x)
						ci.pc = npc
						break
					}
				}
				// not an Integer: the ADDILV's work; the JMP runs next
				if err := mrb.addILV(op == opSubILvJmp, ra, cc); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case opInvalid:
				mrb.exc = mrb.newExc(mrb.scriptErrorClass(), cd.sc.err).basic()
				goto raise
			case OpARRAY:
				regs[ra] = mrb.AryNewFrom(regs[ra : ra+int(b)])
			case OpARRAY2:
				regs[ra] = mrb.AryNewFrom(regs[b : int(b)+int(cc)])
			case OpARYCAT:
				if regs[ra].IsNil() {
					regs[ra] = mrb.AryNew()
				}
				splat, err := mrb.splat(regs[ra+1])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				if regs[ra].Type() != MrbTTArray {
					mrb.exc = mrb.newExc(mrb.typeError, "expected Array").basic()
					goto raise
				}
				ary := regs[ra].ary()
				ary.a = aryCat(ary.a, splat.ary().a)
				mrb.wbSlice(&ary.RBasic, splat.ary().a)
			case OpARYPUSH:
				ary := regs[ra].ary()
				pushVals := regs[ra+1 : ra+1+int(b)]
				ary.a = aryCat(ary.a, pushVals)
				mrb.wbSlice(&ary.RBasic, pushVals)
			case OpARYSPLAT:
				v, err := mrb.splat(regs[ra])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				regs = c.stack[ci.base:]
				regs[ra] = v
			case OpAREF:
				v := regs[b]
				if v.Type() == MrbTTArray {
					regs[ra] = aryEntry(v.ary().a, int(cc))
				} else if cc == 0 {
					regs[ra] = v
				} else {
					regs[ra] = nilValue
				}
			case OpASET:
				ary := regs[b].ary()
				mrb.arySet(ary, int(cc), regs[ra])
			case OpAPOST:
				regs[ra] = mrb.vmApost(regs[ra], regs[ra:], int(b), int(cc))
			case OpINTERN:
				regs[ra] = SymbolValue(mrb.InternBytes(regs[ra].Bytes()))
			case OpSYMBOL:
				regs[ra] = SymbolValue(mrb.InternBytes(irep.Pool[b].Str))
			case OpSTRING:
				regs[ra] = mrb.StrNewBytes(irep.Pool[b].Str)
			case opFString:
				fc := &cd.fstr[in.x]
				if fc.mrb != mrb || fc.serial != mrb.stringClass.serial {
					v, ok := mrb.fstringLiteral(irep.Pool[b].Str)
					if !ok {
						regs[ra] = mrb.StrNewBytes(irep.Pool[b].Str) // the STRING; the send follows
						break
					}
					*fc = fstrCache{v: v, mrb: mrb, serial: mrb.stringClass.serial}
				}
				regs[ra] = fc.v
				npc = pc + int(cc)
				ci.pc = npc
			case OpSTRCAT:
				ci.pc = npc
				s, err := mrb.objAsString(regs[ra+1])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				regs = c.stack[ci.base:]
				dst := regs[ra]
				if dst.Type() != MrbTTString {
					mrb.exc = mrb.newExc(mrb.typeError, "expected String").basic()
					goto raise
				}
				dst.str().b = append(dst.str().b, s...)
			case OpHASH:
				h := newHashCap(mrb, int(b))
				for i := 0; i < int(b); i++ {
					h.set(mrb, regs[ra+2*i], regs[ra+2*i+1])
				}
				regs = c.stack[ci.base:]
				regs[ra] = h.Value()
			case OpHASHADD:
				h := regs[ra].hash()
				for i := 0; i < int(b); i++ {
					h.set(mrb, regs[ra+1+2*i], regs[ra+2+2*i])
				}
			case OpHASHCAT:
				ci.pc = npc
				src := regs[ra+1]
				if src.IsNil() {
					break
				}
				if src.Type() != MrbTTHash {
					v, err := mrb.convertType(src, MrbTTHash, "Hash", "to_hash")
					if err != nil {
						mrb.exc = mrb.errExc(err)
						goto raise
					}
					src = v
					regs = c.stack[ci.base:]
				}
				h := regs[ra].hash()
				src.hash().each(func(k, v Value) bool { h.set(mrb, k, v); return true })
			case OpLAMBDA, OpBLOCK, OpMETHOD:
				flags := opLLambda
				if op == OpBLOCK {
					flags = opLBlock
				} else if op == OpMETHOD {
					flags = opLMethod
				}
				// a block the decoder saw go straight into the next call is
				// lazy (code.go markLazyBlocks: c=1)
				regs[ra] = mrb.makeProc(ci, irep.Reps[b], flags, op == OpBLOCK && cc == 1).Value()
			case OpRANGE_INC, OpRANGE_EXC:
				regs[ra] = mrb.RangeNew(regs[ra], regs[ra+1], op == OpRANGE_EXC)
			case OpOCLASS:
				regs[ra] = mrb.objectClass.Value()
			case OpCLASS:
				ci.pc = npc
				base := regs[ra]
				if base.IsNil() {
					base = mrb.lexicalClass(ci).Value()
				}
				k, err := mrb.defineClassVM(base, regs[ra+1], irep.Syms[b])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				regs = c.stack[ci.base:]
				regs[ra] = k.Value()
			case OpMODULE:
				ci.pc = npc
				base := regs[ra]
				if base.IsNil() {
					base = mrb.lexicalClass(ci).Value()
				}
				k, err := mrb.defineModuleVM(base, irep.Syms[b])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				regs = c.stack[ci.base:]
				regs[ra] = k.Value()
			case OpEXEC:
				ci.pc = npc
				cls := regs[ra].Class()
				p := mrb.procAlloc(irep.Reps[b])
				p.upper = ci.proc
				p.refinements = ci.refinementScope()
				p.tc = cls
				p.flags |= procScope | procCref
				nci, ok := mrb.cipush(ra, cinfoNone, cls, p, nil, 0, 0)
				if !ok {
					goto raise
				}
				nir := p.irep
				c.stackExtend(nci.base, int(nir.Nregs))
				clear(c.stack[nci.base+1 : nci.base+int(nir.Nregs)])
				nci.pc = 0
				st = stJump
				goto status
			case OpDEF:
				target := regs[ra].Class()
				p := regs[ra+1].proc()
				mid := irep.Syms[b]
				mrb.defineMethodVM(target, mid, p, ci)
				regs[ra] = SymbolValue(mid)
			case OpTDEF:
				target := mrb.crefClass(ci)
				mid := irep.Syms[b]
				p := mrb.makeProc(ci, irep.Reps[cc], opLMethod, false)
				mrb.defineMethodVM(target, mid, p, ci)
				regs[ra] = SymbolValue(mid)
			case OpSDEF:
				ci.pc = npc
				if b := regs[ra].basic(); b != nil && b.frozen {
					mrb.exc = mrb.errExc(mrb.frozenErr(regs[ra]))
					goto raise
				}
				sc, err := mrb.SingletonClass(regs[ra])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				mid := irep.Syms[b]
				p := mrb.makeProc(ci, irep.Reps[cc], opLMethod, false)
				mrb.DefineMethodRaw(sc, mid, Method{Proc: p})
				regs[ra] = SymbolValue(mid)
			case OpALIAS:
				ci.pc = npc
				if err := mrb.AliasMethod(mrb.crefClass(ci), irep.Syms[a], irep.Syms[b]); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpUNDEF:
				mrb.UndefMethod(mrb.crefClass(ci), irep.Syms[a])
			case OpSCLASS:
				ci.pc = npc
				sc, err := mrb.SingletonClass(regs[ra])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				regs[ra] = sc.Value()
			case OpTCLASS:
				regs[ra] = mrb.crefClass(ci).Value()
			case OpDEBUG:
				if h, ok := mrb.debugHooks[b]; ok {
					ci.pc = npc
					if err := h(mrb, ci, regs, a, cc); err != nil {
						mrb.exc = mrb.errExc(err)
						goto raise
					}
					npc = ci.pc // a hook may jump
				}
			case OpERR:
				ci.pc = npc
				mrb.exc = mrb.newExc(mrb.localJumpError, string(irep.Pool[a].Str)).basic()
				goto raise
			case OpSTOP:
				ci.pc = npc
				st, result = mrb.vmStop()
				goto status
			default:
				ci.pc = npc
				x := mrb.opHooks[op]
				insn := Insn{Op: op, A: a, B: b, C: cc, Ext: in.ext,
					Addr: cd.byteAddr(pc), Next: cd.byteAddr(pc + 1)}
				if err := x.hook(mrb, ci, regs, insn); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				if mrb.exc != nil {
					goto raise
				}
				npc = ci.pc // a hook may jump
			}
			if reentrantOps[op] {
				regs = c.stack[ci.base:]
			}
			pc = npc
			continue
		}

	status:
		switch st {
		case stNext, stJump:
			c = mrb.c
			ci = c.cis[c.ci]
			irep = ci.proc.irep
			cd = irep.decoded(mrb)
			regs = c.stack[ci.base:]
			pc = ci.pc
			continue
		case stDone:
			mrb.gcArena = mrb.gcArena[:vmArena]
			mrb.GCProtect(result)
			return result
		case stRaise:
			goto raise
		}

	raise:
		if mrb.exc != nil && mrb.exc.tt == MrbTTBreak {
			st, result = mrb.dispatchBreak()
		} else {
			st = mrb.vmUnwindRaise()
		}
		if st == stDone {
			mrb.gcArena = mrb.gcArena[:vmArena]
			mrb.GCProtect(result)
			return result
		}
		if st == stRaise {
			goto raise
		}
		c = mrb.c
		ci = c.cis[c.ci]
		irep = ci.proc.irep
		cd = irep.decoded(mrb)
		regs = c.stack[ci.base:]
		pc = ci.pc
	}
}

// reentrantOps are the instructions that can run Ruby code or Go hooks
// without leaving the frame (a key's #hash, #to_s/#to_a/#to_hash
// conversions, Class#inherited, a Funcall fallback, OP_DEBUG and extension
// hooks). Such code can grow the value stack, which moves it, so the
// interpreter re-derives regs after them. Sends, returns and raises leave
// through `status`/`raise`, which re-derive it anyway.
var reentrantOps = func() (t [numDecodedOps]bool) {
	for _, op := range []Opcode{OpGETIDX, OpGETIDX0, OpSETIDX, OpKEY_P, OpKARG, OpENTER,
		OpARYCAT, OpARYSPLAT, OpSTRCAT, OpHASH, OpHASHADD, OpHASHCAT,
		OpADDILV, OpSUBILV, opAddILvJmp, opSubILvJmp, OpCLASS, OpMODULE, OpDEBUG} {
		t[op] = true
	}
	for op := int(NumOpcodes); op < 256; op++ {
		t[op] = true // extension opcodes run Go hooks
	}
	return t
}()
