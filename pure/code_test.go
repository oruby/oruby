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

func TestMethodTableSmallAndPromote(t *testing.T) {
	mt := newMethodTable()
	for i := 1; i <= methodTableSmallMax; i++ {
		mt.set(MrbSym(i), Method{name: MrbSym(i)})
	}
	if mt.m != nil || mt.len() != methodTableSmallMax {
		t.Fatalf("expected small slice of len %d, got m=%v len=%d", methodTableSmallMax, mt.m != nil, mt.len())
	}
	// Update existing in small slice
	mt.set(MrbSym(3), Method{name: MrbSym(300)})
	if m, ok := mt.get(MrbSym(3)); !ok || m.name != MrbSym(300) || mt.len() != methodTableSmallMax {
		t.Fatalf("update in small slice failed: %+v ok=%v len=%d", m, ok, mt.len())
	}
	// Delete from small slice
	mt.del(MrbSym(2))
	if _, ok := mt.get(MrbSym(2)); ok || mt.len() != methodTableSmallMax-1 {
		t.Fatalf("delete from small slice failed: ok=%v len=%d", ok, mt.len())
	}
	// Clone small slice
	cp := mt.clone()
	if cp.m != nil || cp.len() != mt.len() {
		t.Fatalf("clone small slice failed: len=%d", cp.len())
	}
	// Promote to map
	mt.set(MrbSym(20), Method{name: MrbSym(20)})
	mt.set(MrbSym(21), Method{name: MrbSym(21)})
	if mt.m == nil || mt.small != nil || mt.len() != methodTableSmallMax+1 {
		t.Fatalf("promotion failed: m=%v small=%v len=%d", mt.m != nil, mt.small != nil, mt.len())
	}
	if m, ok := mt.get(MrbSym(21)); !ok || m.name != MrbSym(21) {
		t.Fatalf("get after promotion failed: %+v ok=%v", m, ok)
	}
}

func TestPackedDinsnExt2String(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	pool := make([]PoolValue, 301)
	pool[300] = PoolValue{Type: PoolStr, Str: []byte("ext2_ok")}
	ir := &Irep{
		Nlocals: 1,
		Nregs:   3,
		Pool:    pool,
		Iseq: []byte{
			byte(OpEXT2),
			byte(OpSTRING), 1, 0x01, 0x2c, // R1 = Pool[300]
			byte(OpRETURN), 1,
		},
	}
	cd := ir.decoded(mrb)
	if len(cd.sc.wide) != 0 {
		t.Fatalf("expected OpEXT2+OpSTRING to pack without opWide, got wide=%d", len(cd.sc.wide))
	}
	v, err := mrb.RunIrep(ir)
	if err != nil || mrb.String(v) != "ext2_ok" {
		t.Fatalf("RunIrep = %q, %v; want ext2_ok", mrb.String(v), err)
	}
}
