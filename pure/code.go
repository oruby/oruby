// Decoded instructions: an irep's iseq decoded once, the first time it runs.
// Port of: no mruby counterpart (vm.c decodes operands on every dispatch,
// opcode.h FETCH_*); the loaded bytecode itself is unchanged.

package pure

import "sort"

// code is an irep's instruction sequence decoded for the interpreter. The
// frame's pc (CallInfo.pc) indexes insns. Everything the bytecode states in
// byte offsets is converted here: jump targets, catch handler ranges, and
// the optional-argument skip of OP_ENTER. Line numbers and extension hooks
// read byte offsets back from addr.
type code struct {
	insns  []dinsn
	addr   []uint32       // byte offset of each instruction, then len(Iseq)
	catch  []CatchHandler // the irep's handlers, in instruction indexes
	sites  []callCache    // call-site caches; dinsn.x of a send indexes them
	ivc    []ivCache      // GETIV/SETIV caches; dinsn.x of those indexes them
	constc []constCache   // GETCONST caches; dinsn.x of those indexes them
	err    string         // why decoding stopped early (an opInvalid insn follows)
}

// dinsn is one decoded instruction (16 bytes).
type dinsn struct {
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
	numDecodedOps
)

// decoded returns the irep's decoded code, decoding it on first use.
func (ir *Irep) decoded(mrb *MrbState) *code {
	if ir.code == nil {
		ir.code = decodeIrep(mrb, ir)
	}
	return ir.code
}

func decodeIrep(mrb *MrbState, ir *Irep) *code {
	cd := &code{}
	iseq := ir.Iseq
	for pc := 0; pc < len(iseq); {
		in := Decode(iseq, pc)
		if in.Op >= NumOpcodes {
			// an extension opcode: its operand format comes from the hook
			if x, ok := mrb.opHooks[in.Op]; ok {
				a, b, c, next := fetch(iseq, in.Addr+1+boolInt(in.Ext != 0), x.fmt, in.Ext)
				in.A, in.B, in.C, in.Next, in.Invalid = a, b, c, next, next < 0
			}
		}
		if in.Op == OpNOP {
			// dropped: a jump or handler naming its offset lands on the next
			// instruction (indexAt), which is where a NOP would have led
			pc = in.Next
			continue
		}
		cd.addr = append(cd.addr, uint32(pc))
		if in.Invalid {
			cd.err = "invalid or truncated instruction " + in.Op.String()
			if in.Op >= NumOpcodes {
				cd.err = "unknown opcode " + in.Op.String()
			}
			cd.insns = append(cd.insns, dinsn{op: opInvalid})
			break
		}
		d := dinsn{a: in.A, b: in.B, c: in.C, op: in.Op, ext: in.Ext, x: -1}
		// a jump's offset is relative to the byte after the jump itself
		// (not to the next decoded instruction: NOPs are dropped). Keep
		// the target's byte offset here; it becomes an index below.
		switch in.Op {
		case OpJMP, OpJMPUW:
			d.x = int32(in.Next + int(int16(in.A)))
		case OpJMPIF, OpJMPNOT, OpJMPNIL:
			d.x = int32(in.Next + int(int16(in.B)))
		}
		if isSendOp(in.Op) {
			d.x = int32(len(cd.sites))
			cd.sites = append(cd.sites, callCache{})
		} else if in.Op == OpGETIV || in.Op == OpSETIV {
			d.x = int32(len(cd.ivc))
			cd.ivc = append(cd.ivc, ivCache{})
		} else if in.Op == OpGETCONST {
			d.x = int32(len(cd.constc))
			cd.constc = append(cd.constc, constCache{})
		}
		cd.insns = append(cd.insns, d)
		pc = in.Next
	}
	cd.addr = append(cd.addr, uint32(len(iseq)))

	// jump targets: byte offset -> instruction index
	for i := range cd.insns {
		switch d := &cd.insns[i]; d.op {
		case OpJMP, OpJMPUW, OpJMPIF, OpJMPNOT, OpJMPNIL:
			d.x = int32(cd.indexAt(int(d.x)))
		}
	}
	if len(ir.Catch) > 0 {
		cd.catch = make([]CatchHandler, len(ir.Catch))
		for i, h := range ir.Catch {
			cd.catch[i] = CatchHandler{
				Type:   h.Type,
				Begin:  uint32(cd.indexAt(int(h.Begin))),
				End:    uint32(cd.indexAt(int(h.End))),
				Target: uint32(cd.indexAt(int(h.Target))),
			}
		}
	}
	fuseCompareJumps(cd)
	return cd
}

// fuseCompareJumps rewrites "compare R[a]; JMPIF/JMPNOT R[a]" into one
// decoded instruction, unless something jumps to the JMPIF/JMPNOT itself
// (a jump target or a catch handler target): that entry would skip the
// fused comparison.
func fuseCompareJumps(cd *code) {
	entered := make(map[int32]bool)
	for _, d := range cd.insns {
		switch d.op {
		case OpJMP, OpJMPUW, OpJMPIF, OpJMPNOT, OpJMPNIL:
			entered[d.x] = true
		}
	}
	for _, h := range cd.catch {
		entered[int32(h.Target)] = true
	}
	for i := 0; i+1 < len(cd.insns); i++ {
		d, j := &cd.insns[i], &cd.insns[i+1]
		switch d.op {
		case OpEQ, OpLT, OpLE, OpGT, OpGE:
		default:
			continue
		}
		if j.a != d.a || entered[int32(i+1)] || d.ext != 0 || j.ext != 0 {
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
		mv, li, cj := &cd.insns[i], &cd.insns[i+1], &cd.insns[i+2]
		if mv.op != OpMOVE || mv.ext != 0 || li.ext != 0 ||
			(cj.op != opCmpJmpIf && cj.op != opCmpJmpNot) ||
			cj.a != mv.a || li.a != mv.a+1 ||
			entered[int32(i+1)] || entered[int32(i+2)] || entered[int32(i+3)] {
			continue
		}
		imm, ok := loadiValue(li)
		if !ok {
			continue
		}
		li.x = imm
		mv.op = opMoveCmpImm
	}
	// two locals compared: MOVE; MOVE; compare+jump
	for i := 0; i+3 < len(cd.insns); i++ {
		m1, m2, cj := &cd.insns[i], &cd.insns[i+1], &cd.insns[i+2]
		if m1.op == OpMOVE && m2.op == OpMOVE && m1.ext == 0 && m2.ext == 0 &&
			(cj.op == opCmpJmpIf || cj.op == opCmpJmpNot) &&
			m2.a == m1.a+1 && cj.a == m1.a &&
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
		case d.op == OpMOVE && (j.op == OpADDI || j.op == OpSUBI) && j.a == d.a:
			d.op = opMoveAddImm
		case d.op == OpMOVE && (j.op == OpADD || j.op == OpSUB) && d.a == j.a+1:
			d.op = opMoveArith
		case d.op == OpADDILV && j.op == OpJMP:
			d.op = opAddILvJmp
		case d.op == OpSUBILV && j.op == OpJMP:
			d.op = opSubILvJmp
		}
	}
}

// loadiValue is the Integer an OP_LOADI* instruction loads.
func loadiValue(d *dinsn) (int32, bool) {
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

// indexAt is the instruction index of byte offset b: the instruction
// starting there, or the first one after it (len(insns) at the end).
func (cd *code) indexAt(b int) int {
	return sort.Search(len(cd.addr)-1, func(i int) bool { return int(cd.addr[i]) >= b })
}

// byteAddr is the byte offset of instruction i, for line lookup.
func (cd *code) byteAddr(i int) int {
	if i < 0 {
		return 0
	}
	if i >= len(cd.addr) {
		return int(cd.addr[len(cd.addr)-1])
	}
	return int(cd.addr[i])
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
// lexical constant lookup), or nil.
func scopeProc(ci *CallInfo) *RProc {
	for p := ci.proc; p != nil; p = p.upper {
		if p.isScope() {
			return p
		}
	}
	return nil
}
