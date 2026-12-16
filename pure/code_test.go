package pure

import (
	"testing"
	"unsafe"
)

func TestPackedDinsnLayout(t *testing.T) {
	if got := unsafe.Sizeof(dinsn(0)); got != 8 {
		t.Fatalf("sizeof(dinsn) = %d, want 8", got)
	}
	if numDecodedOps > 512 {
		t.Fatalf("numDecodedOps = %d exceeds 9-bit opcode field (512)", numDecodedOps)
	}

	d := packInsn(opSplatSend, 32767, 65535, 255, 65535)
	if d.op() != opSplatSend || d.a() != 32767 || d.b() != 65535 || d.c() != 255 || d.x() != 65535 {
		t.Fatalf("packInsn roundtrip failed: op=%v a=%d b=%d c=%d x=%d", d.op(), d.a(), d.b(), d.c(), d.x())
	}

	j := packJump(OpJMPIF, 123, -42)
	if j.op() != OpJMPIF || j.a() != 123 || j.jmpTarget() != -42 {
		t.Fatalf("packJump roundtrip failed: op=%v a=%d tgt=%d", j.op(), j.a(), j.jmpTarget())
	}

	e := packEnter(0xabcdef)
	if e.op() != OpENTER || uint32(e.aspec()) != 0xabcdef {
		t.Fatalf("packEnter roundtrip failed: op=%v aspec=%#x", e.op(), uint32(e.aspec()))
	}

	l := packLoadI32(17, -123456789)
	if l.op() != OpLOADI32 || l.a() != 17 || l.imm32() != -123456789 {
		t.Fatalf("packLoadI32 roundtrip failed: op=%v a=%d imm=%d", l.op(), l.a(), l.imm32())
	}
}

func TestPackedDinsnWideAndMoveCmpImm32(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	// Fused opMoveCmpImm with OpLOADI32 (imm = 100_000, outside int16).
	ir := &Irep{
		Nlocals: 2,
		Nregs:   5,
		Iseq: []byte{
			byte(OpLOADI32), 1, 0, 1, 0x86, 0xa0, // R1 = 100000
			byte(OpMOVE), 2, 1,
			byte(OpLOADI32), 3, 0, 1, 0x86, 0xa1, // R3 = 100001
			byte(OpLT), 2,
			byte(OpJMPNOT), 2, 0, 3,
			byte(OpRETTRUE),
			byte(OpRETFALSE),
		},
	}
	cd := ir.decoded(mrb)
	if len(cd.sc.wide) != 0 {
		t.Fatalf("unexpected wide overflow: %d", len(cd.sc.wide))
	}
	// imm = 100001 is outside int12, so opMoveCmpImm stays unfused, while opCmpJmpNot is fused
	if cd.insns[3].op() != opCmpJmpNot {
		t.Fatalf("expected opCmpJmpNot, got %v", cd.insns[3].op())
	}
	v, err := mrb.RunIrep(ir)
	if err != nil || !v.IsTrue() {
		t.Fatalf("RunIrep = %v, %v; want true", v, err)
	}

	// Single-word packed opMoveCmpImm with imm = 42
	irSmall := &Irep{
		Nlocals: 2,
		Nregs:   5,
		Iseq: []byte{
			byte(OpLOADI8), 1, 10,
			byte(OpMOVE), 2, 1,
			byte(OpLOADI8), 3, 42,
			byte(OpLT), 2,
			byte(OpJMPNOT), 2, 0, 3,
			byte(OpRETTRUE),
			byte(OpRETFALSE),
		},
	}
	cdSmall := irSmall.decoded(mrb)
	if cdSmall.insns[1].op() != opMoveCmpImm {
		t.Fatalf("expected opMoveCmpImm, got %v", cdSmall.insns[1].op())
	}
	if got := cdSmall.insns[1].mciImm(); got != 42 {
		t.Fatalf("mciImm = %d, want 42", got)
	}
	vs, err := mrb.RunIrep(irSmall)
	if err != nil || !vs.IsTrue() {
		t.Fatalf("RunIrep small = %v, %v; want true", vs, err)
	}

	// Extension opcode with OP_EXT1 prefix forces opWide and still executes.
	const opExtHook = Opcode(205)
	mrb.RegisterOpcode(opExtHook, "EXTHOOK", FmtB, func(mrb *MrbState, ci *CallInfo, regs []Value, in Insn) error {
		if in.Ext != 1 {
			t.Fatalf("in.Ext = %d, want 1", in.Ext)
		}
		regs[in.A] = IntValue(int64(in.A) + 10)
		return nil
	})
	irWide := &Irep{
		Nlocals: 1,
		Nregs:   4,
		Iseq: []byte{
			byte(OpEXT1),
			byte(opExtHook), 0, 2, // A=2 with EXT1
			byte(OpRETURN), 2,
		},
	}
	cdWide := irWide.decoded(mrb)
	if cdWide.insns[0].op() != opWide || len(cdWide.sc.wide) != 1 {
		t.Fatalf("expected opWide for EXT1 instruction, got op=%v wide=%d", cdWide.insns[0].op(), len(cdWide.sc.wide))
	}
	vw, err := mrb.RunIrep(irWide)
	if err != nil || vw.Int() != 12 {
		t.Fatalf("RunIrep wide = %v, %v; want 12", vw, err)
	}
}
