// Decoded instructions: an irep's iseq decoded once, the first time it runs.
// Port of: no mruby counterpart (vm.c decodes operands on every dispatch,
// opcode.h FETCH_*); the loaded bytecode itself is unchanged.

package pure

import "sort"

// decodedCode is the immutable decoded instruction stream of an irep,
// shared across all MrbState workers in a SharedRuntime.
type decodedCode struct {
	insns     []dinsn
	wide      []wideInsn // overflow for instructions that do not fit in 64 bits (nil for normal ireps)
	addr      []uint32
	catch     []CatchHandler
	err       string
	numSites  int
	numIvc    int
	numConstc int
	numFstr   int
	// reqOnly: the number of required parameters when the irep starts with
	// an OP_ENTER that takes nothing else (no optional, rest, post,
	// keyword or &blk parameter), else -1. A block called with arguments
	// that need no spreading can then skip that ENTER (vm.go OpBLKCALL).
	reqOnly int8
}

// code is an irep's instruction sequence decoded for the interpreter, plus
// per-MrbState mutable call-site / iv / const / fstring caches. The frame's
// pc (CallInfo.pc) indexes insns. Everything the bytecode states in byte
// offsets is converted here: jump targets, catch handler ranges, and the
// optional-argument skip of OP_ENTER. Line numbers and extension hooks read
// byte offsets back from addr.
type code struct {
	insns  []dinsn
	sc     *decodedCode
	sites  []callCache  // call-site caches; dinsn.x of a send indexes them
	ivc    []ivCache    // GETIV/SETIV caches; dinsn.x of those indexes them
	constc []constCache // GETCONST caches; dinsn.x of those indexes them
	fstr   []fstrCache  // opFString caches; dinsn.x of those indexes them
	// blkParam: whether the irep's &blk parameter keeps its block lazy
	// (blockParamSafe): 0 not known yet, 1 yes, -1 no
	blkParam int8
	// noDefs: the same for RProc.noDefs
	noDefs int8
}

// fstrCache is an opFString site's frozen literal, valid while String's
// method serial is the one it was taken under (no -@ redefined since).
type fstrCache struct {
	v      Value
	mrb    *MrbState
	serial uint32
}

// dinsn is one packed 64-bit decoded instruction:
//
//	standard:  op[8:0] | a[23:9] | b[39:24] | c[47:40] | x[63:48]
//	jump:      op[8:0] | a[23:9] | _[31:24] | target_int32[63:32]
//	OpENTER:   op[8:0] | aspec[32:9]
//	OpLOADI32: op[8:0] | a[23:9] | _[31:24] | imm_int32[63:32]
//	opWide:    op[8:0] | _[31:9] | wide_idx_uint32[63:32]
type dinsn uint64

func (d dinsn) op() Opcode      { return Opcode(d & 0x1ff) }
func (d dinsn) a() uint32       { return uint32((d >> 9) & 0x7fff) }
func (d dinsn) b() uint16       { return uint16((d >> 24) & 0xffff) }
func (d dinsn) c() uint16       { return uint16((d >> 40) & 0xff) }
func (d dinsn) x() int32        { return int32((d >> 48) & 0xffff) }
func (d dinsn) jmpTarget() int  { return int(int32(d >> 32)) }
func (d dinsn) aspec() MrbAspec { return MrbAspec((d >> 9) & 0xffffff) }
func (d dinsn) imm32() int32    { return int32(d >> 32) }
func (d dinsn) wideIdx() int    { return int(uint32(d >> 32)) }

func packInsn(op Opcode, a uint32, b, c uint16, x int32) dinsn {
	return dinsn(op&0x1ff) |
		dinsn(a&0x7fff)<<9 |
		dinsn(b)<<24 |
		dinsn(c&0xff)<<40 |
		dinsn(uint16(x))<<48
}

func packJump(op Opcode, a uint32, target int32) dinsn {
	return dinsn(op&0x1ff) |
		dinsn(a&0x7fff)<<9 |
		dinsn(uint32(target))<<32
}

func packEnter(aspec uint32) dinsn {
	return dinsn(OpENTER&0x1ff) | dinsn(aspec&0xffffff)<<9
}

func packLoadI32(a uint32, imm int32) dinsn {
	return dinsn(OpLOADI32&0x1ff) |
		dinsn(a&0x7fff)<<9 |
		dinsn(uint32(imm))<<32
}

func packWide(idx int) dinsn {
	return dinsn(opWide&0x1ff) | dinsn(uint32(idx))<<32
}

func copToIdx(op Opcode) uint64 {
	switch op {
	case OpEQ:
		return 0
	case OpLT:
		return 1
	case OpLE:
		return 2
	case OpGT:
		return 3
	default: // OpGE
		return 4
	}
}

var idxToCop = [8]Opcode{OpEQ, OpLT, OpLE, OpGT, OpGE, OpEQ, OpEQ, OpEQ}

// opMovePair: a1[9..19] | b1[20..30] | a2[31..41] | b2[42..52]
func packMovePair(a1, b1, a2, b2 uint32) dinsn {
	return dinsn(opMovePair&0x1ff) |
		dinsn(a1&0x7ff)<<9 |
		dinsn(b1&0x7ff)<<20 |
		dinsn(a2&0x7ff)<<31 |
		dinsn(b2&0x7ff)<<42
}
func (d dinsn) mpA1() int { return int((d >> 9) & 0x7ff) }
func (d dinsn) mpB1() int { return int((d >> 20) & 0x7ff) }
func (d dinsn) mpA2() int { return int((d >> 31) & 0x7ff) }
func (d dinsn) mpB2() int { return int((d >> 42) & 0x7ff) }

// opMoveAddImm: ra[9..19] | rb[20..30] | imm[31..38] | isSub[39]
func packMoveAddImm(ra, rb, imm uint32, isSub bool) dinsn {
	var sub uint64
	if isSub {
		sub = 1
	}
	return dinsn(opMoveAddImm&0x1ff) |
		dinsn(ra&0x7ff)<<9 |
		dinsn(rb&0x7ff)<<20 |
		dinsn(imm&0xff)<<31 |
		dinsn(sub)<<39
}
func (d dinsn) maiA() int     { return int((d >> 9) & 0x7ff) }
func (d dinsn) maiB() int     { return int((d >> 20) & 0x7ff) }
func (d dinsn) maiImm() int64 { return int64((d >> 31) & 0xff) }
func (d dinsn) maiSub() bool  { return (d>>39)&1 != 0 }

// opMoveArith: ra[9..19] | rb[20..30] | isSub[31]
func packMoveArith(ra, rb uint32, isSub bool) dinsn {
	var sub uint64
	if isSub {
		sub = 1
	}
	return dinsn(opMoveArith&0x1ff) |
		dinsn(ra&0x7ff)<<9 |
		dinsn(rb&0x7ff)<<20 |
		dinsn(sub)<<31
}
func (d dinsn) maA() int    { return int((d >> 9) & 0x7ff) }
func (d dinsn) maB() int    { return int((d >> 20) & 0x7ff) }
func (d dinsn) maSub() bool { return (d>>31)&1 != 0 }

// opAddILvJmp / opSubILvJmp: ra[9..19] | imm[20..27] | target[32..63]
func packAddILvJmp(op Opcode, ra, imm uint32, target int32) dinsn {
	return dinsn(op&0x1ff) |
		dinsn(ra&0x7ff)<<9 |
		dinsn(imm&0xff)<<20 |
		dinsn(uint32(target))<<32
}
func (d dinsn) ailA() int      { return int((d >> 9) & 0x7ff) }
func (d dinsn) ailImm() uint16 { return uint16((d >> 20) & 0xff) }
func (d dinsn) ailTarget() int { return int(int32(d >> 32)) }

// opCmpJmpIf / opCmpJmpNot: ra[9..19] | copIdx[20..22] | x[23..38] | target[39..63]
func packCmpJmp(op, cop Opcode, ra uint32, site, target int32) dinsn {
	return dinsn(op&0x1ff) |
		dinsn(ra&0x7ff)<<9 |
		dinsn(copToIdx(cop))<<20 |
		dinsn(uint32(site)&0xffff)<<23 |
		dinsn(uint32(target)&0x1ffffff)<<39
}
func (d dinsn) cjA() int      { return int((d >> 9) & 0x7ff) }
func (d dinsn) cjCop() Opcode { return idxToCop[(d>>20)&7] }
func (d dinsn) cjSite() int   { return int((d >> 23) & 0xffff) }
func (d dinsn) cjTarget() int { return int((d >> 39) & 0x1ffffff) }

// opMoveCmpReg: ra[9..19] | rb1[20..30] | rb2[31..41] | copIdx[42..44] | isNot[45] | target[46..63]
func packMoveCmpReg(ra, rb1, rb2 uint32, cop Opcode, isNot bool, target int32) dinsn {
	var notBit uint64
	if isNot {
		notBit = 1
	}
	return dinsn(opMoveCmpReg&0x1ff) |
		dinsn(ra&0x7ff)<<9 |
		dinsn(rb1&0x7ff)<<20 |
		dinsn(rb2&0x7ff)<<31 |
		dinsn(copToIdx(cop))<<42 |
		dinsn(notBit)<<45 |
		dinsn(uint32(target)&0x3ffff)<<46
}
func (d dinsn) mcrA() int      { return int((d >> 9) & 0x7ff) }
func (d dinsn) mcrB1() int     { return int((d >> 20) & 0x7ff) }
func (d dinsn) mcrB2() int     { return int((d >> 31) & 0x7ff) }
func (d dinsn) mcrCop() Opcode { return idxToCop[(d>>42)&7] }
func (d dinsn) mcrNot() bool   { return (d>>45)&1 != 0 }
func (d dinsn) mcrTarget() int { return int((d >> 46) & 0x3ffff) }

// opMoveCmpImm: ra[9..19] | rb[20..30] | copIdx[31..33] | isNot[34] | imm12[35..46] | target[47..63]
func packMoveCmpImm(ra, rb uint32, cop Opcode, isNot bool, imm, target int32) dinsn {
	var notBit uint64
	if isNot {
		notBit = 1
	}
	return dinsn(opMoveCmpImm&0x1ff) |
		dinsn(ra&0x7ff)<<9 |
		dinsn(rb&0x7ff)<<20 |
		dinsn(copToIdx(cop))<<31 |
		dinsn(notBit)<<34 |
		dinsn(uint64(imm)&0xfff)<<35 |
		dinsn(uint32(target)&0x1ffff)<<47
}
func (d dinsn) mciA() int      { return int((d >> 9) & 0x7ff) }
func (d dinsn) mciB() int      { return int((d >> 20) & 0x7ff) }
func (d dinsn) mciCop() Opcode { return idxToCop[(d>>31)&7] }
func (d dinsn) mciNot() bool   { return (d>>34)&1 != 0 }
func (d dinsn) mciImm() int64  { return int64(int64(d<<17) >> 52) } // sign-extend 12 bits at [35..46]
func (d dinsn) mciTarget() int { return int((d >> 47) & 0x1ffff) }

// wideInsn is the unpacked decoded instruction used during decode/fusion passes
// and as the overflow entry for opWide instructions.
type wideInsn struct {
	a    uint32 // first operand (24 bits for OP_ENTER)
	b, c uint16
	x    int32  // a send's call-site index; a jump's target instruction
	op   Opcode // the opcode, an extension byte, or a decoded form below
	ext  uint8  // the OP_EXTn prefix it had (for extension hooks)
}

// Decoded forms: opcodes the interpreter dispatches on that bytecode never
// contains. Decoding rewrites instruction sequences into them; each keeps
// the meaning of the bytecode it replaces.
const (
	// opInvalid marks an instruction that could not be decoded (code.err).
	opInvalid Opcode = 0x100 + iota
	// opCmpJmpIf / opCmpJmpNot fuse a comparison (c = OpEQ..OpGE, on R[a]
	// and R[a+1], result into R[a]) with the OP_JMPIF / OP_JMPNOT on R[a]
	// right after it. The jump instruction stays in place: its target is
	// read from it, and when the comparison falls back to a method send it
	// runs as usual after the send returns.
	opCmpJmpIf
	opCmpJmpNot
	// opMoveCmpImm heads "MOVE R[a],R[b]; LOADI R[a+1],imm; R[a] cmp
	// R[a+1] + JMPIF/JMPNOT R[a]" (a local compared with a literal). The
	// three instructions after it stay in place: the LOADI holds imm in x,
	// the fused compare+jump names the comparison, the jump its target.
	// When R[b] is an Integer (and no operator is redefined) the head does
	// all of it; otherwise it does only the MOVE and the rest runs as usual.
	opMoveCmpImm
	// opMoveCmpReg heads "MOVE R[a],R[b]; MOVE R[a+1],R[c]; compare+jump"
	// (two locals compared, `i < n`): for two Integers it does all of it,
	// otherwise only the first MOVE.
	opMoveCmpReg
	// opMoveAddImm heads "MOVE R[a],R[b]; ADDI/SUBI R[a],imm" (`n - 1`).
	opMoveAddImm
	// opMoveArith heads "MOVE R[a],R[b]; ADD/SUB R[a-1]" (`s + x`).
	opMoveArith
	// opAddILvJmp / opSubILvJmp fuse "ADDILV/SUBILV; JMP" (`i += 1` at a
	// loop's back edge). Not an Integer: the ADDILV's work, then the JMP.
	opAddILvJmp
	opSubILvJmp
	// opFString heads "STRING R[a],L[b]; SEND0 R[a],:-@", a frozen string
	// literal (prism.go rewrites them to "lit".-@ under
	// frozen_string_literal). While String#-@ is the builtin it loads one
	// frozen String per site (code.fstr[x]), shared by equal literals of the
	// state as MRI's fstring table, and skips the send; otherwise it is the
	// STRING and the send runs.
	opFString
	// opMovePair executes two consecutive register copies in order.
	opMovePair
	// opMoveSend0 copies the receiver and dispatches the following SEND0.
	// Branches can still enter the SEND0 directly.
	opMoveSend0
	// opDefinedIvar heads "LOADSELF R[a]; LOADSYM R[a+1],:@x; SSEND
	// R[a],:__defined_ivar?,1" (prism.go's `defined?(@x)`); b is the
	// LOADSYM's symbol, x the send's call site. While that site holds the
	// builtin for self's class it answers in place; otherwise it is the
	// LOADSELF and the other two run as usual.
	opDefinedIvar
	// opSplatSend heads "LOADNIL R[a+1]; MOVE R[a+2],R[y]; ARYCAT R[a+1];
	// SEND/SSEND R[a] n=*" (`recv.m(*ary)`). When R[y] is an Array whose
	// elements fit in the frame's registers (with the block slot after
	// them) it sends them as positional arguments, with no Array made for
	// the call, through a call site of its own (x); else it is the LOADNIL
	// and the other three run as usual.
	opSplatSend
	// opArrayHash heads "ARRAY R[a],b; SEND0 R[a],:hash" (`[x, y].hash`).
	// While the send's call site (x) holds the builtin Array#hash it hashes
	// R[a]..R[a+b-1] in place, with no Array made; otherwise it is the ARRAY
	// and the SEND0 runs as usual.
	opArrayHash
	// opFwdSend heads the argument-forwarding call `recv.m(*a, **k, &b)`
	// (what `def m(...) = recv.m(...)`, and so Rails' delegate, compiles
	// to): "LOADNIL R[a]; MOVE R[a+1],R[b]; ARYCAT R[a]" then, when c&1,
	// "HASH R[a+1],0; MOVE R[a+2],R[kw]; HASHCAT R[a+1]", then, when c&2,
	// "MOVE R[blk slot],R[blk]", then the send (SEND/SSEND, SENDB/SSENDB
	// with c&2). While R[b] is an Array and R[kw] an empty Hash it sends
	// the elements as positional arguments with no Array or Hash made, on
	// call site x; otherwise it is the LOADNIL and the sequence runs.
	opFwdSend
	// opWide dispatches an instruction whose operands exceed the 64-bit
	// packed dinsn format, indexing decodedCode.wide.
	opWide
	// opEnd terminates every decoded instruction stream so vmExecLoop does
	// not check pc < len(insns) on every opcode.
	opEnd
	numDecodedOps
)

// decoded returns the irep's per-state decoded code, decoding it on first
// use. The lookup is small enough to inline at every frame switch.
func (ir *Irep) decoded(mrb *MrbState) *code {
	id := int(ir.id)
	codes := mrb.irepCodes
	if id < len(codes) && codes[id] != nil {
		return codes[id]
	}
	return ir.decode(mrb)
}

// decode is decoded's slow path: the first run of ir in this state.
//
//go:noinline
func (ir *Irep) decode(mrb *MrbState) *code {
	if cd := mrb.irepCode(ir); cd != nil {
		return cd
	}
	var ks *knownSyms
	var hooks map[Opcode]extOp
	if mrb != nil {
		ks = &mrb.sym
		hooks = mrb.opHooks
	}
	var sc *decodedCode
	if len(hooks) == 0 {
		sc = ir.getSharedCode(ks)
	} else {
		sc = decodeIrepShared(hooks, ks, ir)
	}
	cd := &code{
		insns: sc.insns,
		sc:    sc,
	}
	if sc.numSites > 0 {
		cd.sites = make([]callCache, sc.numSites)
	}
	if sc.numIvc > 0 {
		cd.ivc = make([]ivCache, sc.numIvc)
	}
	if sc.numConstc > 0 {
		cd.constc = make([]constCache, sc.numConstc)
	}
	if sc.numFstr > 0 {
		cd.fstr = make([]fstrCache, sc.numFstr)
	}
	if mrb != nil {
		mrb.setIrepCode(ir, cd)
	}
	return cd
}

func (ir *Irep) getSharedCode(ks *knownSyms) *decodedCode {
	if sc := ir.sharedCode.Load(); sc != nil {
		return sc
	}
	ir.decodeMu.Lock()
	defer ir.decodeMu.Unlock()
	if sc := ir.sharedCode.Load(); sc != nil {
		return sc
	}
	sc := decodeIrepShared(nil, ks, ir)
	ir.sharedCode.Store(sc)
	return sc
}

// rawCode is the temporary unpacked buffer used while decoding and fusing an irep.
type rawCode struct {
	insns []wideInsn
	sc    *decodedCode
}

func (cd *rawCode) indexAt(b int) int {
	return sort.Search(len(cd.sc.addr)-1, func(i int) bool { return int(cd.sc.addr[i]) >= b })
}

func fitsStandard(d *wideInsn) bool {
	return (d.op < NumOpcodes || d.op >= opInvalid || d.ext == 0) && d.a < 0x8000 && d.c < 0x100 && d.x < 0x10000
}

func fitsJump(d *wideInsn) bool {
	return d.a < 0x8000
}

func packInsns(raw []wideInsn) ([]dinsn, []wideInsn) {
	out := make([]dinsn, len(raw))
	var wide []wideInsn
	addWide := func(w wideInsn) dinsn {
		idx := len(wide)
		wide = append(wide, w)
		return packWide(idx)
	}
	for i, w := range raw {
		switch w.op {
		case opInvalid:
			out[i] = packInsn(opInvalid, 0, 0, 0, 0)
		case OpENTER:
			if w.a < 0x1000000 {
				out[i] = packEnter(w.a)
			} else {
				out[i] = addWide(w)
			}
		case OpJMP, OpJMPUW, OpJMPIF, OpJMPNOT, OpJMPNIL:
			if fitsJump(&w) {
				out[i] = packJump(w.op, w.a, w.x)
			} else {
				out[i] = addWide(w)
			}
		case OpLOADI32:
			if fitsJump(&w) {
				out[i] = packLoadI32(w.a, int32(uint32(w.b)<<16|uint32(w.c)))
			} else {
				out[i] = addWide(w)
			}
		case OpLOADI__1, OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7,
			OpLOADI8, OpLOADINEG, OpLOADI16:
			if w.a < 0x8000 && w.c < 0x100 && (w.x == -1 || (w.x >= -0x8000 && w.x <= 0x7fff)) {
				out[i] = packInsn(w.op, w.a, w.b, w.c, w.x)
			} else {
				out[i] = addWide(w)
			}
		case opMovePair:
			m2 := raw[i+1]
			out[i] = packMovePair(w.a, uint32(w.b), m2.a, uint32(m2.b))
		case opMoveAddImm:
			ai := raw[i+1]
			out[i] = packMoveAddImm(w.a, uint32(w.b), uint32(ai.b), ai.op == OpSUBI)
		case opMoveArith:
			ar := raw[i+1]
			out[i] = packMoveArith(w.a, uint32(w.b), ar.op == OpSUB)
		case opAddILvJmp, opSubILvJmp:
			jmp := raw[i+1]
			out[i] = packAddILvJmp(w.op, w.a, uint32(w.c), jmp.x)
		case opCmpJmpIf, opCmpJmpNot:
			jmp := raw[i+1]
			out[i] = packCmpJmp(w.op, Opcode(w.c), w.a, w.x, jmp.x)
		case opMoveCmpReg:
			m2, cj, jmp := raw[i+1], raw[i+2], raw[i+3]
			out[i] = packMoveCmpReg(w.a, uint32(w.b), uint32(m2.b), Opcode(cj.c), cj.op == opCmpJmpNot, jmp.x)
		case opMoveCmpImm:
			li, cj, jmp := raw[i+1], raw[i+2], raw[i+3]
			out[i] = packMoveCmpImm(w.a, uint32(w.b), Opcode(cj.c), cj.op == opCmpJmpNot, li.x, jmp.x)
		default:
			if fitsStandard(&w) && (w.x >= 0 || w.x == -1) {
				x := w.x
				if x < 0 {
					x = 0
				}
				out[i] = packInsn(w.op, w.a, w.b, w.c, x)
			} else {
				out[i] = addWide(w)
			}
		}
	}
	return out, wide
}

// decodeIrepShared decodes ir; ks (nil for none) names the methods some
// decoded forms stand for, as the symbol table that loaded ir interns them.
func decodeIrepShared(opHooks map[Opcode]extOp, ks *knownSyms, ir *Irep) *decodedCode {
	sc := &decodedCode{reqOnly: -1}
	cd := &rawCode{sc: sc}
	iseq := ir.Iseq
	if len(iseq) >= 4 && Opcode(iseq[0]) == OpENTER {
		if a := MrbAspec(uint32(iseq[1])<<16 | uint32(iseq[2])<<8 | uint32(iseq[3])); a&^0x7c0000 == 0 {
			sc.reqOnly = int8(a.req())
		}
	}
	for pc := 0; pc < len(iseq); {
		in := Decode(iseq, pc)
		if in.Op >= NumOpcodes {
			// an extension opcode: its operand format comes from the hook
			if x, ok := opHooks[in.Op]; ok {
				a, b, c, next := fetch(iseq, in.Addr+1+boolInt(in.Ext != 0), x.fmt, in.Ext)
				in.A, in.B, in.C, in.Next, in.Invalid = a, b, c, next, next < 0
			}
		}
		if in.Op == OpNOP && !beginsEnsure(ir, in.Next) {
			// dropped: a jump or handler naming its offset lands on the next
			// instruction (indexAt), which is where a NOP would have led.
			// Not the one before an ensure's range: a redo that jumps to it
			// leaves the range, and so runs the ensure clause
			pc = in.Next
			continue
		}
		sc.addr = append(sc.addr, uint32(pc))
		if in.Invalid {
			sc.err = "invalid or truncated instruction " + in.Op.String()
			if in.Op >= NumOpcodes {
				sc.err = "unknown opcode " + in.Op.String()
			}
			cd.insns = append(cd.insns, wideInsn{op: opInvalid})
			break
		}
		d := wideInsn{a: in.A, b: in.B, c: in.C, op: in.Op, ext: in.Ext, x: -1}
		// a jump's offset is relative to the byte after the jump itself
		// (not to the next decoded instruction: NOPs are dropped). Keep
		// the target's byte offset here; it becomes an index below.
		switch in.Op {
		case OpJMP, OpJMPUW:
			d.x = int32(in.Next + int(int16(in.A)))
			d.a = 0 // raw signed offset is consumed; OpJMP/OpJMPUW have no register operand
		case OpJMPIF, OpJMPNOT, OpJMPNIL:
			d.x = int32(in.Next + int(int16(in.B)))
		}
		if isSendOp(in.Op) {
			d.x = int32(sc.numSites)
			sc.numSites++
		} else if in.Op == OpGETIV || in.Op == OpSETIV {
			d.x = int32(sc.numIvc)
			sc.numIvc++
		} else if in.Op == OpGETCONST {
			d.x = int32(sc.numConstc)
			sc.numConstc++
		}
		cd.insns = append(cd.insns, d)
		pc = in.Next
	}
	sc.addr = append(sc.addr, uint32(len(iseq)))

	// jump targets: byte offset -> instruction index
	for i := range cd.insns {
		switch d := &cd.insns[i]; d.op {
		case OpJMP, OpJMPUW, OpJMPIF, OpJMPNOT, OpJMPNIL:
			d.x = int32(cd.indexAt(int(d.x)))
		}
	}
	if len(ir.Catch) > 0 {
		sc.catch = make([]CatchHandler, len(ir.Catch))
		for i, h := range ir.Catch {
			sc.catch[i] = CatchHandler{
				Type:   h.Type,
				Begin:  uint32(cd.indexAt(int(h.Begin))),
				End:    uint32(cd.indexAt(int(h.End))),
				Target: uint32(cd.indexAt(int(h.Target))),
			}
		}
	}
	fuseCompareJumps(cd)
	if ks != nil {
		sc.numFstr = fuseFrozenStrings(ks.uminus, ir, cd)
		fuseDefinedIvars(ks.definedIvar, ir, cd)
	}
	fuseFwdSends(cd)
	fuseSplatSends(cd)
	if ks != nil {
		fuseArrayHashes(ks.hash, ir, cd)
	}
	markLazyBlocks(cd)
	fuseMoves(cd)
	fuseMoveSends(cd)
	coalesceReturns(ir, cd)
	sc.insns, sc.wide = packInsns(cd.insns)
	sc.insns = append(sc.insns, packInsn(opEnd, 0, 0, 0, 0))
	return sc
}

// vmExecWide executes an opWide instruction from the current frame's sc.wide.
// Returns (newPC, -1) when execution should continue with newPC+1, or
// (newPC, st) with a loop status (stNext/stJump/stRaise/stDone) when the
// frame or unwinding changed.
func (mrb *MrbState) vmExecWide(pc int) (int, int) {
	c := mrb.c
	ci := c.cis[c.ci]
	cd := ci.cd
	regs := c.stack[ci.base:]
	w := &cd.sc.wide[cd.insns[pc].wideIdx()]
	p := pc
	newPC := pc
	switch w.op {
	case opInvalid:
		ci.pc = p + 1
		mrb.exc = mrb.newExc(mrb.scriptError, cd.sc.err).basic()
		return newPC, stRaise
	case OpENTER:
		ci.pc = p + 1
		if err := mrb.vmEnter(ci, MrbAspec(w.a)); err != nil {
			mrb.exc = mrb.errExc(err)
			return newPC, stRaise
		}
		return newPC, -1
	case OpJMP:
		tgt := int(w.x)
		newPC = tgt - 1
		ci.pc = tgt
		if tgt <= p && mrb.intr.Load() != 0 {
			if mrb.vmSafepoint() {
				return newPC, stRaise
			}
		}
		return newPC, -1
	case OpJMPIF:
		if regs[int(w.a)].Truthy() {
			tgt := int(w.x)
			newPC = tgt - 1
			ci.pc = tgt
			if tgt <= p && mrb.intr.Load() != 0 {
				if mrb.vmSafepoint() {
					return newPC, stRaise
				}
			}
		}
		return newPC, -1
	case OpJMPNOT:
		if !regs[int(w.a)].Truthy() {
			tgt := int(w.x)
			newPC = tgt - 1
			ci.pc = tgt
			if tgt <= p && mrb.intr.Load() != 0 {
				if mrb.vmSafepoint() {
					return newPC, stRaise
				}
			}
		}
		return newPC, -1
	case OpJMPNIL:
		if regs[int(w.a)].IsNil() {
			tgt := int(w.x)
			newPC = tgt - 1
			ci.pc = tgt
			if tgt <= p && mrb.intr.Load() != 0 {
				if mrb.vmSafepoint() {
					return newPC, stRaise
				}
			}
		}
		return newPC, -1
	case OpJMPUW:
		ci.pc = p + 1
		return newPC, mrb.vmJumpUW(int(w.x))
	case OpLOADI32:
		regs[int(w.a)] = IntValue(int64(int32(uint32(w.b)<<16 | uint32(w.c))))
		return newPC, -1
	default:
		if w.op >= NumOpcodes && w.op < opInvalid {
			ci.pc = p + 1
			x := mrb.opHooks[w.op]
			insn := Insn{Op: w.op, A: w.a, B: w.b, C: w.c, Ext: w.ext,
				Addr: cd.byteAddr(p), Next: cd.byteAddr(p + 1)}
			if err := x.hook(mrb, ci, regs, insn); err != nil {
				mrb.exc = mrb.errExc(err)
				return newPC, stRaise
			}
			if mrb.exc != nil {
				return newPC, stRaise
			}
			newPC = ci.pc - 1
			return newPC, -1
		}
		ci.pc = p + 1
		mrb.exc = mrb.newExc(mrb.scriptError, "unsupported wide opcode "+w.op.String()).basic()
		return newPC, stRaise
	}
}

func coalesceReturns(ir *Irep, cd *rawCode) {
	entered := enteredInsns(cd)
	nlocals := uint32(ir.Nlocals)
	for i := 0; i < len(cd.insns); i++ {
		d1 := &cd.insns[i]
		switch d1.op {
		case opMovePair, opMoveSend0, opMoveAddImm, opMoveArith:
			i++
			continue
		case opMoveCmpImm, opMoveCmpReg, opDefinedIvar:
			i += 2
			continue
		case opSplatSend:
			i += 3
			continue
		case opArrayHash:
			i++
			continue
		case opFwdSend:
			i += fwdSendLen(d1.c) - 1
			continue
		}
		if d1.op == OpMOVE && d1.ext == 0 && d1.a == uint32(d1.b) {
			d1.op = OpNOP
			continue
		}
		if i+1 >= len(cd.insns) || d1.ext != 0 || entered[int32(i+1)] {
			continue
		}
		d2 := &cd.insns[i+1]
		if d2.op != OpRETURN || d2.ext != 0 || d2.a != d1.a || d1.a < nlocals {
			continue
		}
		switch d1.op {
		case OpMOVE:
			d1.op = OpRETURN
			d1.a = uint32(d1.b)
		case OpLOADNIL:
			d1.op = OpRETNIL
		case OpLOADTRUE:
			d1.op = OpRETTRUE
		case OpLOADFALSE:
			d1.op = OpRETFALSE
		case OpLOADSELF:
			d1.op = OpRETSELF
		}
	}
}

// fuseMoves retains the second MOVE in the decoded stream so its address
// can still be used by the interpreter. The fused head skips that dispatch.
func fuseMoves(cd *rawCode) {
	for i := 0; i+1 < len(cd.insns); i++ {
		m1, m2 := &cd.insns[i], &cd.insns[i+1]
		if m1.op == OpMOVE && m2.op == OpMOVE && fitsStandard(m1) && fitsStandard(m2) &&
			m1.a < 2048 && m1.b < 2048 && m2.a < 2048 && m2.b < 2048 {
			m1.op = opMovePair
			i++
		}
	}
}

func fuseMoveSends(cd *rawCode) {
	for i := 0; i+1 < len(cd.insns); i++ {
		move, send := &cd.insns[i], &cd.insns[i+1]
		if move.op == OpMOVE && send.op == OpSEND0 && move.a == send.a && fitsStandard(move) && fitsStandard(send) {
			move.op = opMoveSend0
		}
	}
}

// fuseDefinedIvars marks the `defined?(@x)` sequences opDefinedIvar heads,
// unless something jumps into them.
func fuseDefinedIvars(definedIvar MrbSym, ir *Irep, cd *rawCode) {
	if definedIvar == 0 {
		return
	}
	var entered map[int32]bool
	for i := 0; i+2 < len(cd.insns); i++ {
		d, ls, send := &cd.insns[i], &cd.insns[i+1], &cd.insns[i+2]
		if d.op != OpLOADSELF || ls.op != OpLOADSYM || send.op != OpSSEND || d.ext|ls.ext|send.ext != 0 ||
			ls.a != d.a+1 || send.a != d.a || send.c != 1 || int(send.b) >= len(ir.Syms) || ir.Syms[send.b] != definedIvar ||
			!fitsStandard(d) || !fitsStandard(send) {
			continue
		}
		if entered == nil {
			entered = enteredInsns(cd)
		}
		if entered[int32(i+1)] || entered[int32(i+2)] {
			continue
		}
		d.op = opDefinedIvar
		d.b = ls.b
		d.x = send.x
	}
}

// fuseArrayHashes marks the `[x, y].hash` sequences opArrayHash heads,
// unless something jumps into the send.
func fuseArrayHashes(hash MrbSym, ir *Irep, cd *rawCode) {
	if hash == 0 {
		return
	}
	var entered map[int32]bool
	for i := 0; i+1 < len(cd.insns); i++ {
		ary, send := &cd.insns[i], &cd.insns[i+1]
		if ary.op != OpARRAY || send.op != OpSEND0 || ary.ext|send.ext != 0 || send.a != ary.a ||
			int(send.b) >= len(ir.Syms) || ir.Syms[send.b] != hash || !fitsStandard(ary) || !fitsStandard(send) {
			continue
		}
		if entered == nil {
			entered = enteredInsns(cd)
		}
		if entered[int32(i+1)] {
			continue
		}
		ary.op = opArrayHash
		ary.x = send.x
	}
}

// fwdSendLen is the number of instructions of an opFwdSend sequence with
// variant bits c.
func fwdSendLen(c uint16) int {
	n := 4
	if c&1 != 0 {
		n += 3
	}
	if c&2 != 0 {
		n++
	}
	return n
}

// fuseFwdSends marks the `recv.m(*a, **k, &b)` sequences with keywords or
// a block (opFwdSend; see there), unless something jumps into them, and
// gives each its own call site. The plain `recv.m(*a)` is opSplatSend's.
func fuseFwdSends(cd *rawCode) {
	var entered map[int32]bool
	for i := 0; i+4 < len(cd.insns); i++ {
		ln, mv, cat := &cd.insns[i], &cd.insns[i+1], &cd.insns[i+2]
		if ln.op != OpLOADNIL || mv.op != OpMOVE || cat.op != OpARYCAT || ln.ext|mv.ext|cat.ext != 0 ||
			mv.a != ln.a+1 || cat.a != ln.a || ln.a == 0 || !fitsStandard(ln) || !fitsStandard(mv) {
			continue
		}
		var c uint16
		j := i + 3
		if j+3 < len(cd.insns) {
			h, km, hc := &cd.insns[j], &cd.insns[j+1], &cd.insns[j+2]
			if h.op == OpHASH && km.op == OpMOVE && hc.op == OpHASHCAT && h.ext|km.ext|hc.ext == 0 &&
				h.a == ln.a+1 && h.b == 0 && km.a == ln.a+2 && hc.a == ln.a+1 && fitsStandard(km) {
				c |= 1
				j += 3
			}
		}
		slot := ln.a + 1 // the block slot of a send of R[a-1] with n=*
		if c&1 != 0 {
			slot++
		}
		if j < len(cd.insns) {
			if bm := &cd.insns[j]; bm.op == OpMOVE && bm.ext == 0 && bm.a == slot && fitsStandard(bm) {
				c |= 2
				j++
			}
		}
		if c == 0 || j >= len(cd.insns) {
			continue
		}
		send := &cd.insns[j]
		wantC := uint16(callMaxArgs)
		if c&1 != 0 {
			wantC |= callMaxArgs << 4
		}
		okOp := send.op == OpSEND || send.op == OpSSEND
		if c&2 != 0 {
			okOp = send.op == OpSENDB || send.op == OpSSENDB
		}
		if !okOp || send.ext != 0 || send.c != wantC || send.a+1 != ln.a || !fitsStandard(send) || cd.sc.numSites >= 0x10000 {
			continue
		}
		if entered == nil {
			entered = enteredInsns(cd)
		}
		inside := false
		for k := i + 1; k <= j; k++ {
			inside = inside || entered[int32(k)]
		}
		if inside {
			continue
		}
		ln.op = opFwdSend
		ln.b = uint16(mv.b)
		ln.c = c
		ln.x = int32(cd.sc.numSites)
		cd.sc.numSites++
		i = j
	}
}

// fuseSplatSends marks the `recv.m(*ary)` sequences opSplatSend heads,
// unless something jumps into them, and gives each its own call site.
func fuseSplatSends(cd *rawCode) {
	var entered map[int32]bool
	for i := 0; i+3 < len(cd.insns); i++ {
		ln, mv, cat, send := &cd.insns[i], &cd.insns[i+1], &cd.insns[i+2], &cd.insns[i+3]
		if ln.op != OpLOADNIL || mv.op != OpMOVE || cat.op != OpARYCAT || (send.op != OpSEND && send.op != OpSSEND) ||
			ln.ext|mv.ext|cat.ext|send.ext != 0 || send.c != callMaxArgs ||
			ln.a != send.a+1 || mv.a != send.a+2 || cat.a != send.a+1 ||
			!fitsStandard(ln) || !fitsStandard(mv) || !fitsStandard(send) || cd.sc.numSites >= 0x10000 {
			continue
		}
		if entered == nil {
			entered = enteredInsns(cd)
		}
		if entered[int32(i+1)] || entered[int32(i+2)] || entered[int32(i+3)] {
			continue
		}
		ln.op = opSplatSend
		ln.x = int32(cd.sc.numSites)
		cd.sc.numSites++
	}
}

// markLazyBlocks sets c=1 on an OP_BLOCK whose proc goes straight into the
// call after it (SENDB/SSENDB/SUPER with that register as the block slot):
// a lazy block (proc.go procLazy). It also sets c=1 on an OP_BLKPUSH right
// before the OP_BLKCALL of the same register (`yield`): the block is only
// called, not kept.
func markLazyBlocks(cd *rawCode) {
	for i := 0; i+1 < len(cd.insns); i++ {
		d, j := &cd.insns[i], &cd.insns[i+1]
		if d.ext != 0 || j.ext != 0 {
			continue
		}
		switch d.op {
		case OpBLOCK:
			var cc uint16
			switch j.op {
			case OpSENDB, OpSSENDB:
				cc = j.c
			case OpSUPER:
				cc = j.b
			default:
				continue
			}
			if blockReg(int(j.a), cc) == int(d.a) {
				d.c = 1
			}
		case OpBLKPUSH:
			if j.op == OpBLKCALL && j.a == d.a {
				d.c = 1
			}
		}
	}
}

// blockReg is the block register of a send of argument layout cc at R[a].
func blockReg(a int, cc uint16) int {
	if cc < callMaxArgs {
		return a + int(cc) + 1
	}
	return a + bidxOf(int(cc&0xf), int(cc>>4)&0xf)
}

// chilledDebugTag is the OP_DEBUG tag oruby's mrbc puts after a string
// literal that MRI would chill (ORUBY_CHILLED_DEBUG_TAG, oruby-vm-compat.h).
const chilledDebugTag = 0xce

// fuseFrozenStrings rewrites "STRING R[a]; SEND0 R[a],:-@" into opFString,
// also with the chilled-literal OP_DEBUG oruby's mrbc emits between them
// (the String it would mark is the one -@ replaces), unless something
// jumps into the sequence. The head's c is the number of instructions it
// covers.
func fuseFrozenStrings(uminus MrbSym, ir *Irep, cd *rawCode) int {
	if uminus == 0 {
		return 0
	}
	numFstr := 0
	var entered map[int32]bool
	for i := 0; i+1 < len(cd.insns); i++ {
		d := &cd.insns[i]
		if d.op != OpSTRING || d.ext != 0 || !fitsStandard(d) || numFstr >= 0x10000 {
			continue
		}
		n := 1
		if dbg := &cd.insns[i+n]; dbg.op == OpDEBUG && dbg.a == d.a && dbg.b == chilledDebugTag && dbg.ext == 0 && i+2 < len(cd.insns) {
			n++
		}
		j := &cd.insns[i+n]
		if j.op != OpSEND0 || j.a != d.a || j.ext != 0 || int(j.b) >= len(ir.Syms) || ir.Syms[j.b] != uminus {
			continue
		}
		if entered == nil {
			entered = enteredInsns(cd)
		}
		if entered[int32(i+1)] || entered[int32(i+n)] {
			continue
		}
		d.op = opFString
		d.c = uint16(n + 1)
		d.x = int32(numFstr)
		numFstr++
	}
	return numFstr
}

// enteredInsns is the set of instructions a jump or a catch handler enters.
func enteredInsns(cd *rawCode) map[int32]bool {
	entered := make(map[int32]bool)
	for _, d := range cd.insns {
		switch d.op {
		case OpJMP, OpJMPUW, OpJMPIF, OpJMPNOT, OpJMPNIL:
			entered[d.x] = true
		}
	}
	for _, h := range cd.sc.catch {
		entered[int32(h.Target)] = true
	}
	return entered
}

// fuseCompareJumps rewrites "compare R[a]; JMPIF/JMPNOT R[a]" into one
// decoded instruction, unless something jumps to the JMPIF/JMPNOT itself
// (a jump target or a catch handler target): that entry would skip the
// fused comparison.
func fuseCompareJumps(cd *rawCode) {
	entered := enteredInsns(cd)
	for i := 0; i+1 < len(cd.insns); i++ {
		d, j := &cd.insns[i], &cd.insns[i+1]
		switch d.op {
		case OpEQ, OpLT, OpLE, OpGT, OpGE:
		default:
			continue
		}
		if j.a != d.a || entered[int32(i+1)] || !fitsStandard(d) || !fitsJump(j) ||
			d.a >= 2048 || d.x < 0 || d.x >= 0x10000 || j.x < 0 || j.x >= (1<<25) {
			continue
		}
		switch j.op {
		case OpJMPIF:
			d.c, d.op = uint16(d.op), opCmpJmpIf
		case OpJMPNOT:
			d.c, d.op = uint16(d.op), opCmpJmpNot
		}
	}
	// a local compared with a literal: MOVE; LOADI; compare+jump
	for i := 0; i+3 < len(cd.insns); i++ {
		mv, li, cj, jmp := &cd.insns[i], &cd.insns[i+1], &cd.insns[i+2], &cd.insns[i+3]
		if mv.op != OpMOVE || !fitsStandard(mv) || li.ext != 0 || li.a >= 0x8000 ||
			(cj.op != opCmpJmpIf && cj.op != opCmpJmpNot) || !fitsStandard(cj) || !fitsJump(jmp) ||
			cj.a != mv.a || li.a != mv.a+1 ||
			mv.a >= 2048 || mv.b >= 2048 || jmp.x < 0 || jmp.x >= (1<<17) ||
			entered[int32(i+1)] || entered[int32(i+2)] || entered[int32(i+3)] {
			continue
		}
		imm, ok := loadiValue(li)
		if !ok || imm < -2048 || imm > 2047 {
			continue
		}
		li.x = imm
		mv.op = opMoveCmpImm
	}
	// two locals compared: MOVE; MOVE; compare+jump
	for i := 0; i+3 < len(cd.insns); i++ {
		m1, m2, cj, jmp := &cd.insns[i], &cd.insns[i+1], &cd.insns[i+2], &cd.insns[i+3]
		if m1.op == OpMOVE && m2.op == OpMOVE && fitsStandard(m1) && fitsStandard(m2) &&
			(cj.op == opCmpJmpIf || cj.op == opCmpJmpNot) && fitsStandard(cj) && fitsJump(jmp) &&
			m2.a == m1.a+1 && cj.a == m1.a &&
			m1.a < 2048 && m1.b < 2048 && m2.b < 2048 && jmp.x >= 0 && jmp.x < (1<<18) &&
			!entered[int32(i+1)] && !entered[int32(i+2)] && !entered[int32(i+3)] {
			m1.op = opMoveCmpReg
		}
	}
	// pairs
	for i := 0; i+1 < len(cd.insns); i++ {
		d, j := &cd.insns[i], &cd.insns[i+1]
		if d.ext != 0 || j.ext != 0 || entered[int32(i+1)] {
			continue
		}
		switch {
		case d.op == OpMOVE && (j.op == OpADDI || j.op == OpSUBI) && j.a == d.a &&
			fitsStandard(d) && fitsStandard(j) && d.a < 2048 && d.b < 2048 && j.b < 256:
			d.op = opMoveAddImm
		case d.op == OpMOVE && (j.op == OpADD || j.op == OpSUB) && d.a == j.a+1 &&
			fitsStandard(d) && fitsStandard(j) && d.a > 0 && d.a < 2048 && d.b < 2048:
			d.op = opMoveArith
		case d.op == OpADDILV && j.op == OpJMP && fitsStandard(d) && fitsJump(j) && d.a < 2048 && d.c < 256:
			d.op = opAddILvJmp
		case d.op == OpSUBILV && j.op == OpJMP && fitsStandard(d) && fitsJump(j) && d.a < 2048 && d.c < 256:
			d.op = opSubILvJmp
		}
	}
}

// loadiValue is the Integer an OP_LOADI* instruction loads.
func loadiValue(d *wideInsn) (int32, bool) {
	switch d.op {
	case OpLOADI__1, OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7:
		return int32(d.op) - int32(OpLOADI_0), true
	case OpLOADI8:
		return int32(d.b), true
	case OpLOADINEG:
		return -int32(d.b), true
	case OpLOADI16:
		return int32(int16(d.b)), true
	case OpLOADI32:
		return int32(uint32(d.b)<<16 | uint32(d.c)), true
	}
	return 0, false
}

// beginsEnsure reports whether an ensure's range of ir begins at offset pc.
func beginsEnsure(ir *Irep, pc int) bool {
	for i := range ir.Catch {
		if h := &ir.Catch[i]; h.Type == CatchEnsure && int(h.Begin) == pc {
			return true
		}
	}
	return false
}

// indexAt is the instruction index of byte offset b: the instruction
// starting there, or the first one after it (len(insns) at the end).
func (cd *code) indexAt(b int) int {
	return sort.Search(len(cd.sc.addr)-1, func(i int) bool { return int(cd.sc.addr[i]) >= b })
}

// byteAddr is the byte offset of instruction i, for line lookup.
func (cd *code) byteAddr(i int) int {
	if i < 0 {
		return 0
	}
	if i >= len(cd.sc.addr) {
		return int(cd.sc.addr[len(cd.sc.addr)-1])
	}
	return int(cd.sc.addr[i])
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// constCache is a GETCONST instruction's cache (mruby's MRB_CONST_CACHE):
// the value found at constSerial under the innermost scope proc. The same
// bytecode can run under different scopes (a def inside class_eval), and a
// proc's scope chain never changes, so (serial, scope) decides the answer.
type constCache struct {
	serial uint32
	scope  *RProc
	val    Value
}

// scopeProc is the innermost scope proc of the frame (the start of its
// lexical constant lookup, as in vmConstGet), or nil. The copy of a block
// that instance_exec runs is not one: it is reused for other blocks, so a
// constant cache must not know it by its address.
func scopeProc(ci *CallInfo) *RProc {
	for p := ci.proc; p != nil; p = p.upper {
		if p.isScope() && p.flags&procEvalTarget == 0 {
			return p
		}
	}
	return nil
}

// blockParamSafe reports whether the &blk parameter of irep ir only hands
// its block on, so that the block stays lazy (proc.go escapeProc). The
// parameter's local L (`MOVE L, <block register>` after OP_ENTER) may be
// read only by a `MOVE X, L` (in a closure: `GETUPVAR X, L`) that is
// immediately followed by
//   - a send or super with X as its block slot (`m(&blk)`),
//   - a JMPIF/JMPNOT/JMPNIL on X (`if blk`),
//   - or argument setup into registers above X and then `SEND X :call`
//     (`blk.call(...)`).
//
// Anything else that names L, a closure writing L (SETUPVAR) or reading it
// otherwise, or an eval-like send makes it unsafe. (A closure that escapes
// takes the block along: escapeEnv walks the method's env, L included.)
// Decided once per irep, on the raw bytecode (fusion may hide a MOVE).
func (mrb *MrbState) blockParamSafe(ir *Irep) bool {
	cd := ir.decoded(mrb)
	if cd.blkParam == 0 {
		cd.blkParam = -1
		if blockParamOnlyHandedOn(ir, mrb.Intern("call"), mrb.Name, false) {
			cd.blkParam = 1
		}
	}
	return cd.blkParam > 0
}

// AotBlockParamForwardOnly applies the VM analysis at compile time. Compiled
// frames also reject reflective sends and calls on the Proc itself, since
// they can expose a block through a redefined method.
func AotBlockParamForwardOnly(ir *Irep, name func(MrbSym) string) bool {
	return blockParamOnlyHandedOn(ir, 0, name, true)
}

func blockParamOnlyHandedOn(ir *Irep, call MrbSym, name func(MrbSym) string, compiled bool) bool {
	ins, ok := rawInsns(ir)
	if !ok || len(ins) == 0 || ins[0].Op != OpENTER {
		return false
	}
	asp := MrbAspec(ins[0].A)
	if asp&1 == 0 {
		return false
	}
	kd := 0
	if asp.key() > 0 || asp.kdict() != 0 {
		kd = 1
	}
	bidx := 1 + asp.req() + asp.opt() + asp.rest() + asp.post() + kd
	local, li := -1, -1
	for i, in := range ins {
		if in.Op == OpMOVE && int(in.B) == bidx {
			local, li = int(in.A), i
			break
		}
	}
	if local < 0 {
		return false
	}
	L := uint32(local)
	for i, in := range ins {
		if i == li {
			continue
		}
		if reflectiveBlockSend(ir, in, name, compiled) {
			return false
		}
		if in.A == L && opARegister(in.Op) {
			return false
		}
		if int(in.B) == local && readsRegB(in.Op) {
			if in.Op != OpMOVE || !blockHandedOn(ir, ins, i, call) {
				return false
			}
		}
	}
	return closuresLeaveLocal(ir.Reps, uint16(local), 0, call, name, compiled)
}

// blockHandedOn checks the use of `MOVE X, L` or `GETUPVAR X, L` at ins[i]
// (blockParamSafe).
func blockHandedOn(ir *Irep, ins []Insn, i int, call MrbSym) bool {
	x := ins[i].A
	if i+1 >= len(ins) {
		return false
	}
	switch j := ins[i+1]; j.Op {
	case OpSENDB, OpSSENDB:
		return blockReg(int(j.A), j.C) == int(x)
	case OpSUPER:
		return blockReg(int(j.A), j.B) == int(x)
	case OpJMPIF, OpJMPNOT, OpJMPNIL:
		// a test of x: the Proc goes on with the jump of JMPIF (truthy) or
		// the fallthrough of JMPNOT/JMPNIL, where x must be overwritten
		// before it is read (`b || d` returns it: not handed on)
		if j.A != x {
			return false
		}
		next := j.Next
		if j.Op == OpJMPIF {
			next = j.Next + int(int16(j.B))
		}
		return regOverwrittenAt(ins, next, x)
	}
	// x.call(args): the arguments go to registers above x
	for k := i + 1; k < len(ins) && k <= i+32; k++ {
		in := ins[k]
		if (in.Op == OpSEND || in.Op == OpSEND0) && in.A == x {
			return int(in.B) < len(ir.Syms) && ir.Syms[in.B] == call
		}
		if in.A <= x || readsRegB(in.Op) && uint32(in.B) == x || isControlOp(in.Op) {
			return false
		}
	}
	return false
}

// regOverwrittenAt reports whether the code at offset addr writes register
// x before it can read it, following JMPs (a few steps; conservative).
func regOverwrittenAt(ins []Insn, addr int, x uint32) bool {
	k := 0
	for steps := 0; steps < 8; steps++ {
		for k = 0; k < len(ins) && ins[k].Addr < addr; k++ {
		}
		if k == len(ins) {
			return false
		}
		in := ins[k]
		switch in.Op {
		case OpJMP:
			addr = in.Next + int(int16(in.A))
			continue
		case OpMOVE:
			if in.A == x {
				return uint32(in.B) != x
			}
		case OpLOADI__1, OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5,
			OpLOADI_6, OpLOADI_7, OpLOADI8, OpLOADI16, OpLOADI32, OpLOADINEG, OpLOADL,
			OpLOADSYM, OpLOADNIL, OpLOADSELF, OpLOADTRUE, OpLOADFALSE, OpGETGV, OpGETSV,
			OpGETIV, OpGETCV, OpGETCONST, OpGETUPVAR, OpSTRING, OpLAMBDA, OpBLOCK, OpMETHOD:
			if in.A == x {
				return true
			}
		}
		if in.A <= x || readsRegB(in.Op) && uint32(in.B) == x || isControlOp(in.Op) {
			return false
		}
		addr = in.Next
	}
	return false
}

// closuresLeaveLocal reports whether the closures in reps (depth levels
// below the method) only hand the method's local L on (blockHandedOn).
func closuresLeaveLocal(reps []*Irep, local uint16, depth uint16, call MrbSym, name func(MrbSym) string, compiled bool) bool {
	for _, r := range reps {
		ins, ok := rawInsns(r)
		if !ok {
			return false
		}
		for i, in := range ins {
			if in.Op == OpSETUPVAR && in.B == local && in.C == depth {
				return false
			}
			if in.Op == OpGETUPVAR && in.B == local && in.C == depth && !blockHandedOn(r, ins, i, call) {
				return false
			}
			if reflectiveBlockSend(r, in, name, compiled) {
				return false
			}
		}
		if !closuresLeaveLocal(r.Reps, local, depth+1, call, name, compiled) {
			return false
		}
	}
	return true
}

// reflectiveBlockSend reports a send that may read the caller's locals.
func reflectiveBlockSend(ir *Irep, in Insn, name func(MrbSym) string, compiled bool) bool {
	switch in.Op {
	case OpSEND, OpSEND0, OpSSEND, OpSSEND0, OpSENDB, OpSSENDB:
	default:
		return false
	}
	if int(in.B) >= len(ir.Syms) {
		return true
	}
	method := name(ir.Syms[in.B])
	if compiled {
		switch method {
		case "send", "__send__", "public_send", "method", "public_method":
			return true
		}
	}
	return evalLikeName(method)
}

// evalLikeName reports a method that may read its caller's locals. One
// reached through send needs no check here: eval escapes the caller's env
// and its blocks itself (evalFromRubyCaller).
func evalLikeName(name string) bool {
	switch name {
	case "eval", "instance_eval", "class_eval", "module_eval", "binding",
		"local_variable_get", "local_variable_set", "local_variables":
		return true
	}
	return false
}

// readsRegB reports opcodes whose b operand is a register they read.
// opARegister reports whether op's operand a names a register (a JMP's or
// ENTER's is an offset or an aspec, which can equal the block's register).
func opARegister(op Opcode) bool {
	switch OpTable[op].Format {
	case FmtZ, FmtS, FmtW:
		return false
	}
	return true
}

func readsRegB(op Opcode) bool {
	switch op {
	case OpMOVE, OpARRAY2, OpAREF, OpRESCUE:
		return true
	}
	return false
}

// isControlOp reports jumps and frame exits.
func isControlOp(op Opcode) bool {
	switch op {
	case OpJMP, OpJMPIF, OpJMPNOT, OpJMPNIL, OpJMPUW, OpRETURN, OpRETURN_BLK, OpBREAK, OpRAISEIF:
		return true
	}
	return false
}

// rawInsns decodes ir's bytecode without NOPs; false on an extension or
// invalid opcode.
func rawInsns(ir *Irep) ([]Insn, bool) {
	var ins []Insn
	for pc := 0; pc < len(ir.Iseq); {
		in := Decode(ir.Iseq, pc)
		if in.Invalid || in.Op >= NumOpcodes {
			return nil, false
		}
		if in.Op != OpNOP {
			ins = append(ins, in)
		}
		pc = in.Next
	}
	return ins, true
}
