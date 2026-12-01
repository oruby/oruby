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
	insns []dinsn
	addr  []uint32       // byte offset of each instruction, then len(Iseq)
	catch []CatchHandler // the irep's handlers, in instruction indexes
	sites []callCache    // call-site caches; dinsn.x of a send indexes them
	err   string         // why decoding stopped early (an opInvalid insn follows)
}

// dinsn is one decoded instruction (16 bytes).
type dinsn struct {
	a    uint32 // first operand (24 bits for OP_ENTER)
	b, c uint16
	x    int32  // a send's call-site index; a jump's target instruction
	op   Opcode // the opcode, or an extension byte
	ext  uint8  // the OP_EXTn prefix it had (for extension hooks), or extInvalid
}

const extInvalid = 0xff // marks an instruction that could not be decoded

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
		cd.addr = append(cd.addr, uint32(pc))
		if in.Invalid {
			cd.err = "invalid or truncated instruction " + in.Op.String()
			if in.Op >= NumOpcodes {
				cd.err = "unknown opcode " + in.Op.String()
			}
			cd.insns = append(cd.insns, dinsn{op: in.Op, ext: extInvalid})
			break
		}
		d := dinsn{a: in.A, b: in.B, c: in.C, op: in.Op, ext: in.Ext, x: -1}
		if isSendOp(in.Op) {
			d.x = int32(len(cd.sites))
			cd.sites = append(cd.sites, callCache{})
		}
		cd.insns = append(cd.insns, d)
		pc = in.Next
	}
	cd.addr = append(cd.addr, uint32(len(iseq)))

	// jump offsets are relative to the next instruction's byte offset
	for i := range cd.insns {
		d := &cd.insns[i]
		if d.ext == extInvalid {
			continue
		}
		next := int(cd.addr[i+1])
		switch d.op {
		case OpJMP, OpJMPUW:
			d.x = int32(cd.indexAt(next + int(int16(d.a))))
		case OpJMPIF, OpJMPNOT, OpJMPNIL:
			d.x = int32(cd.indexAt(next + int(int16(d.b))))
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
	return cd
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
