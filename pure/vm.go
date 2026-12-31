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
		savedArgScratch := len(mrb.argScratch)
		func() {
			defer func() {
				if r := recover(); r != nil {
					mrb.fl = savedFL
					if savedArgScratch <= len(mrb.argScratch) {
						mrb.argScratch = mrb.argScratch[:savedArgScratch]
					}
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
		{
			in := fs.cd.insns[pc]
			op := in.op()
			if opStatEnabled {
				opStatCounts[op&0x1ff]++
				opStatIrep(fs.ci.proc)
			}

			switch op {
			case opEnd:
				st, fs.result = mrb.vmReturn(fs.c.ci, nilValue)
				goto status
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
				sym := fs.irep.Syms[b]
				ic := &fs.cd.ivc[in.x()]
				if self := fs.regs[0]; self != 0 && self&0xff == Value(MrbTTObject)<<3 && uint16(self>>52) == mrb.stateID {
					o := mrb.objAt(uint32(self >> 8))
					if o.shapeID == ic.shapeID && ic.shapeID != 0 && ic.name == sym {
						if o.extIdx == 0 {
							fs.regs[ra] = o.slots[ic.idx]
						} else {
							fs.regs[ra] = mrb.objIVExt[o.extIdx][ic.idx]
						}
						break
					}
				}
				fs.regs[ra] = mrb.getIV(ic, fs.regs[0], sym)
			case OpSETIV:
				b, ra := in.b(), int(in.a())
				sym := fs.irep.Syms[b]
				ic := &fs.cd.ivc[in.x()]
				val := fs.regs[ra]
				if self := fs.regs[0]; self != 0 && self&0xff == Value(MrbTTObject)<<3 && uint16(self>>52) == mrb.stateID {
					o := mrb.objAt(uint32(self >> 8))
					if !o.frozen && o.shapeID == ic.shapeID && ic.shapeID != 0 && ic.name == sym {
						if o.extIdx == 0 {
							o.slots[ic.idx] = val
						} else {
							mrb.objIVExt[o.extIdx][ic.idx] = val
						}
						if mrb.nurseryStart != 0 {
							mrb.wbSlow(&o.RBasic, val)
						}
						break
					}
				}
				fs.ci.pc = pc + 1
				if err := mrb.setIV(ic, fs.regs[0], sym, val); err != nil {
					mrb.exc = mrb.errExc(err)
					goto raise
				}
			case OpGETCV, OpSETCV, OpSETCONST, OpGETMCNST, OpSETMCNST,
				OpRESCUE, OpMATCHERR, opDefinedIvar, opArrayHash, opFwdSend, opSplatSend,
				OpCALL, OpSUPER, OpARGARY, OpKEY_P, OpKARG, OpKEYEND,
				OpAPOST, OpARYSPLAT, OpHASHADD, OpHASHCAT,
				OpCLASS, OpMODULE, OpEXEC, OpDEF, OpTDEF, OpSDEF, OpALIAS, OpUNDEF, OpSCLASS, OpTCLASS,
				OpDEBUG, OpERR, OpSTOP:
				newPC, cst, cres := mrb.vmExecCold(pc, in)
				if cst >= 0 {
					st, fs.result = cst, cres
					goto status
				}
				pc = newPC
				fs.regs = fs.c.stack[fs.ci.base:]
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
			case OpGETUPVAR:
				b, cc, ra := in.b(), in.c(), int(in.a())
				var e *REnv
				if !lazyCheck && cc == 0 {
					e = fs.ci.proc.env
				} else if !lazyCheck && cc == 1 {
					if up := fs.ci.proc.upper; up != nil {
						e = up.env
					}
				} else {
					e = uvenv(fs.ci, int(cc))
				}
				if e != nil {
					if e.c != nil && int(b) < e.n {
						fs.regs[ra] = e.c.stack[e.base+int(b)]
					} else {
						fs.regs[ra] = e.get(int(b))
					}
				} else {
					fs.regs[ra] = nilValue
				}
			case OpSETUPVAR:
				b, cc, ra := in.b(), in.c(), int(in.a())
				var e *REnv
				if !lazyCheck && cc == 0 {
					e = fs.ci.proc.env
				} else if !lazyCheck && cc == 1 {
					if up := fs.ci.proc.upper; up != nil {
						e = up.env
					}
				} else {
					e = uvenv(fs.ci, int(cc))
				}
				if e != nil {
					if e.c != nil && int(b) < e.n {
						e.c.stack[e.base+int(b)] = fs.regs[ra]
					} else {
						e.set(mrb, int(b), fs.regs[ra])
					}
				}
			case OpGETIDX:
				ra := int(in.a())
				if !mrb.bopOrRefined {
					if recv, key := fs.regs[ra], fs.regs[ra+1]; recv.Type() == MrbTTHash && key.IsSym() {
						h := mrb.hashAt(uint32(recv >> 8))
						if h.classID == mrb.hashClassID && h.kind == hashSyms && h.ixIdx == 0 {
							ents := mrb.hashEntries(h)
							found := false
							for i := range ents {
								if ents[i].k == key {
									fs.regs[ra] = ents[i].v
									found = true
									break
								}
							}
							if found {
								break
							}
							if h.defProcID == 0 && h.ifnone == 0 {
								fs.regs[ra] = nilValue
								break
							}
						}
					}
				}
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
					if mrb.vmSafepointArena(vmArena) {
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
						if mrb.vmSafepointArena(vmArena) {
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
						if mrb.vmSafepointArena(vmArena) {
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
						if mrb.vmSafepointArena(vmArena) {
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
							var cid uint32
							if recv&1 != 0 {
								cid = mrb.intClassID
							} else if recv&3 == 2 {
								cid = mrb.floatClassID
							} else if recv != 0 && recv&7 == 0 && uint16(recv>>52) == mrb.stateID {
								id := uint32(recv >> 8)
								if id&objSlabIDBit != 0 {
									cid = mrb.objAt(id).classID
								} else if id&strSlabIDBit != 0 {
									cid = mrb.strAt(id).classID
								} else if id&arySlabIDBit != 0 {
									cid = mrb.aryAt(id).classID
								} else if id&hashSlabIDBit != 0 {
									cid = mrb.hashAt(id).classID
								} else if b := mrb.objs[id]; b != nil {
									cid = b.classID
								}
							}
							if cid == 0 {
								cid = classIDOf(mrb.ClassOf(recv))
							}
							if site.classID == cid && cid != 0 && site.serial == site.cls.serial {
								if callProfEnabled {
									mrb.callProfCount(site.cls, site.mid)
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
						var cid uint32
						if recv&1 != 0 {
							cid = mrb.intClassID
						} else if recv&3 == 2 {
							cid = mrb.floatClassID
						} else if recv != 0 && recv&7 == 0 && uint16(recv>>52) == mrb.stateID {
							id := uint32(recv >> 8)
							if id&objSlabIDBit != 0 {
								cid = mrb.objAt(id).classID
							} else if id&strSlabIDBit != 0 {
								cid = mrb.strAt(id).classID
							} else if id&arySlabIDBit != 0 {
								cid = mrb.aryAt(id).classID
							} else if id&hashSlabIDBit != 0 {
								cid = mrb.hashAt(id).classID
							} else if b := mrb.objs[id]; b != nil {
								cid = b.classID
							}
						}
						if cid == 0 {
							cid = classIDOf(mrb.ClassOf(recv))
						}
						if site.classID == cid && cid != 0 && site.serial == site.cls.serial {
							if callProfEnabled {
								mrb.callProfCount(site.cls, site.mid)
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
					case inlineAttrReader:
						recv := fs.regs[ra]
						if recv != 0 && recv&0xff == Value(MrbTTObject)<<3 && uint16(recv>>52) == mrb.stateID {
							o := mrb.objAt(uint32(recv >> 8))
							if o.classID == site.classID && site.serial == site.cls.serial {
								if callProfEnabled {
									mrb.callProfCount(site.cls, site.mid)
								}
								if rbProfEnabled {
									rbProfPoll(mrb)
								}
								ic := &site.ext.ivc
								if o.shapeID == ic.shapeID && ic.shapeID != 0 && ic.name == site.m.attr {
									if o.extIdx == 0 {
										fs.regs[ra] = o.slots[ic.idx]
									} else {
										fs.regs[ra] = mrb.objIVExt[o.extIdx][ic.idx]
									}
									pc++
									continue
								}
								fs.regs[ra] = mrb.getIV(ic, recv, site.m.attr)
								pc++
								continue
							}
						}
					case inlineAttrWriter:
						recv := fs.regs[ra]
						if recv != 0 && recv&0xff == Value(MrbTTObject)<<3 && uint16(recv>>52) == mrb.stateID {
							o := mrb.objAt(uint32(recv >> 8))
							if o.classID == site.classID && site.serial == site.cls.serial {
								if callProfEnabled {
									mrb.callProfCount(site.cls, site.mid)
								}
								if rbProfEnabled {
									rbProfPoll(mrb)
								}
								val := fs.regs[ra+1]
								ic := &site.ext.ivc
								if !o.frozen && o.shapeID == ic.shapeID && ic.shapeID != 0 && ic.name == site.m.attr {
									if o.extIdx == 0 {
										o.slots[ic.idx] = val
									} else {
										mrb.objIVExt[o.extIdx][ic.idx] = val
									}
									if mrb.nurseryStart != 0 {
										mrb.wbSlow(&o.RBasic, val)
									}
									fs.regs[ra] = val
									pc++
									continue
								}
								if err := mrb.setIV(ic, recv, site.m.attr, val); err != nil {
									mrb.exc = mrb.errExc(err)
									goto raise
								}
								fs.regs[ra] = val
								pc++
								continue
							}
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
					var cid uint32
					if recv&1 != 0 {
						cid = mrb.intClassID
					} else if recv&3 == 2 {
						cid = mrb.floatClassID
					} else if recv != 0 && recv&7 == 0 && uint16(recv>>52) == mrb.stateID {
						id := uint32(recv >> 8)
						if id&objSlabIDBit != 0 {
							cid = mrb.objAt(id).classID
						} else if id&strSlabIDBit != 0 {
							cid = mrb.strAt(id).classID
						} else if id&arySlabIDBit != 0 {
							cid = mrb.aryAt(id).classID
						} else if id&hashSlabIDBit != 0 {
							cid = mrb.hashAt(id).classID
						} else if b := mrb.objs[id]; b != nil {
							cid = b.classID
						}
					}
					if cid == 0 {
						cid = classIDOf(mrb.ClassOf(recv))
					}
					if site.classID == cid && cid != 0 && site.serial == site.cls.serial {
						if bv := fs.regs[ra+1]; bv.Type() == MrbTTProc {
							switch site.m.special {
							case methodIntTimes:
								if recv.IsInt() {
									fs.ci.pc = pc + 1
									if handled, res, err := mrb.vmInlineIntTimes(recv.Int(), bv); handled {
										fs.regs = fs.c.stack[fs.ci.base:]
										if err != nil {
											mrb.RaiseError(err)
											goto raise
										}
										fs.regs[ra] = res
										pc++
										continue
									}
								}
							case methodAryEach:
								if recv.Type() == MrbTTArray {
									fs.ci.pc = pc + 1
									if handled, res, err := mrb.vmInlineAryEach(recv.ary(), bv); handled {
										fs.regs = fs.c.stack[fs.ci.base:]
										if err != nil {
											mrb.RaiseError(err)
											goto raise
										}
										fs.regs[ra] = res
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
					var cid uint32
					if recv&1 != 0 {
						cid = mrb.intClassID
					} else if recv&3 == 2 {
						cid = mrb.floatClassID
					} else if recv != 0 && recv&7 == 0 && uint16(recv>>52) == mrb.stateID {
						id := uint32(recv >> 8)
						if id&objSlabIDBit != 0 {
							cid = mrb.objAt(id).classID
						} else if id&strSlabIDBit != 0 {
							cid = mrb.strAt(id).classID
						} else if id&arySlabIDBit != 0 {
							cid = mrb.aryAt(id).classID
						} else if id&hashSlabIDBit != 0 {
							cid = mrb.hashAt(id).classID
						} else if b := mrb.objs[id]; b != nil {
							cid = b.classID
						}
					}
					if cid == 0 {
						cid = classIDOf(mrb.ClassOf(recv))
					}
					argc := int(site.argc)
					bv := fs.regs[ra+argc+1]
					if site.classID == cid && cid != 0 && site.serial == site.cls.serial && (bv == nilValue || bv.Type() == MrbTTProc) {
						if callProfEnabled {
							mrb.callProfCount(site.cls, site.mid)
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
						mrb.maybeGC()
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
						mrb.maybeGC()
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
				fs.ci.pc = pc + 1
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
				if x, y := fs.regs[ra], fs.regs[ra+1]; x.IsInt() && y.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
					var z int64
					ok := false
					switch in.op() {
					case OpADD:
						z = x.Int() + y.Int()
						ok = fitsFixnum(z)
					case OpSUB:
						z = x.Int() - y.Int()
						ok = fitsFixnum(z)
					}
					if ok {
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
				if x := fs.regs[ra]; x.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
					var z int64
					if aop == OpSUB {
						z = x.Int() - int64(b)
					} else {
						z = x.Int() + int64(b)
					}
					if fitsFixnum(z) {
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
				if x := fs.regs[ra]; x.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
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
				if x, y := fs.regs[ra], fs.regs[ra+1]; x.IsInt() && y.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
					a, b := x.Int(), y.Int()
					var r bool
					switch in.op() {
					case OpLT:
						r = a < b
					case OpLE:
						r = a <= b
					case OpGT:
						r = a > b
					case OpGE:
						r = a >= b
					default:
						r = a == b
					}
					fs.regs[ra] = BoolValue(r)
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
				if x, y := fs.regs[ra], fs.regs[ra+1]; x.IsInt() && y.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
					a, b := x.Int(), y.Int()
					var r bool
					switch cop {
					case OpLT:
						r = a < b
					case OpLE:
						r = a <= b
					case OpGT:
						r = a > b
					case OpGE:
						r = a >= b
					default:
						r = a == b
					}
					v, ok = BoolValue(r), true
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
					if mrb.vmSafepointArena(vmArena) {
						goto raise
					}
					fs.regs = fs.c.stack[fs.ci.base:]
				}
			case opMoveCmpImm:
				p0 := pc
				ra := in.mciA()
				src := fs.regs[in.mciB()]
				if src.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
					imm := in.mciImm()
					a := src.Int()
					var r bool
					switch in.mciCop() {
					case OpLT:
						r = a < imm
					case OpLE:
						r = a <= imm
					case OpGT:
						r = a > imm
					case OpGE:
						r = a >= imm
					default:
						r = a == imm
					}
					fs.regs[ra] = BoolValue(r)
					fs.regs[ra+1] = IntValue(imm)
					if r != in.mciNot() {
						pc = in.mciTarget() - 1
					} else {
						pc += 3
					}
					fs.ci.pc = pc + 1
					if pc < p0 && mrb.intr.Load() != 0 {
						if mrb.vmSafepointArena(vmArena) {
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
				if x.IsInt() && y.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
					a, b := x.Int(), y.Int()
					var r bool
					switch in.mcrCop() {
					case OpLT:
						r = a < b
					case OpLE:
						r = a <= b
					case OpGT:
						r = a > b
					case OpGE:
						r = a >= b
					default:
						r = a == b
					}
					fs.regs[ra] = BoolValue(r)
					fs.regs[ra+1] = y
					if r != in.mcrNot() {
						pc = in.mcrTarget() - 1
					} else {
						pc += 3
					}
					fs.ci.pc = pc + 1
					if pc < p0 && mrb.intr.Load() != 0 {
						if mrb.vmSafepointArena(vmArena) {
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
				if src.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
					var z int64
					if in.maiSub() {
						z = src.Int() - in.maiImm()
					} else {
						z = src.Int() + in.maiImm()
					}
					if fitsFixnum(z) {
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
				if x.IsInt() && y.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
					var z int64
					if in.maSub() {
						z = x.Int() - y.Int()
					} else {
						z = x.Int() + y.Int()
					}
					if fitsFixnum(z) {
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
				if x := fs.regs[ra]; x.IsInt() && (!mrb.bopOrRefined || (!mrb.bopRedefined && len(fs.ci.refinementScope()) == 0)) {
					var z int64
					if in.op() == opSubILvJmp {
						z = x.Int() - int64(imm)
					} else {
						z = x.Int() + int64(imm)
					}
					if fitsFixnum(z) {
						fs.regs[ra] = IntValue(z)
						pc = in.ailTarget() - 1
						fs.ci.pc = pc + 1
						if pc < p0 && mrb.intr.Load() != 0 {
							if mrb.vmSafepointArena(vmArena) {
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
				mrb.aryPushSlice(mrb.ary(fs.regs[ra]), mrb.arySlice(mrb.ary(src)))
			case OpARYPUSH:
				b, ra := in.b(), int(in.a())
				mrb.aryPushSlice(mrb.ary(fs.regs[ra]), fs.regs[ra+1:ra+1+int(b)])
			case OpAREF:
				b, cc, ra := in.b(), in.c(), int(in.a())
				v := fs.regs[b]
				if v.Type() == MrbTTArray {
					fs.regs[ra] = aryEntry(v.ary().slice(), int(cc))
				} else if cc == 0 {
					fs.regs[ra] = v
				} else {
					fs.regs[ra] = nilValue
				}
			case OpASET:
				b, cc, ra := in.b(), in.c(), int(in.a())
				ary := fs.regs[b].ary()
				mrb.arySet(ary, int(cc), fs.regs[ra])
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
			case opWide:
				newPC, wst := mrb.vmExecWide(pc)
				if wst >= 0 {
					st = wst
					goto status
				}
				pc = newPC
				fs.regs = fs.c.stack[fs.ci.base:]
			default:
				newPC, cst, cres := mrb.vmExecCold(pc, in)
				if cst >= 0 {
					st, fs.result = cst, cres
					goto status
				}
				pc = newPC
				fs.regs = fs.c.stack[fs.ci.base:]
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

// vmInlineIntTimes runs a simple bytecode block for Integer#times from OpSENDB.
//
//go:noinline
func (mrb *MrbState) vmInlineIntTimes(n int64, bv Value) (bool, Value, error) {
	if n <= 0 {
		return true, IntValue(n), nil
	}
	br, ok := mrb.newBlockRunner(bv)
	if !ok {
		return false, nilValue, nil
	}
	br.inlineIter = true
	err := br.run(func() error {
		arena := len(mrb.gcArena)
		for i := int64(0); i < n; i++ {
			if _, e := br.call1(IntValue(i)); e != nil {
				return e
			}
			if i&255 == 255 {
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
					mrb.maybeGC()
				}
			}
		}
		if len(mrb.gcArena) != arena {
			mrb.gcArena = mrb.gcArena[:arena]
		}
		return nil
	})
	if err != nil {
		if re, ok := err.(*RubyError); ok && re.exc != nil && re.exc.tt == MrbTTBreak {
			if b := (*RBreak)(unsafePointer(re.exc)); b.tag == breakTagInlineBreak && b.ciIndex == br.ciIdx {
				return true, b.val, nil
			}
		}
		return true, nilValue, err
	}
	return true, IntValue(n), nil
}

// vmInlineAryEach runs a simple bytecode block for Array#each from OpSENDB.
//
//go:noinline
func (mrb *MrbState) vmInlineAryEach(ary *RArray, bv Value) (bool, Value, error) {
	if len(ary.slice()) == 0 {
		return true, ary.Value(), nil
	}
	br, ok := mrb.newBlockRunner(bv)
	if !ok {
		return false, nilValue, nil
	}
	br.inlineIter = true
	err := br.run(func() error {
		arena := len(mrb.gcArena)
		for i := 0; i < len(ary.slice()); i++ {
			if _, e := br.call1(ary.slice()[i]); e != nil {
				return e
			}
			if i&255 == 255 {
				if len(mrb.gcArena) != arena {
					mrb.gcArena = mrb.gcArena[:arena]
				}
				if mrb.gcAllocSinceGC >= mrb.gcThreshold && !mrb.gcDisabled {
					mrb.maybeGC()
				}
			}
		}
		if len(mrb.gcArena) != arena {
			mrb.gcArena = mrb.gcArena[:arena]
		}
		return nil
	})
	if err != nil {
		if re, ok := err.(*RubyError); ok && re.exc != nil && re.exc.tt == MrbTTBreak {
			if b := (*RBreak)(unsafePointer(re.exc)); b.tag == breakTagInlineBreak && b.ciIndex == br.ciIdx {
				return true, b.val, nil
			}
		}
		return true, nilValue, err
	}
	return true, ary.Value(), nil
}

// vmExecCold handles rare, boot-time, and complex opcodes outside vmExecLoop
// to keep the hot dispatch loop compact and free of extra spills.
//
//go:noinline
func (mrb *MrbState) vmExecCold(pc int, in dinsn) (int, int, Value) {
	c := mrb.c
	ci := c.cis[c.ci]
	irep := ci.proc.irep
	cd := ci.cd
	regs := c.stack[ci.base:]
	switch in.op() {
	case OpGETCV:
		b, ra := in.b(), int(in.a())
		ci.pc = pc + 1
		v, err := mrb.cvGet(ci, irep.Syms[b])
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		c.stack[ci.base+ra] = v
	case OpSETCV:
		b, ra := in.b(), int(in.a())
		mrb.cvSet(ci, irep.Syms[b], regs[ra])
	case OpSETCONST:
		b, ra := in.b(), int(in.a())
		ci.pc = pc + 1
		target := mrb.lexicalClass(ci)
		if err := mrb.CheckFrozen(target.Value()); err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		mrb.ConstSet(target, irep.Syms[b], regs[ra])
		if mrb.exc != nil {
			return pc, stRaise, nilValue
		}
	case OpGETMCNST:
		b, ra := in.b(), int(in.a())
		ci.pc = pc + 1
		cls := regs[ra].Class()
		if cls == nil {
			mrb.exc = mrb.newExc(mrb.typeError, mrb.inspectString(regs[ra])+" is not a class/module").basic()
			return pc, stRaise, nilValue
		}
		var v Value
		var err error
		if cls.privConst != nil && cls.privConst[irep.Syms[b]] {
			v, err = mrb.constPrivate(cls, irep.Syms[b])
		} else {
			v, err = mrb.ConstGet(cls, irep.Syms[b])
		}
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		c.stack[ci.base+ra] = v
	case OpSETMCNST:
		b, ra := in.b(), int(in.a())
		ci.pc = pc + 1
		cls := regs[ra+1].Class()
		if cls == nil {
			mrb.exc = mrb.newExc(mrb.typeError, mrb.inspectString(regs[ra+1])+" is not a class/module").basic()
			return pc, stRaise, nilValue
		}
		if cls.frozen {
			mrb.exc = mrb.errExc(mrb.frozenErr(cls.Value()))
			return pc, stRaise, nilValue
		}
		mrb.ConstSet(cls, irep.Syms[b], regs[ra])
		if mrb.exc != nil {
			return pc, stRaise, nilValue
		}
	case OpRESCUE:
		b, ra := in.b(), int(in.a())
		ci.pc = pc + 1
		ok, err := mrb.rescueMatch(regs[ra], regs[b])
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		c.stack[ci.base+int(b)] = BoolValue(ok)
	case OpMATCHERR:
		ra := int(in.a())
		ci.pc = pc + 1
		if !regs[ra].Truthy() {
			mrb.exc = mrb.newExc(mrb.errClass("NoMatchingPatternError", mrb.standardError), "pattern not matched").basic()
			return pc, stRaise, nilValue
		}
	case opDefinedIvar:
		b, ra := in.b(), int(in.a())
		self := regs[0]
		if site := &cd.sites[in.x()]; site.m.special == methodDefinedIvar {
			if cls := mrb.ClassOf(self); site.cls == cls && site.serial == cls.serial {
				regs[ra] = mrb.definedIvarOf(self, irep.Syms[b])
				regs[ra+1] = SymbolValue(irep.Syms[b])
				return pc + 2, -1, nilValue
			}
		}
		regs[ra] = self
	case opArrayHash:
		b, ra := int(in.b()), int(in.a())
		if site := &cd.sites[in.x()]; site.m.special == methodAryHash && site.cls == mrb.arrayClass && site.serial == mrb.arrayClass.serial {
			ci.pc = pc + 2
			v := mrb.elemsHash(regs[ra:ra+b], nil)
			c.stack[ci.base+ra] = v
			if mrb.exc != nil {
				return pc, stRaise, nilValue
			}
			return pc + 1, -1, nilValue
		}
		regs[ra] = mrb.AryNewFrom(regs[ra : ra+b])
	case opFwdSend:
		ra, cc := int(in.a()), in.c()
		if v := regs[in.b()]; v.Type() == MrbTTArray && len(v.ary().slice()) < callMaxArgs && ra+len(v.ary().slice()) < int(irep.Nregs) && !endsInMarkedKw(v.ary().slice()) {
			kwOK := true
			j := pc + 3
			if cc&1 != 0 {
				kw := regs[cd.insns[pc+4].b()]
				kwOK = kw.Type() == MrbTTHash && kw.hash().size() == 0
				j += 3
			}
			if kwOK {
				blk := nilValue
				if cc&2 != 0 {
					blk = regs[cd.insns[j].b()]
					j++
				}
				snd := cd.insns[j]
				sa := int(snd.a())
				elems := v.ary().slice()
				n := len(elems)
				ci.pc = j + 1
				copy(regs[sa+1:], elems)
				kind := sendNormal
				if op := snd.op(); op == OpSSEND || op == OpSSENDB {
					regs[sa] = regs[0]
					kind = sendSelf
				}
				if cc&2 != 0 {
					regs[sa+n+1] = blk
				}
				site := &cd.sites[in.x()]
				if site.pickedForOtherArgc(uint8(n)) {
					*site = callCache{listed: site.listed}
				}
				return pc, mrb.vmSend(kind, sa, irep.Syms[snd.b()], uint16(n), cc&2 != 0, site), nilValue
			}
		}
		regs[ra] = nilValue
	case opSplatSend:
		ra := int(in.a())
		if v := regs[cd.insns[pc+1].b()]; v.Type() == MrbTTArray && len(v.ary().slice()) < callMaxArgs && ra+len(v.ary().slice()) < int(irep.Nregs) && !endsInMarkedKw(v.ary().slice()) {
			snd := cd.insns[pc+3]
			sa := int(snd.a())
			elems := v.ary().slice()
			n := len(elems)
			ci.pc = pc + 4
			copy(regs[sa+1:], elems)
			kind := sendNormal
			if snd.op() == OpSSEND {
				regs[sa] = regs[0]
				kind = sendSelf
			}
			site := &cd.sites[in.x()]
			if site.pickedForOtherArgc(uint8(n)) {
				*site = callCache{listed: site.listed}
			}
			return pc, mrb.vmSend(kind, sa, irep.Syms[snd.b()], uint16(n), false, site), nilValue
		}
		regs[ra] = nilValue
	case OpCALL:
		ci.pc = pc + 1
		return pc, mrb.vmCallSelfProc(), nilValue
	case OpSUPER:
		b, ra := in.b(), int(in.a())
		ci.pc = pc + 1
		return pc, mrb.vmSuper(ra, b, &cd.sites[in.x()]), nilValue
	case OpARGARY:
		b, ra := in.b(), int(in.a())
		if err := mrb.vmArgary(ci, regs, ra, b); err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
	case OpKEY_P:
		b, ra := in.b(), int(in.a())
		kd := regs[enterKwpos(irep)]
		ok := false
		if ci.nkw > 0 {
			ok = ci.kwFind(SymbolValue(irep.Syms[b])) >= 0
		} else if kd.Type() == MrbTTHash {
			_, ok = kd.hash().get(mrb, SymbolValue(irep.Syms[b]))
		}
		c.stack[ci.base+ra] = BoolValue(ok)
	case OpKARG:
		b, ra := in.b(), int(in.a())
		k := SymbolValue(irep.Syms[b])
		if ci.nkw > 0 {
			v, ok := ci.kwTake(k)
			if !ok {
				mrb.exc = mrb.missingKeywords(ci, irep, k)
				return pc, stRaise, nilValue
			}
			regs[ra] = v
			return pc, -1, nilValue
		}
		kd := regs[enterKwpos(irep)]
		if kd.Type() != MrbTTHash {
			mrb.exc = mrb.missingKeywords(ci, irep, k)
			return pc, stRaise, nilValue
		}
		v, ok := kd.hash().delete(mrb, k)
		if !ok {
			mrb.exc = mrb.missingKeywords(ci, irep, k)
			return pc, stRaise, nilValue
		}
		c.stack[ci.base+ra] = v
	case OpKEYEND:
		if ci.nkw > 0 {
			if _, ok := ci.kwUnused(); ok {
				mrb.exc = mrb.unknownKeywords(ci.kwUnusedAll())
				return pc, stRaise, nilValue
			}
			return pc, -1, nilValue
		}
		kd := regs[enterKwpos(irep)]
		if kd.Type() == MrbTTHash && kd.hash().size() > 0 {
			aspec := MrbAspec(uint32(irep.Iseq[1])<<16 | uint32(irep.Iseq[2])<<8 | uint32(irep.Iseq[3]))
			if aspec.kdict() != 0 {
				mrb.exc = mrb.newExc(mrb.argumentError, "no keywords accepted").basic()
			} else {
				mrb.exc = mrb.unknownKeywords(hashKeysOf(kd))
			}
			return pc, stRaise, nilValue
		}
	case OpAPOST:
		b, cc, ra := in.b(), in.c(), int(in.a())
		regs[ra] = mrb.vmApost(regs[ra], regs[ra:], int(b), int(cc))
	case OpARYSPLAT:
		ra := int(in.a())
		v, err := mrb.splat(regs[ra])
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		c.stack[ci.base+ra] = v
	case OpHASHADD:
		b, ra := in.b(), int(in.a())
		h := regs[ra].hash()
		if h.notPlain() {
			ci.pc = pc + 1
			h.plain(mrb)
			if mrb.exc != nil {
				return pc, stRaise, nilValue
			}
			regs = c.stack[ci.base:]
		}
		for i := 0; i < int(b); i++ {
			h.set(mrb, regs[ra+1+2*i], regs[ra+2+2*i])
			if mrb.exc != nil {
				ci.pc = pc + 1
				return pc, stRaise, nilValue
			}
		}
	case OpHASHCAT:
		ra := int(in.a())
		ci.pc = pc + 1
		src := regs[ra+1]
		if src.IsNil() {
			return pc, -1, nilValue
		}
		if src.Type() != MrbTTHash {
			v, err := mrb.convertType(src, MrbTTHash, "Hash", "to_hash")
			if err != nil {
				mrb.exc = mrb.errExc(err)
				return pc, stRaise, nilValue
			}
			src = v
			regs = c.stack[ci.base:]
		}
		h := regs[ra].hash()
		h.splat(mrb, src.hash())
	case OpCLASS:
		b, ra := in.b(), int(in.a())
		ci.pc = pc + 1
		base := regs[ra]
		if base.IsNil() {
			base = mrb.lexicalClass(ci).Value()
		}
		k, err := mrb.defineClassVM(base, regs[ra+1], irep.Syms[b])
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		c.stack[ci.base+ra] = k.Value()
	case OpMODULE:
		b, ra := in.b(), int(in.a())
		ci.pc = pc + 1
		base := regs[ra]
		if base.IsNil() {
			base = mrb.lexicalClass(ci).Value()
		}
		k, err := mrb.defineModuleVM(base, irep.Syms[b])
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		c.stack[ci.base+ra] = k.Value()
	case OpEXEC:
		b, ra := in.b(), int(in.a())
		ci.pc = pc + 1
		cls := regs[ra].Class()
		p := mrb.procAlloc(irep.Reps[b])
		p.upper = ci.proc
		if ci.proc != nil {
			escapeProc(ci.proc)
		}
		p.refinements = ci.refinementScope()
		p.tc = cls
		p.flags |= procScope | procCref | procNesting
		nci, ok := mrb.cipush(ra, cinfoNone, cls, p, nil, 0, 0)
		if !ok {
			return pc, stRaise, nilValue
		}
		nir := p.irep
		c.stackExtend(nci.base, int(nir.Nregs))
		clear(c.stack[nci.base+1 : nci.base+int(nir.Nregs)])
		nci.pc = 0
		return pc, stJump, nilValue
	case OpDEF:
		b, ra := in.b(), int(in.a())
		target := regs[ra].Class()
		if err := mrb.CheckFrozen(target.Value()); err != nil {
			ci.pc = pc + 1
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		p := regs[ra+1].proc()
		mid := irep.Syms[b]
		mrb.defineMethodVM(target, mid, p, ci)
		regs[ra] = SymbolValue(mid)
		if mrb.methodAddedHooks {
			ci.pc = pc + 1
			if err := mrb.methodAdded(target, mid); err != nil {
				mrb.exc = mrb.errExc(err)
				return pc, stRaise, nilValue
			}
		}
	case OpTDEF:
		b, cc, ra := in.b(), in.c(), int(in.a())
		target := mrb.crefClass(ci)
		if err := mrb.CheckFrozen(target.Value()); err != nil {
			ci.pc = pc + 1
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		mid := irep.Syms[b]
		p := mrb.makeProc(ci, irep.Reps[cc], opLMethod, false)
		mrb.defineMethodVM(target, mid, p, ci)
		regs[ra] = SymbolValue(mid)
		if mrb.methodAddedHooks {
			ci.pc = pc + 1
			if err := mrb.methodAdded(target, mid); err != nil {
				mrb.exc = mrb.errExc(err)
				return pc, stRaise, nilValue
			}
		}
	case OpSDEF:
		b, cc, ra := in.b(), in.c(), int(in.a())
		ci.pc = pc + 1
		if b := regs[ra].basic(); b != nil && b.frozen {
			mrb.exc = mrb.errExc(mrb.frozenErr(regs[ra]))
			return pc, stRaise, nilValue
		}
		sc, err := mrb.SingletonClass(regs[ra])
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		mid := irep.Syms[b]
		p := mrb.makeProc(ci, irep.Reps[cc], opLMethod, false)
		sm := Method{Proc: p}
		if p.irep.aotBody != nil {
			sm = mrb.vmCompiledMethod(sc, mid, p)
		}
		mrb.DefineMethodRaw(sc, mid, sm)
		regs[ra] = SymbolValue(mid)
		if err := mrb.methodAdded(sc, mid); err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
	case OpALIAS:
		a, b := in.a(), in.b()
		ci.pc = pc + 1
		cref := mrb.crefClass(ci)
		if err := mrb.AliasMethod(cref, irep.Syms[a], irep.Syms[b]); err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		if err := mrb.methodAdded(cref, irep.Syms[a]); err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
	case OpUNDEF:
		a := in.a()
		mrb.UndefMethod(mrb.crefClass(ci), irep.Syms[a])
	case OpSCLASS:
		ra := int(in.a())
		ci.pc = pc + 1
		sc, err := mrb.SingletonClass(regs[ra])
		if err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		regs[ra] = sc.Value()
	case OpTCLASS:
		ra := int(in.a())
		regs[ra] = mrb.crefClass(ci).Value()
	case OpDEBUG:
		a, b, cc := in.a(), in.b(), in.c()
		if h, ok := mrb.debugHooks[b]; ok {
			ci.pc = pc + 1
			if err := h(mrb, ci, regs, a, cc); err != nil {
				mrb.exc = mrb.errExc(err)
				return pc, stRaise, nilValue
			}
			return ci.pc - 1, -1, nilValue
		}
	case OpERR:
		a := in.a()
		ci.pc = pc + 1
		mrb.exc = mrb.newExc(mrb.localJumpError, string(irep.Pool[a].Str)).basic()
		return pc, stRaise, nilValue
	case OpSTOP:
		ci.pc = pc + 1
		st, res := mrb.vmStop()
		return pc, st, res
	default:
		a, b, cc := in.a(), in.b(), in.c()
		ci.pc = pc + 1
		x := mrb.opHooks[in.op()]
		insn := Insn{Op: in.op(), A: a, B: b, C: cc, Ext: 0,
			Addr: cd.byteAddr(pc), Next: cd.byteAddr(pc + 1)}
		if err := x.hook(mrb, ci, regs, insn); err != nil {
			mrb.exc = mrb.errExc(err)
			return pc, stRaise, nilValue
		}
		if mrb.exc != nil {
			return pc, stRaise, nilValue
		}
		return ci.pc - 1, -1, nilValue
	}
	return pc, -1, nilValue
}

// vmSafepointArena trims gcArena to vmArena before servicing mrb.intr.
func (mrb *MrbState) vmSafepointArena(vmArena int) bool {
	if len(mrb.gcArena) != vmArena {
		mrb.gcArena = mrb.gcArena[:vmArena]
	}
	return mrb.vmSafepoint()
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
