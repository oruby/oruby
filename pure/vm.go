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
						mrb.exc = mrb.goPanicExc(r).basic()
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

// vmExecLoop is the dispatch loop. An instruction that can run Ruby code
// or Go hooks without leaving the frame (a key's #hash, #to_s/#to_a/#to_hash
// conversions, Class#inherited, a Funcall fallback, OP_DEBUG and extension
// hooks) re-derives regs before the next instruction: such code can grow
// the value stack, which moves it. Sends, returns and raises leave through
// `status`/`raise`, which re-derive it anyway.
//
// The loop carries as little as it can from one instruction to the next:
// the compiler spills every value live around the loop at its head, on
// each instruction, because some case calls out while holding it. So the
// frame state lives in memory (vmFrame: loaded where used, written only
// when the frame changes), each case reads the operands it needs from the
// decoded instruction, and the next pc is implicit: the pc++ after the
// switch, which an instruction that jumps prepares by setting pc to its
// target minus one. What is left at the head is pc and the instruction.
func (mrb *MrbState) vmExecLoop(startRaise bool) Value {
	var fs vmFrame
	fs.c = mrb.c
	fs.ci = fs.c.cis[fs.c.ci]
	var pc int
	if !startRaise {
		fs.irep = fs.ci.proc.irep
		if fs.cd = fs.ci.cd; fs.cd == nil {
			fs.cd = fs.irep.decoded(mrb)
			fs.ci.cd = fs.cd
		}
		fs.regs = fs.c.stack[fs.ci.base:]
		pc = fs.ci.pc
	}
	vmArena := len(mrb.gcArena)
	var st int
	if startRaise {
		// a Go panic became mrb.exc (vmExec): unwind it before the first
		// instruction
		st, fs.result = mrb.vmRaiseStatus()
		if st == stDone {
			mrb.gcArena = mrb.gcArena[:vmArena]
			mrb.GCProtect(fs.result)
			return fs.result
		}
		fs.c = mrb.c
		fs.ci = fs.c.cis[fs.c.ci]
		fs.irep = fs.ci.proc.irep
		if fs.cd = fs.ci.cd; fs.cd == nil {
			fs.cd = fs.irep.decoded(mrb)
			fs.ci.cd = fs.cd
		}
		fs.regs = fs.c.stack[fs.ci.base:]
		pc = fs.ci.pc
	}

	for {
		if pc >= len(fs.cd.insns) {
			// ran off the end (no RETURN): behave as RETNIL
			st, fs.result = mrb.vmReturn(fs.c.ci, nilValue)
			goto status
		}
		{
			in := fs.cd.insns[pc]
			op := in.op()
			if opStatEnabled {
				opStatCounts[op&0x1ff]++
				opStatIrep(fs.ci.proc)
			}

			switch op {
			case OpNOP:
			case OpMOVE:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = fs.regs[b]
			case opMovePair:
				fs.regs[in.mpA1()] = fs.regs[in.mpB1()]
				fs.regs[in.mpA2()] = fs.regs[in.mpB2()]
				pc++
			case OpLOADL:
				b, ra := in.b(), int(in.a())
				p := &fs.irep.Pool[b]
				switch p.Type {
				case PoolInt32, PoolInt64:
					fs.regs[ra] = mrb.IntValue(p.Int)
				case PoolFloat:
					fs.regs[ra] = mrb.FloatValue(p.Float)
				case PoolBigint:
					fs.regs[ra] = mrb.bigValue(p.BigInt())
				default:
					fs.regs[ra] = nilValue
				}
			case OpLOADI8:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = IntValue(int64(b))
			case OpLOADINEG:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = IntValue(-int64(b))
			case OpLOADI__1, OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7:
				ra := int(in.a())
				fs.regs[ra] = IntValue(int64(in.op()) - int64(OpLOADI_0))
			case OpLOADI16:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = IntValue(int64(int16(b)))
			case OpLOADI32:
				ra := int(in.a())
				fs.regs[ra] = IntValue(int64(in.imm32()))
			case OpLOADSYM:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = SymbolValue(fs.irep.Syms[b])
			case OpLOADNIL:
				ra := int(in.a())
				fs.regs[ra] = nilValue
			case OpLOADSELF:
				ra := int(in.a())
				fs.regs[ra] = fs.regs[0]
			case OpLOADTRUE:
				ra := int(in.a())
				fs.regs[ra] = trueValue
			case OpLOADFALSE:
				ra := int(in.a())
				fs.regs[ra] = falseValue
			case OpGETGV, OpGETSV:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = mrb.GVGet(fs.irep.Syms[b])
			case OpSETGV, OpSETSV:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				if err := mrb.gvAssign(fs.irep.Syms[b], fs.regs[ra]); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpGETIV:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = mrb.getIV(&fs.cd.ivc[in.x()], fs.regs[0], fs.irep.Syms[b])
			case OpSETIV:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				if err := mrb.setIV(&fs.cd.ivc[in.x()], fs.regs[0], fs.irep.Syms[b], fs.regs[ra]); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpGETCV:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				v, err := mrb.cvGet(fs.ci, fs.irep.Syms[b])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs[ra] = v
			case OpSETCV:
				b, ra := in.b(), int(in.a())
				mrb.cvSet(fs.ci, fs.irep.Syms[b], fs.regs[ra])
			case OpGETCONST:
				b, ra := in.b(), int(in.a())
				kc := &fs.cd.constc[in.x()]
				scope := scopeProc(fs.ci)
				if kc.serial == mrb.constSerial && kc.scope == scope && scope != nil {
					fs.regs[ra] = kc.val
					break
				}
				fs.ci.pc = pc + 1
				v, err := mrb.vmConstGet(fs.ci, fs.irep.Syms[b])
				fs.regs = fs.c.stack[fs.ci.base:]
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				kc.serial, kc.scope, kc.val = mrb.constSerial, scope, v
				mrb.pinNursery(v)
				if scope != nil {
					mrb.pinNursery(scope.val)
				}
				fs.regs[ra] = v
			case OpSETCONST:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				target := mrb.lexicalClass(fs.ci)
				if err := mrb.CheckFrozen(target.Value()); err != nil {
					fs.ci.pc = pc + 1
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				mrb.ConstSet(target, fs.irep.Syms[b], fs.regs[ra])
				// a const_added hook ran Ruby: the stack may have moved, and
				// an exception it raised is pending
				fs.regs = fs.c.stack[fs.ci.base:]
				if mrb.exc != nil {
					goto raise
				}
			case OpGETMCNST:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				cls := fs.regs[ra].Class()
				if cls == nil {
					mrb.exc = mrb.newExc(mrb.typeError, mrb.inspectString(fs.regs[ra])+" is not a class/module").basic()
					goto raise
				}
				var v Value
				var err error
				if cls.privConst != nil && cls.privConst[fs.irep.Syms[b]] {
					v, err = mrb.constPrivate(cls, fs.irep.Syms[b])
				} else {
					v, err = mrb.ConstGet(cls, fs.irep.Syms[b])
				}
				fs.regs = fs.c.stack[fs.ci.base:]
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs[ra] = v
			case OpSETMCNST:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				cls := fs.regs[ra+1].Class()
				if cls == nil {
					mrb.exc = mrb.newExc(mrb.typeError, mrb.inspectString(fs.regs[ra+1])+" is not a class/module").basic()
					goto raise
				}
				if cls.frozen {
					mrb.exc = mrb.errExc(mrb.frozenErr(cls.Value()))
					goto raise
				}
				mrb.ConstSet(cls, fs.irep.Syms[b], fs.regs[ra])
				fs.regs = fs.c.stack[fs.ci.base:]
				if mrb.exc != nil {
					goto raise
				}
			case OpGETUPVAR:
				b, cc, ra := in.b(), in.c(), int(in.a())
				if e := uvenv(fs.ci, int(cc)); e != nil {
					fs.regs[ra] = e.get(int(b))
				} else {
					fs.regs[ra] = nilValue
				}
			case OpSETUPVAR:
				b, cc, ra := in.b(), in.c(), int(in.a())
				if e := uvenv(fs.ci, int(cc)); e != nil {
					e.set(mrb, int(b), fs.regs[ra])
					mrb.wb(&e.RBasic, fs.regs[ra])
				}
			case OpGETIDX:
				ra := int(in.a())
				fs.ci.pc = pc + 1
				if v, ok := mrb.vmFastAref(fs.ci, fs.regs[ra], fs.regs[ra+1]); ok {
					fs.regs = fs.c.stack[fs.ci.base:]
					fs.regs[ra] = v
					break
				}
				if mrb.exc != nil {
					goto raise
				}
				st = mrb.vmSend(sendOp, ra, Sym_aref(mrb), 1, false, &fs.cd.sites[in.x()])
				goto status
			case OpGETIDX0:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				if v, ok := mrb.vmFastAref(fs.ci, fs.regs[b], IntValue(0)); ok {
					fs.regs = fs.c.stack[fs.ci.base:]
					fs.regs[ra] = v
					break
				}
				fs.regs[ra] = fs.regs[b]
				fs.regs[ra+1] = IntValue(0)
				if mrb.exc != nil {
					goto raise
				}
				st = mrb.vmSend(sendOp, ra, Sym_aref(mrb), 1, false, &fs.cd.sites[in.x()])
				goto status
			case OpSETIDX:
				ra := int(in.a())
				fs.ci.pc = pc + 1
				if mrb.vmFastAset(fs.ci, fs.regs[ra], fs.regs[ra+1], fs.regs[ra+2]) {
					fs.regs = fs.c.stack[fs.ci.base:] // it may have run Ruby code, which can move the stack
					break
				}
				if mrb.exc != nil {
					goto raise
				}
				st = mrb.vmSend(sendOp, ra, Sym_aset(mrb), 2, false, &fs.cd.sites[in.x()])
				goto status
			case OpJMP:
				tgt := in.jmpTarget()
				back := tgt <= pc
				pc = tgt - 1
				fs.ci.pc = pc + 1
				if back && mrb.intr.Load() != 0 {
					if mrb.vmSafepoint() {
						goto raise
					}
					fs.regs = fs.c.stack[fs.ci.base:]
				}
			case OpJMPIF:
				ra := int(in.a())
				if fs.regs[ra].Truthy() {
					tgt := in.jmpTarget()
					back := tgt <= pc
					pc = tgt - 1
					fs.ci.pc = pc + 1
					if back && mrb.intr.Load() != 0 {
						if mrb.vmSafepoint() {
							goto raise
						}
						fs.regs = fs.c.stack[fs.ci.base:]
					}
				}
			case OpJMPNOT:
				ra := int(in.a())
				if !fs.regs[ra].Truthy() {
					tgt := in.jmpTarget()
					back := tgt <= pc
					pc = tgt - 1
					fs.ci.pc = pc + 1
					if back && mrb.intr.Load() != 0 {
						if mrb.vmSafepoint() {
							goto raise
						}
						fs.regs = fs.c.stack[fs.ci.base:]
					}
				}
			case OpJMPNIL:
				ra := int(in.a())
				if fs.regs[ra].IsNil() {
					tgt := in.jmpTarget()
					back := tgt <= pc
					pc = tgt - 1
					fs.ci.pc = pc + 1
					if back && mrb.intr.Load() != 0 {
						if mrb.vmSafepoint() {
							goto raise
						}
						fs.regs = fs.c.stack[fs.ci.base:]
					}
				}
			case OpJMPUW:
				fs.ci.pc = pc + 1
				st = mrb.vmJumpUW(in.jmpTarget())
				goto status
			case OpEXCEPT:
				ra := int(in.a())
				fs.regs[ra] = objValue(mrb.exc)
				mrb.exc = nil
			case OpRESCUE:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				ok, err := mrb.rescueMatch(fs.regs[ra], fs.regs[b])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs = fs.c.stack[fs.ci.base:]
				fs.regs[b] = BoolValue(ok)
			case OpRAISEIF:
				ra := int(in.a())
				fs.ci.pc = pc + 1
				v := fs.regs[ra]
				if v.IsNil() {
					mrb.exc = nil
					break
				}
				mrb.exc = v.basic()
				if v.Type() == MrbTTBreak {
					st, fs.result = mrb.dispatchBreak()
					goto status
				}
				goto raise
			case OpMATCHERR:
				ra := int(in.a())
				fs.ci.pc = pc + 1
				if !fs.regs[ra].Truthy() {
					mrb.exc = mrb.newExc(mrb.errClass("NoMatchingPatternError", mrb.standardError), "pattern not matched").basic()
					goto raise
				}
			case opDefinedIvar:
				b, ra := in.b(), int(in.a())
				// `defined?(@x)` while Kernel#__defined_ivar? is the builtin
				self := fs.regs[0]
				if site := &fs.cd.sites[in.x()]; site.m.special == methodDefinedIvar {
					if cls := mrb.ClassOf(self); site.cls == cls && site.serial == cls.serial {
						fs.regs[ra] = mrb.definedIvarOf(self, fs.irep.Syms[b])
						fs.regs[ra+1] = SymbolValue(fs.irep.Syms[b])
						pc += 2
						break
					}
				}
				fs.regs[ra] = self // only the LOADSELF
			case opArrayHash:
				b, ra := int(in.b()), int(in.a())
				// `[x, y].hash` while the send's site holds the builtin
				// Array#hash: hashed from the registers, no Array made
				if site := &fs.cd.sites[in.x()]; site.m.special == methodAryHash && site.cls == mrb.arrayClass && site.serial == mrb.arrayClass.serial {
					fs.ci.pc = pc + 2
					fs.regs[ra] = mrb.elemsHash(fs.regs[ra:ra+b], nil)
					if mrb.exc != nil {
						goto raise
					}
					pc++ // and the SEND0
					break
				}
				fs.regs[ra] = mrb.AryNewFrom(fs.regs[ra : ra+b]) // only the ARRAY
			case opFwdSend:
				ra, c := int(in.a()), in.c()
				// recv.m(*a, **k, &b) with the elements of a as the
				// arguments, no Array or Hash made, while k has none
				if v := fs.regs[in.b()]; v.Type() == MrbTTArray && len(v.ary().a) < callMaxArgs && ra+len(v.ary().a) < int(fs.irep.Nregs) && !endsInMarkedKw(v.ary().a) {
					kwOK := true
					j := pc + 3
					if c&1 != 0 {
						kw := fs.regs[fs.cd.insns[pc+4].b()]
						kwOK = kw.Type() == MrbTTHash && kw.hash().size() == 0
						j += 3
					}
					if kwOK {
						blk := nilValue
						if c&2 != 0 {
							blk = fs.regs[fs.cd.insns[j].b()]
							j++
						}
						snd := fs.cd.insns[j]
						sa := int(snd.a())
						elems := v.ary().a
						n := len(elems)
						fs.ci.pc = j + 1
						copy(fs.regs[sa+1:], elems)
						kind := sendNormal
						if op := snd.op(); op == OpSSEND || op == OpSSENDB {
							fs.regs[sa] = fs.regs[0]
							kind = sendSelf
						}
						if c&2 != 0 {
							fs.regs[sa+n+1] = blk
						}
						site := &fs.cd.sites[in.x()]
						if site.pickedForOtherArgc(uint8(n)) {
							*site = callCache{listed: site.listed}
						}
						st = mrb.vmSend(kind, sa, fs.irep.Syms[snd.b()], uint16(n), c&2 != 0, site)
						goto status
					}
				}
				fs.regs[ra] = nilValue // only the LOADNIL
			case opSplatSend:
				ra := int(in.a())
				// the arguments and the block slot must lie within this
				// frame's registers: a Go method that calls back into Ruby
				// pushes that frame above them (frameTop)
				if v := fs.regs[fs.cd.insns[pc+1].b()]; v.Type() == MrbTTArray && len(v.ary().a) < callMaxArgs && ra+len(v.ary().a) < int(fs.irep.Nregs) && !endsInMarkedKw(v.ary().a) {
					snd := fs.cd.insns[pc+3]
					sa := int(snd.a())
					elems := v.ary().a
					n := len(elems)
					fs.ci.pc = pc + 4
					copy(fs.regs[sa+1:], elems)
					kind := sendNormal
					if snd.op() == OpSSEND {
						fs.regs[sa] = fs.regs[0]
						kind = sendSelf
					}
					site := &fs.cd.sites[in.x()]
					if site.pickedForOtherArgc(uint8(n)) {
						// the site chose a fast path for another length
						*site = callCache{listed: site.listed}
					}
					st = mrb.vmSend(kind, sa, fs.irep.Syms[snd.b()], uint16(n), false, site)
					goto status
				}
				fs.regs[ra] = nilValue // only the LOADNIL
			case opMoveSend0:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = fs.regs[b]
				in = fs.cd.insns[pc+1]
				pc++
				fs.ci.pc = pc + 1
				fallthrough
			case OpSEND, OpSEND0, OpSSEND, OpSSEND0:
				b, cc, ra := in.b(), in.c(), int(in.a())
				fs.ci.pc = pc + 1
				kind := sendNormal
				if in.op() == OpSSEND || in.op() == OpSSEND0 {
					fs.regs[ra] = fs.regs[0]
					kind = sendSelf
				}
				site := &fs.cd.sites[in.x()]
				// The fast paths below hold what the site cached without a
				// refinement scope; a `using` later in this frame, or a
				// refined block, must look the method up again (vmSend).
				unrefined := !mrb.hasRefinements || (fs.ci.using == nil && fs.ci.proc.refinements == nil)
				if site.inlineKind != inlineNone && unrefined {
					switch site.inlineKind {
					case inlineIrep:
						// a cached bytecode method: push its frame and continue in it
						// here (invokeIrep without the call and the status trip)
						if fs.c.ci+1 < len(fs.c.cis) {
							recv := fs.regs[ra]
							cls := mrb.classOfInline(recv)
							if cls == nil {
								cls = mrb.ClassOf(recv)
							}
							if site.cls == cls && site.serial == cls.serial {
								if callProfEnabled {
									mrb.callProfCount(cls, site.mid)
								}
								if rbProfEnabled {
									rbProfPoll(mrb)
								}
								argc := int(site.argc)
								fs.regs[ra+argc+1] = nilValue // no block
								p := site.m.Proc
								base := fs.ci.base + ra
								fs.c.ci++
								ci := fs.c.cis[fs.c.ci]
								fs.ci = ci
								ci.n = uint8(argc)
								ci.kw = false
								ci.kwFresh = false
								ci.nkw = 0
								if len(ci.kwbuf) != 0 {
									clear(ci.kwbuf)
									ci.kwbuf = ci.kwbuf[:0]
								}
								ci.cci = cinfoNone
								ci.vis = 0
								ci.mid = site.name()
								ci.proc = p
								ci.cd = site.cd
								ci.blk = nil
								ci.lazyP = nil
								ci.base = base
								ci.pc = 0
								ci.env = nil
								ci.tc = site.owner
								ci.acc = ra
								ci.svar = svarSlot{}
								if ci.using != nil {
									ci.using = nil
								}
								fs.irep = p.irep
								fs.cd = site.cd
								n := int(fs.irep.Nregs)
								if n < 4 {
									n = 4
								}
								if base+n > len(fs.c.stack) {
									fs.c.stackGrow(base + n)
								}
								fs.regs = fs.c.stack[base:]
								if site.skipEnter && p.snapshot == nil {
									if pos := argc + 2; int(fs.irep.Nlocals) > pos {
										clear(fs.regs[pos:fs.irep.Nlocals])
									}
									ci.pc = 1
								}
								pc = ci.pc
								continue
							}
						}
					case inlineGoNoFL:
						recv := fs.regs[ra]
						cls := mrb.classOfInline(recv)
						if cls == nil {
							cls = mrb.ClassOf(recv)
						}
						if site.cls == cls && site.serial == cls.serial {
							if callProfEnabled {
								mrb.callProfCount(cls, site.mid)
							}
							res := mrb.callGoFrameless(site.m.Func, recv, site.mid)
							if mrb.exc != nil {
								goto raise
							}
							if !site.leaf {
								fs.regs = fs.c.stack[fs.ci.base:]
							}
							fs.regs[ra] = res
							if len(mrb.gcArena) != vmArena {
								mrb.gcArena = mrb.gcArena[:vmArena]
							}
							pc++
							continue
						}
					case inlineGoPlain:
						if res, hit := mrb.callGoPlain(site, fs.regs, ra); hit {
							if callProfEnabled {
								mrb.callProfCount(site.cls, site.mid)
							}
							if mrb.exc != nil {
								goto raise
							}
							if !site.leaf {
								fs.regs = fs.c.stack[fs.ci.base:]
							}
							fs.regs[ra] = res
							if len(mrb.gcArena) != vmArena {
								mrb.gcArena = mrb.gcArena[:vmArena]
							}
							pc++
							continue
						}
					case inlineGoSpecial:
						if res, hit := mrb.callGoSpecial(site, fs.regs, ra); hit {
							if callProfEnabled {
								mrb.callProfCount(site.cls, site.mid)
							}
							if mrb.exc != nil {
								goto raise
							}
							if !site.leaf {
								fs.regs = fs.c.stack[fs.ci.base:]
							}
							fs.regs[ra] = res
							if len(mrb.gcArena) != vmArena {
								mrb.gcArena = mrb.gcArena[:vmArena]
							}
							pc++
							continue
						}
					}
				}
				st = mrb.vmSend(kind, ra, fs.irep.Syms[b], cc, false, site)
				goto status
			case OpSENDB, OpSSENDB:
				b, cc, ra := in.b(), in.c(), int(in.a())
				fs.ci.pc = pc + 1
				kind := sendNormal
				if in.op() == OpSSENDB {
					fs.regs[ra] = fs.regs[0]
					kind = sendSelf
				}
				site := &fs.cd.sites[in.x()]
				// Option C: VM-inline Integer#times and Array#each at OpSENDB
				// when called with 0 args and a simple bytecode block.
				if site.argc == 0 && (!mrb.hasRefinements || (fs.ci.using == nil && fs.ci.proc.refinements == nil)) {
					recv := fs.regs[ra]
					cls := mrb.classOfInline(recv)
					if cls == nil {
						cls = mrb.ClassOf(recv)
					}
					if site.cls == cls && site.serial == cls.serial {
						if bv := fs.regs[ra+1]; bv.Type() == MrbTTProc {
							switch site.m.special {
							case methodIntTimes:
								if recv.IsInt() {
									n := recv.Int()
									if n <= 0 {
										fs.regs[ra] = recv
										pc++
										continue
									}
									if br, ok := mrb.newBlockRunner(bv); ok {
										err := br.run(func() error {
											for i := int64(0); i < n; i++ {
												if _, e := br.call1(IntValue(i)); e != nil {
													return e
												}
											}
											return nil
										})
										fs.regs = fs.c.stack[fs.ci.base:]
										if err != nil {
											mrb.RaiseError(err)
											goto raise
										}
										fs.regs[ra] = recv
										pc++
										continue
									}
								}
							case methodAryEach:
								if recv.Type() == MrbTTArray {
									ary := recv.ary()
									if len(ary.a) == 0 {
										fs.regs[ra] = recv
										pc++
										continue
									}
									if br, ok := mrb.newBlockRunner(bv); ok {
										err := br.run(func() error {
											for i := 0; i < len(ary.a); i++ {
												if _, e := br.call1(ary.a[i]); e != nil {
													return e
												}
											}
											return nil
										})
										fs.regs = fs.c.stack[fs.ci.base:]
										if err != nil {
											mrb.RaiseError(err)
											goto raise
										}
										fs.regs[ra] = recv
										pc++
										continue
									}
								}
							}
						}
					}
				}
				// a cached bytecode method with a block operand (invokeIrepBlock):
				// push its frame and continue in it here
				if site.inlineKind == inlineIrep && fs.c.ci+1 < len(fs.c.cis) && (!mrb.hasRefinements || (fs.ci.using == nil && fs.ci.proc.refinements == nil)) {
					recv := fs.regs[ra]
					cls := mrb.classOfInline(recv)
					if cls == nil {
						cls = mrb.ClassOf(recv)
					}
					argc := int(site.argc)
					bv := fs.regs[ra+argc+1]
					if site.cls == cls && site.serial == cls.serial && (bv == nilValue || bv.Type() == MrbTTProc) {
						if callProfEnabled {
							mrb.callProfCount(cls, site.mid)
						}
						if rbProfEnabled {
							rbProfPoll(mrb)
						}
						var blk *RProc
						if bv != nilValue {
							blk = bv.proc()
						}
						p := site.m.Proc
						base := fs.ci.base + ra
						fs.c.ci++
						ci := fs.c.cis[fs.c.ci]
						fs.ci = ci
						ci.n = uint8(argc)
						ci.kw = false
						ci.kwFresh = false
						ci.nkw = 0
						if len(ci.kwbuf) != 0 {
							clear(ci.kwbuf)
							ci.kwbuf = ci.kwbuf[:0]
						}
						ci.cci = cinfoNone
						ci.vis = 0
						ci.mid = site.name()
						ci.proc = p
						ci.cd = site.cd
						ci.blk = blk
						ci.lazyP = nil
						ci.base = base
						ci.pc = 0
						ci.env = nil
						ci.tc = site.owner
						ci.acc = ra
						ci.svar = svarSlot{}
						if ci.using != nil {
							ci.using = nil
						}
						fs.irep = p.irep
						fs.cd = site.cd
						n := int(fs.irep.Nregs)
						if n < 4 {
							n = 4
						}
						if base+n > len(fs.c.stack) {
							fs.c.stackGrow(base + n)
						}
						fs.regs = fs.c.stack[base:]
						if site.skipEnter && p.snapshot == nil {
							if pos := argc + 2; int(fs.irep.Nlocals) > pos {
								clear(fs.regs[pos:fs.irep.Nlocals])
							}
							ci.pc = 1
						}
						pc = ci.pc
						continue
					}
				}
				st = mrb.vmSend(kind, ra, fs.irep.Syms[b], cc, true, site)
				goto status
			case OpCALL:
				fs.ci.pc = pc + 1
				st = mrb.vmCallSelfProc()
				goto status
			case OpBLKCALL:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				// a bytecode block: push its frame and continue in it here
				// (vm_call_proc without the call and the status trip)
				if v := fs.regs[ra]; v.Type() == MrbTTProc && v.proc().irep != nil && fs.c.ci+1 < len(fs.c.cis) {
					p := v.proc()
					if lazyCheck {
						checkLive(p)
					}
					argc := int(b)
					base := fs.ci.base + ra
					fs.c.ci++
					fs.ci = fs.c.cis[fs.c.ci]
					fs.ci.n, fs.ci.kw, fs.ci.cci, fs.ci.vis = uint8(argc), false, cinfoNone, 0
					fs.ci.mid, fs.ci.proc, fs.ci.blk, fs.ci.lazyP = 0, p, nil, nil
					fs.ci.base, fs.ci.pc, fs.ci.env, fs.ci.tc, fs.ci.acc = base, 0, nil, p.targetClass(), ra
					fs.ci.svar, fs.ci.nkw, fs.ci.kwFresh = svarSlot{}, 0, false
					fs.irep = p.irep
					fs.cd = fs.irep.decoded(mrb)
					fs.ci.cd = fs.cd
					fs.c.stackExtend(base, int(fs.irep.Nregs)+1)
					fs.regs = fs.c.stack[base:]
					// the block slot and the locals start nil; registers past
					// the locals are written before they are read
					if nl := int(fs.irep.Nlocals); nl > argc+1 {
						clear(fs.regs[argc+1 : nl])
					} else {
						fs.regs[argc+1] = nilValue
					}
					if p.env != nil {
						fs.ci.mid = p.env.mid
						fs.regs[0] = p.env.get(0)
					}
					pc = 0
					// a block with required parameters only: do the ENTER's
					// work here (vmEnter's fast paths) and start after it
					if m1 := int(fs.cd.sc.reqOnly); m1 >= 0 && p.snapshot == nil {
						switch {
						case argc == m1:
							pc = 1
						case p.strict():
							// a lambda's ENTER raises the ArgumentError
						case argc < m1:
							// missing ones are nil; a lone Array is spread
							// over them by the ENTER
							if argc != 1 || fs.regs[1].Type() != MrbTTArray {
								clear(fs.regs[argc+1 : m1+2])
								fs.ci.n = uint8(m1)
								pc = 1
							}
						default:
							// extra ones are dropped
							clear(fs.regs[m1+1 : argc+1])
							fs.ci.n = uint8(m1)
							pc = 1
						}
						fs.ci.pc = pc
					}
					continue
				}
				st = mrb.vmBlkCall(ra, int(b))
				goto status
			case OpSUPER:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				st = mrb.vmSuper(ra, b, &fs.cd.sites[in.x()])
				goto status
			case OpARGARY:
				b, ra := in.b(), int(in.a())
				if err := mrb.vmArgary(fs.ci, fs.regs, ra, b); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpENTER:
				aspec := in.aspec()
				fs.ci.pc = pc + 1
				if err := mrb.vmEnter(fs.ci, aspec); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				if leaf := fs.ci.proc.snapshot; leaf != nil && leaf.run != nil {
					if callProfEnabled {
						callProfNote("snapshot: " + leaf.name)
					}
					var args []Value
					if leaf.chain != nil && leaf.chain.spec.IVar != "" {
						args = fs.c.stack[fs.ci.base+1 : fs.ci.base+2]
					}
					v, err := leaf.run(mrb, fs.c.stack[fs.ci.base], args, nilValue, mrb.AotTopCtx(), nil)
					if err != nil {
						mrb.exc = mrb.errExc(err)
						goto raise
					}
					st, fs.result = mrb.vmReturn(fs.c.ci, v)
					goto status
				}
				pc = fs.ci.pc - 1                 // vmEnter skips the initializers of given optionals
				fs.regs = fs.c.stack[fs.ci.base:] // vmEnter may have run Ruby code (#to_hash)
			case OpKEY_P:
				b, ra := in.b(), int(in.a())
				kd := fs.regs[enterKwpos(fs.irep)]
				ok := false
				if fs.ci.nkw > 0 {
					ok = fs.ci.kwFind(SymbolValue(fs.irep.Syms[b])) >= 0
				} else if kd.Type() == MrbTTHash {
					_, ok = kd.hash().get(mrb, SymbolValue(fs.irep.Syms[b]))
				}
				fs.regs = fs.c.stack[fs.ci.base:]
				fs.regs[ra] = BoolValue(ok)
			case OpKARG:
				b, ra := in.b(), int(in.a())
				k := SymbolValue(fs.irep.Syms[b])
				if fs.ci.nkw > 0 {
					// keywords passed without a Hash (CallInfo.kwbuf)
					v, ok := fs.ci.kwTake(k)
					if !ok {
						mrb.exc = mrb.missingKeywords(fs.ci, fs.irep, k)
						goto raise
					}
					fs.regs[ra] = v
					break
				}
				kd := fs.regs[enterKwpos(fs.irep)]
				if kd.Type() != MrbTTHash {
					mrb.exc = mrb.missingKeywords(fs.ci, fs.irep, k)
					goto raise
				}
				v, ok := kd.hash().delete(mrb, k)
				if !ok {
					mrb.exc = mrb.missingKeywords(fs.ci, fs.irep, k)
					goto raise
				}
				fs.regs = fs.c.stack[fs.ci.base:]
				fs.regs[ra] = v
			case OpKEYEND:
				if fs.ci.nkw > 0 {
					if _, ok := fs.ci.kwUnused(); ok {
						mrb.exc = mrb.unknownKeywords(fs.ci.kwUnusedAll())
						goto raise
					}
					break
				}
				kd := fs.regs[enterKwpos(fs.irep)]
				if kd.Type() == MrbTTHash && kd.hash().size() > 0 {
					aspec := MrbAspec(uint32(fs.irep.Iseq[1])<<16 | uint32(fs.irep.Iseq[2])<<8 | uint32(fs.irep.Iseq[3]))
					if aspec.kdict() != 0 {
						mrb.exc = mrb.newExc(mrb.argumentError, "no keywords accepted").basic()
					} else {
						mrb.exc = mrb.unknownKeywords(hashKeysOf(kd))
					}
					goto raise
				}
			case OpRETURN:
				ra := int(in.a())
				v := fs.regs[ra]
				// a plain frame entered from Go (Yield, Funcall) returns
				// straight to it
				if fs.ci.cci == cinfoDirect && fs.ci.env == nil && fs.ci.blk == nil && len(fs.cd.sc.catch) == 0 {
					fs.ci.proc = nil
					fs.c.ci--
					mrb.exc = nil
					if len(mrb.gcArena) != vmArena {
						mrb.gcArena = mrb.gcArena[:vmArena]
					}
					if v != 0 && v&7 == 0 {
						mrb.GCProtect(v)
					}
					return v
				}
				// a plain frame (called from bytecode, nothing captured, no
				// ensure) returns in place; the rest unwinds
				// (cinfoNew frames too: an in-place path for them measured
				// no gain and slowed other returns)
				if fs.ci.cci == cinfoNone && fs.ci.env == nil && len(fs.cd.sc.catch) == 0 && fs.c.ci > 0 {
					base := fs.ci.base
					if fs.ci.blk != nil {
						fs.c.dropBlock(fs.ci)
					}
					fs.ci.proc = nil
					fs.c.ci--
					fs.c.stack[base] = v
					mrb.exc = nil
					mrb.gcArena = mrb.gcArena[:vmArena]
					if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
						if mrb.nurseryStart != 0 {
							mrb.MinorGC()
						} else {
							mrb.FullGC()
						}
					}
					fs.ci = fs.c.cis[fs.c.ci]
					fs.irep = fs.ci.proc.irep
					if fs.cd = fs.ci.cd; fs.cd == nil {
						fs.cd = fs.irep.decoded(mrb)
						fs.ci.cd = fs.cd
					}
					if mrb.intr.Load() != 0 && mrb.vmSafepoint() {
						goto raise
					}
					fs.regs = fs.c.stack[fs.ci.base:]
					pc = fs.ci.pc
					continue
				}
				fs.ci.pc = pc + 1
				st, fs.result = mrb.vmReturn(fs.c.ci, v)
				goto status
			case OpRETSELF, OpRETNIL, OpRETTRUE, OpRETFALSE:
				v := fs.regs[0]
				switch in.op() {
				case OpRETNIL:
					v = nilValue
				case OpRETTRUE:
					v = trueValue
				case OpRETFALSE:
					v = falseValue
				}
				if fs.ci.cci == cinfoNone && fs.ci.env == nil && len(fs.cd.sc.catch) == 0 && fs.c.ci > 0 {
					base := fs.ci.base
					if fs.ci.blk != nil {
						fs.c.dropBlock(fs.ci)
					}
					fs.ci.proc = nil
					fs.c.ci--
					fs.c.stack[base] = v
					mrb.exc = nil
					mrb.gcArena = mrb.gcArena[:vmArena]
					if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
						if mrb.nurseryStart != 0 {
							mrb.MinorGC()
						} else {
							mrb.FullGC()
						}
					}
					fs.ci = fs.c.cis[fs.c.ci]
					fs.irep = fs.ci.proc.irep
					if fs.cd = fs.ci.cd; fs.cd == nil {
						fs.cd = fs.irep.decoded(mrb)
						fs.ci.cd = fs.cd
					}
					if mrb.intr.Load() != 0 && mrb.vmSafepoint() {
						goto raise
					}
					fs.regs = fs.c.stack[fs.ci.base:]
					pc = fs.ci.pc
					continue
				}
				fs.ci.pc = pc + 1
				st, fs.result = mrb.vmReturn(fs.c.ci, v)
				goto status
			case OpRETURN_BLK:
				ra := int(in.a())
				fs.ci.pc = pc + 1
				st, fs.result = mrb.vmReturnBlk(ra)
				goto status
			case OpBREAK:
				ra := int(in.a())
				st, fs.result = mrb.vmBreak(ra)
				goto status
			case OpBLKPUSH:
				b, cc, ra := in.b(), in.c(), int(in.a())
				fs.ci.pc = pc + 1
				v, err := mrb.vmBlkpush(fs.ci, fs.regs, b)
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				if cc == 0 {
					// not just `yield` (BLKPUSH+BLKCALL, code.go fs.c=1): the
					// block becomes a value Ruby code can keep
					mrb.noteEscape(v, "BLKPUSH", fs.ci.mid)
					escapeValue(v)
				}
				fs.regs[ra] = v
			case OpADD, OpSUB, OpMUL, OpDIV:
				ra := int(in.a())
				if x, y := fs.regs[ra], fs.regs[ra+1]; x.IsInt() && y.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					if z, ok := intAddSub(in.op(), x.Int(), y.Int()); ok {
						fs.regs[ra] = IntValue(z)
						break
					}
				}
				if v, ok := mrb.vmFastArith(fs.ci, in.op(), fs.regs[ra], fs.regs[ra+1]); ok {
					fs.regs[ra] = v
					if mrb.exc != nil {
						fs.ci.pc = pc + 1
						goto raise
					}
					break
				}
				fs.ci.pc = pc + 1
				st = mrb.vmSend(sendOp, ra, arithSym(mrb, in.op()), 1, false, &fs.cd.sites[in.x()])
				goto status
			case OpADDI, OpSUBI:
				b, ra := in.b(), int(in.a())
				aop := OpADD
				if in.op() == OpSUBI {
					aop = OpSUB
				}
				if x := fs.regs[ra]; x.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					if z, ok := intAddSub(aop, x.Int(), int64(b)); ok {
						fs.regs[ra] = IntValue(z)
						break
					}
				}
				if v, ok := mrb.vmFastArith(fs.ci, aop, fs.regs[ra], IntValue(int64(b))); ok {
					fs.regs[ra] = v
					break
				}
				fs.regs[ra+1] = IntValue(int64(b))
				fs.ci.pc = pc + 1
				st = mrb.vmSend(sendOp, ra, arithSym(mrb, aop), 1, false, &fs.cd.sites[in.x()])
				goto status
			case OpADDILV, OpSUBILV:
				cc, ra := in.c(), int(in.a())
				if x := fs.regs[ra]; x.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					var z int64
					if in.op() == OpSUBILV {
						z = x.Int() - int64(cc)
					} else {
						z = x.Int() + int64(cc)
					}
					if fitsFixnum(z) {
						fs.regs[ra] = IntValue(z)
						break
					}
				}
				fs.ci.pc = pc + 1
				if err := mrb.addILV(in.op() == OpSUBILV, ra, cc); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs = fs.c.stack[fs.ci.base:] // it may have run Ruby code, which can move the stack
			case OpEQ, OpLT, OpLE, OpGT, OpGE:
				ra := int(in.a())
				if x, y := fs.regs[ra], fs.regs[ra+1]; x.IsInt() && y.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					fs.regs[ra] = BoolValue(intCompare(in.op(), x.Int(), y.Int()))
					break
				}
				if v, ok := mrb.vmFastCompare(fs.ci, in.op(), fs.regs[ra], fs.regs[ra+1]); ok {
					fs.regs[ra] = v
					break
				}
				fs.ci.pc = pc + 1
				st = mrb.vmSend(sendOp, ra, arithSym(mrb, in.op()), 1, false, &fs.cd.sites[in.x()])
				goto status
			case opCmpJmpIf, opCmpJmpNot:
				p0 := pc
				ra, cop := in.cjA(), in.cjCop()
				var v Value
				var ok bool
				if x, y := fs.regs[ra], fs.regs[ra+1]; x.IsInt() && y.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					v, ok = BoolValue(intCompare(cop, x.Int(), y.Int())), true
				} else {
					v, ok = mrb.vmFastCompare(fs.ci, cop, fs.regs[ra], fs.regs[ra+1])
				}
				if !ok {
					// the operator method runs; the jump after it then runs
					// as an instruction of its own (fs.ci.pc is pc+1)
					fs.ci.pc = pc + 1
					st = mrb.vmSend(sendOp, ra, arithSym(mrb, cop), 1, false, &fs.cd.sites[in.cjSite()])
					goto status
				}
				fs.regs[ra] = v
				if v.Truthy() == (in.op() == opCmpJmpIf) {
					pc = in.cjTarget() - 1
				} else {
					pc++
				}
				fs.ci.pc = pc + 1
				if pc < p0 && mrb.intr.Load() != 0 {
					if mrb.vmSafepoint() {
						goto raise
					}
					fs.regs = fs.c.stack[fs.ci.base:]
				}
			case opMoveCmpImm:
				p0 := pc
				ra := in.mciA()
				src := fs.regs[in.mciB()]
				if src.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					imm := in.mciImm()
					r := intCompare(in.mciCop(), src.Int(), imm)
					fs.regs[ra] = BoolValue(r)
					fs.regs[ra+1] = IntValue(imm)
					if r != in.mciNot() {
						pc = in.mciTarget() - 1
					} else {
						pc += 3
					}
					fs.ci.pc = pc + 1
					if pc < p0 && mrb.intr.Load() != 0 {
						if mrb.vmSafepoint() {
							goto raise
						}
						fs.regs = fs.c.stack[fs.ci.base:]
					}
					break
				}
				fs.regs[ra] = src // only the MOVE; LOADI and compare+jump follow
			case opMoveCmpReg:
				p0 := pc
				ra := in.mcrA()
				x, y := fs.regs[in.mcrB1()], fs.regs[in.mcrB2()]
				if x.IsInt() && y.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					r := intCompare(in.mcrCop(), x.Int(), y.Int())
					fs.regs[ra] = BoolValue(r)
					fs.regs[ra+1] = y
					if r != in.mcrNot() {
						pc = in.mcrTarget() - 1
					} else {
						pc += 3
					}
					fs.ci.pc = pc + 1
					if pc < p0 && mrb.intr.Load() != 0 {
						if mrb.vmSafepoint() {
							goto raise
						}
						fs.regs = fs.c.stack[fs.ci.base:]
					}
					break
				}
				fs.regs[ra] = x // only the first MOVE
			case opMoveAddImm:
				ra := in.maiA()
				src := fs.regs[in.maiB()]
				if src.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					aop := OpADD
					if in.maiSub() {
						aop = OpSUB
					}
					if z, ok := intAddSub(aop, src.Int(), in.maiImm()); ok {
						fs.regs[ra] = IntValue(z)
						pc++
						fs.ci.pc = pc + 1
						break
					}
				}
				fs.regs[ra] = src // only the MOVE
			case opMoveArith:
				ra := in.maA()
				x, y := fs.regs[ra-1], fs.regs[in.maB()]
				if x.IsInt() && y.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					aop := OpADD
					if in.maSub() {
						aop = OpSUB
					}
					if z, ok := intAddSub(aop, x.Int(), y.Int()); ok {
						fs.regs[ra-1] = IntValue(z)
						fs.regs[ra] = y
						pc++
						fs.ci.pc = pc + 1
						break
					}
				}
				fs.regs[ra] = y // only the MOVE
			case opAddILvJmp, opSubILvJmp:
				p0 := pc
				ra, imm := in.ailA(), in.ailImm()
				if x := fs.regs[ra]; x.IsInt() && !mrb.bopRedefined && (!mrb.hasRefinements || len(fs.ci.refinementScope()) == 0) {
					aop := OpADD
					if in.op() == opSubILvJmp {
						aop = OpSUB
					}
					if z, ok := intAddSub(aop, x.Int(), int64(imm)); ok {
						fs.regs[ra] = IntValue(z)
						pc = in.ailTarget() - 1
						fs.ci.pc = pc + 1
						if pc < p0 && mrb.intr.Load() != 0 {
							if mrb.vmSafepoint() {
								goto raise
							}
							fs.regs = fs.c.stack[fs.ci.base:]
						}
						break
					}
				}
				// not an Integer: the ADDILV's work; the JMP runs next
				fs.ci.pc = pc + 1
				if err := mrb.addILV(in.op() == opSubILvJmp, ra, imm); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs = fs.c.stack[fs.ci.base:] // it may have run Ruby code, which can move the stack
			case opInvalid:
				mrb.exc = mrb.newExc(mrb.scriptErrorClass(), fs.cd.sc.err).basic()
				goto raise
			case OpARRAY:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = mrb.AryNewFrom(fs.regs[ra : ra+int(b)])
			case OpARRAY2:
				b, cc, ra := in.b(), in.c(), int(in.a())
				fs.regs[ra] = mrb.AryNewFrom(fs.regs[b : int(b)+int(cc)])
			case OpARYCAT:
				ra := int(in.a())
				if fs.regs[ra].IsNil() {
					fs.regs[ra] = mrb.AryNew()
				}
				// an Array's elements go in directly: no copy of it first
				src := fs.regs[ra+1]
				if src.Type() != MrbTTArray {
					splat, err := mrb.splat(src)
					if err != nil {
						mrb.exc = mrb.errExc(err)
						goto raise
					}
					fs.regs = fs.c.stack[fs.ci.base:] // it may have run Ruby code, which can move the stack
					src = splat
				}
				if fs.regs[ra].Type() != MrbTTArray {
					mrb.exc = mrb.newExc(mrb.typeError, "expected Array").basic()
					goto raise
				}
				ary := fs.regs[ra].ary()
				elems := src.ary().a
				ary.a = aryCat(ary.a, elems)
				mrb.wbSlice(&ary.RBasic, elems)
			case OpARYPUSH:
				b, ra := in.b(), int(in.a())
				ary := fs.regs[ra].ary()
				pushVals := fs.regs[ra+1 : ra+1+int(b)]
				ary.a = aryCat(ary.a, pushVals)
				mrb.wbSlice(&ary.RBasic, pushVals)
			case OpARYSPLAT:
				ra := int(in.a())
				v, err := mrb.splat(fs.regs[ra])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs = fs.c.stack[fs.ci.base:]
				fs.regs[ra] = v
			case OpAREF:
				b, cc, ra := in.b(), in.c(), int(in.a())
				v := fs.regs[b]
				if v.Type() == MrbTTArray {
					fs.regs[ra] = aryEntry(v.ary().a, int(cc))
				} else if cc == 0 {
					fs.regs[ra] = v
				} else {
					fs.regs[ra] = nilValue
				}
			case OpASET:
				b, cc, ra := in.b(), in.c(), int(in.a())
				ary := fs.regs[b].ary()
				mrb.arySet(ary, int(cc), fs.regs[ra])
			case OpAPOST:
				b, cc, ra := in.b(), in.c(), int(in.a())
				fs.regs[ra] = mrb.vmApost(fs.regs[ra], fs.regs[ra:], int(b), int(cc))
			case OpINTERN:
				ra := int(in.a())
				fs.regs[ra] = SymbolValue(mrb.InternBytes(fs.regs[ra].Bytes()))
			case OpSYMBOL:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = SymbolValue(mrb.InternBytes(fs.irep.Pool[b].Str))
			case OpSTRING:
				b, ra := in.b(), int(in.a())
				fs.regs[ra] = mrb.StrNewBytes(fs.irep.Pool[b].Str)
			case opFString:
				b, cc, ra := in.b(), in.c(), int(in.a())
				fc := &fs.cd.fstr[in.x()]
				if fc.mrb != mrb || fc.serial != mrb.stringClass.serial {
					v, ok := mrb.fstringLiteral(fs.irep.Pool[b].Str)
					if !ok {
						fs.regs[ra] = mrb.StrNewBytes(fs.irep.Pool[b].Str) // the STRING; the send follows
						break
					}
					*fc = fstrCache{v: v, mrb: mrb, serial: mrb.stringClass.serial}
				}
				fs.regs[ra] = fc.v
				pc += int(cc) - 1
				fs.ci.pc = pc + 1
			case OpSTRCAT:
				ra := int(in.a())
				fs.ci.pc = pc + 1
				dst := fs.regs[ra]
				if dst.Type() != MrbTTString {
					mrb.exc = mrb.newExc(mrb.typeError, "expected String").basic()
					goto raise
				}
				if err := mrb.strCatValue(dst.str(), fs.regs[ra+1]); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs = fs.c.stack[fs.ci.base:]
			case OpHASH:
				b, ra := in.b(), int(in.a())
				h := newHashCap(mrb, int(b))
				for i := 0; i < int(b); i++ {
					h.set(mrb, fs.regs[ra+2*i], fs.regs[ra+2*i+1])
					if mrb.exc != nil {
						fs.ci.pc = pc + 1
						goto raise
					}
				}
				fs.regs = fs.c.stack[fs.ci.base:]
				fs.regs[ra] = h.Value()
			case OpHASHADD:
				b, ra := in.b(), int(in.a())
				h := fs.regs[ra].hash()
				if h.hasDefault() {
					h.ifnone, h.defProc = nilValue, nil // of a `**h` before
				}
				for i := 0; i < int(b); i++ {
					h.set(mrb, fs.regs[ra+1+2*i], fs.regs[ra+2+2*i])
					if mrb.exc != nil {
						fs.ci.pc = pc + 1
						goto raise
					}
				}
				fs.regs = fs.c.stack[fs.ci.base:] // it may have run Ruby code, which can move the stack
			case OpHASHCAT:
				ra := int(in.a())
				fs.ci.pc = pc + 1
				src := fs.regs[ra+1]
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
					fs.regs = fs.c.stack[fs.ci.base:]
				}
				h := fs.regs[ra].hash()
				h.splat(mrb, src.hash())
				fs.regs = fs.c.stack[fs.ci.base:] // it may have run Ruby code, which can move the stack
			case OpLAMBDA, OpBLOCK, OpMETHOD:
				b, cc, ra := in.b(), in.c(), int(in.a())
				flags := opLLambda
				if in.op() == OpBLOCK {
					flags = opLBlock
				} else if in.op() == OpMETHOD {
					flags = opLMethod
				}
				// a block the decoder saw go straight into the next call is
				// lazy (code.go markLazyBlocks: fs.c=1)
				fs.regs[ra] = mrb.makeProc(fs.ci, fs.irep.Reps[b], flags, in.op() == OpBLOCK && cc == 1).Value()
			case OpRANGE_INC, OpRANGE_EXC:
				ra := int(in.a())
				if !fs.regs[ra].IsInt() || !fs.regs[ra+1].IsInt() {
					fs.ci.pc = pc + 1
					err := mrb.rangeCheck(fs.regs[ra], fs.regs[ra+1])
					fs.regs = fs.c.stack[fs.ci.base:] // <=> may have run Ruby code
					if err != nil {
						mrb.exc = mrb.errExc(err)
						goto raise
					}
				}
				fs.regs[ra] = mrb.RangeNew(fs.regs[ra], fs.regs[ra+1], in.op() == OpRANGE_EXC)
			case OpOCLASS:
				ra := int(in.a())
				fs.regs[ra] = mrb.objectClass.Value()
			case OpCLASS:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				base := fs.regs[ra]
				if base.IsNil() {
					base = mrb.lexicalClass(fs.ci).Value()
				}
				k, err := mrb.defineClassVM(base, fs.regs[ra+1], fs.irep.Syms[b])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs = fs.c.stack[fs.ci.base:]
				fs.regs[ra] = k.Value()
			case OpMODULE:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				base := fs.regs[ra]
				if base.IsNil() {
					base = mrb.lexicalClass(fs.ci).Value()
				}
				k, err := mrb.defineModuleVM(base, fs.irep.Syms[b])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs = fs.c.stack[fs.ci.base:]
				fs.regs[ra] = k.Value()
			case OpEXEC:
				b, ra := in.b(), int(in.a())
				fs.ci.pc = pc + 1
				cls := fs.regs[ra].Class()
				p := mrb.procAlloc(fs.irep.Reps[b])
				p.upper = fs.ci.proc
				p.refinements = fs.ci.refinementScope()
				p.tc = cls
				p.flags |= procScope | procCref | procNesting
				nci, ok := mrb.cipush(ra, cinfoNone, cls, p, nil, 0, 0)
				if !ok {
					goto raise
				}
				nir := p.irep
				fs.c.stackExtend(nci.base, int(nir.Nregs))
				clear(fs.c.stack[nci.base+1 : nci.base+int(nir.Nregs)])
				nci.pc = 0
				st = stJump
				goto status
			case OpDEF:
				b, ra := in.b(), int(in.a())
				target := fs.regs[ra].Class()
				if err := mrb.CheckFrozen(target.Value()); err != nil {
					fs.ci.pc = pc + 1
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				p := fs.regs[ra+1].proc()
				mid := fs.irep.Syms[b]
				mrb.defineMethodVM(target, mid, p, fs.ci)
				fs.regs[ra] = SymbolValue(mid)
				if mrb.methodAddedHooks {
					fs.ci.pc = pc + 1
					if err := mrb.methodAdded(target, mid); err != nil {
						mrb.exc = mrb.errExc(err)
						goto raise
					}
				}
			case OpTDEF:
				b, cc, ra := in.b(), in.c(), int(in.a())
				target := mrb.crefClass(fs.ci)
				if err := mrb.CheckFrozen(target.Value()); err != nil {
					fs.ci.pc = pc + 1
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				mid := fs.irep.Syms[b]
				p := mrb.makeProc(fs.ci, fs.irep.Reps[cc], opLMethod, false)
				mrb.defineMethodVM(target, mid, p, fs.ci)
				fs.regs[ra] = SymbolValue(mid)
				if mrb.methodAddedHooks {
					fs.ci.pc = pc + 1
					if err := mrb.methodAdded(target, mid); err != nil {
						mrb.exc = mrb.errExc(err)
						goto raise
					}
				}
			case OpSDEF:
				b, cc, ra := in.b(), in.c(), int(in.a())
				fs.ci.pc = pc + 1
				if b := fs.regs[ra].basic(); b != nil && b.frozen {
					mrb.exc = mrb.errExc(mrb.frozenErr(fs.regs[ra]))
					goto raise
				}
				sc, err := mrb.SingletonClass(fs.regs[ra])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				mid := fs.irep.Syms[b]
				p := mrb.makeProc(fs.ci, fs.irep.Reps[cc], opLMethod, false)
				sm := Method{Proc: p}
				if p.irep.aotBody != nil {
					sm = mrb.vmCompiledMethod(sc, mid, p)
				}
				mrb.DefineMethodRaw(sc, mid, sm)
				fs.regs[ra] = SymbolValue(mid)
				if err := mrb.methodAdded(sc, mid); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpALIAS:
				a, b := in.a(), in.b()
				fs.ci.pc = pc + 1
				cref := mrb.crefClass(fs.ci)
				if err := mrb.AliasMethod(cref, fs.irep.Syms[a], fs.irep.Syms[b]); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				if err := mrb.methodAdded(cref, fs.irep.Syms[a]); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpUNDEF:
				a := in.a()
				mrb.UndefMethod(mrb.crefClass(fs.ci), fs.irep.Syms[a])
			case OpSCLASS:
				ra := int(in.a())
				fs.ci.pc = pc + 1
				sc, err := mrb.SingletonClass(fs.regs[ra])
				if err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				fs.regs[ra] = sc.Value()
			case OpTCLASS:
				ra := int(in.a())
				fs.regs[ra] = mrb.crefClass(fs.ci).Value()
			case OpDEBUG:
				a, b, cc := in.a(), in.b(), in.c()
				if h, ok := mrb.debugHooks[b]; ok {
					fs.ci.pc = pc + 1
					if err := h(mrb, fs.ci, fs.regs, a, cc); err != nil {
						mrb.exc = mrb.errExc(err)
						goto raise
					}
					pc = fs.ci.pc - 1                 // a hook may jump
					fs.regs = fs.c.stack[fs.ci.base:] // it may have run Ruby code, which can move the stack
				}
			case OpERR:
				a := in.a()
				fs.ci.pc = pc + 1
				mrb.exc = mrb.newExc(mrb.localJumpError, string(fs.irep.Pool[a].Str)).basic()
				goto raise
			case OpSTOP:
				fs.ci.pc = pc + 1
				st, fs.result = mrb.vmStop()
				goto status
			case opWide:
				newPC, wst := mrb.vmExecWide(pc)
				if wst >= 0 {
					st = wst
					goto status
				}
				pc = newPC
				fs.regs = fs.c.stack[fs.ci.base:]
			default:
				a, b, cc := in.a(), in.b(), in.c()
				fs.ci.pc = pc + 1
				x := mrb.opHooks[in.op()]
				insn := Insn{Op: in.op(), A: a, B: b, C: cc, Ext: 0,
					Addr: fs.cd.byteAddr(pc), Next: fs.cd.byteAddr(pc + 1)}
				if err := x.hook(mrb, fs.ci, fs.regs, insn); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
				if mrb.exc != nil {
					goto raise
				}
				pc = fs.ci.pc - 1                 // a hook may jump
				fs.regs = fs.c.stack[fs.ci.base:] // it may have run Ruby code, which can move the stack
			}
			pc++ // the next instruction, or a jump's target (pc = target - 1)
			continue
		}

	status:
		switch st {
		case stNext, stJump:
			fs.c = mrb.c
			fs.ci = fs.c.cis[fs.c.ci]
			fs.irep = fs.ci.proc.irep
			if fs.cd = fs.ci.cd; fs.cd == nil {
				fs.cd = fs.irep.decoded(mrb)
				fs.ci.cd = fs.cd
			}
			fs.regs = fs.c.stack[fs.ci.base:]
			pc = fs.ci.pc
			continue
		case stDone:
			mrb.gcArena = mrb.gcArena[:vmArena]
			mrb.GCProtect(fs.result)
			return fs.result
		case stRaise:
			goto raise
		}

	raise:
		st, fs.result = mrb.vmRaiseStatus()
		if st == stDone {
			mrb.gcArena = mrb.gcArena[:vmArena]
			mrb.GCProtect(fs.result)
			return fs.result
		}
		fs.c = mrb.c
		fs.ci = fs.c.cis[fs.c.ci]
		fs.irep = fs.ci.proc.irep
		if fs.cd = fs.ci.cd; fs.cd == nil {
			fs.cd = fs.irep.decoded(mrb)
			fs.ci.cd = fs.cd
		}
		fs.regs = fs.c.stack[fs.ci.base:]
		pc = fs.ci.pc
	}
}

// vmSafepoint serves mrb.intr (safepoint) for the dispatch loop: true when
// that raised, the exception then pending in mrb.exc.
func (mrb *MrbState) vmSafepoint() bool {
	if err := mrb.safepoint(); err != nil {
		mrb.exc = mrb.errExc(err)
		return true
	}
	return false
}

// vmRaiseStatus unwinds the pending exception or break (mrb.exc) until a
// handler takes it (stJump: continue in the current frame) or it leaves the
// loop (stDone).
func (mrb *MrbState) vmRaiseStatus() (int, Value) {
	for {
		var st int
		var result Value
		if mrb.exc != nil && mrb.exc.tt == MrbTTBreak {
			st, result = mrb.dispatchBreak()
		} else {
			st = mrb.vmUnwindRaise()
		}
		if st != stRaise {
			return st, result
		}
	}
}

// vmFrame is the interpreter's current frame state, kept in memory rather
// than in loop-carried registers (see vmExecLoop). It has more fields than
// the compiler breaks a struct into registers for, so it stays in memory.
type vmFrame struct {
	c    *Context
	ci   *CallInfo
	irep *Irep
	cd   *code
	regs []Value
	// result: the value the loop returns (stDone)
	result Value
}
