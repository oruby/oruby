// Disassembler.
// Port of: src/codedump.c

package pure

import (
	"fmt"
	"io"
	"strings"
)

// CodeDump writes a listing of ir and its children in the spirit of
// `mrbc -v` (codedump.c): one line per instruction with its operands.
func CodeDump(w io.Writer, syms Interner, ir *Irep) {
	codeDump(w, syms, ir, "irep")
}

func codeDump(w io.Writer, syms Interner, ir *Irep, name string) {
	fmt.Fprintf(w, "%s %p nregs=%d nlocals=%d pools=%d syms=%d reps=%d ilen=%d\n",
		name, ir, ir.Nregs, ir.Nlocals, len(ir.Pool), len(ir.Syms), len(ir.Reps), len(ir.Iseq))
	if len(ir.Lv) > 0 {
		fmt.Fprintln(w, "local variable names:")
		for i, s := range ir.Lv {
			if s != 0 {
				fmt.Fprintf(w, "  R%d:%s\n", i+1, syms.Name(s))
			}
		}
	}
	for _, c := range ir.Catch {
		t := "rescue"
		if c.Type == CatchEnsure {
			t = "ensure"
		}
		fmt.Fprintf(w, "catch type: %-8s begin: %04d end: %04d target: %04d\n", t, c.Begin, c.End, c.Target)
	}
	for pc := 0; pc < len(ir.Iseq); {
		in := Decode(ir.Iseq, pc)
		line := ir.Line(in.Addr)
		if line >= 0 {
			fmt.Fprintf(w, "%5d ", line)
		} else {
			fmt.Fprint(w, "      ")
		}
		fmt.Fprintf(w, "%03d %s\n", in.Addr, FormatInsn(syms, ir, in))
		if in.Invalid {
			break
		}
		pc = in.Next
	}
	fmt.Fprintln(w)
	for _, c := range ir.Reps {
		codeDump(w, syms, c, "irep")
	}
}

// FormatInsn renders one decoded instruction with symbolic operands.
func FormatInsn(syms Interner, ir *Irep, in Insn) string {
	if in.Invalid {
		return fmt.Sprintf("<invalid %s>", in.Op)
	}
	sym := func(i uint16) string {
		if int(i) < len(ir.Syms) {
			return ":" + syms.Name(ir.Syms[i])
		}
		return fmt.Sprintf(":<sym %d>", i)
	}
	pool := func(i uint16) string {
		if int(i) >= len(ir.Pool) {
			return fmt.Sprintf("L[%d]", i)
		}
		p := ir.Pool[i]
		switch p.Type {
		case PoolStr, PoolSStr:
			return fmt.Sprintf("L[%d]\t; %q", i, p.Str)
		case PoolFloat:
			return fmt.Sprintf("L[%d]\t; %f", i, p.Float)
		case PoolBigint:
			return fmt.Sprintf("L[%d]\t; %s", i, p.BigInt())
		default:
			return fmt.Sprintf("L[%d]\t; %d", i, p.Int)
		}
	}
	var sb strings.Builder
	name := in.Op.String()
	sb.WriteString(name)
	sb.WriteString(strings.Repeat(" ", max(1, 10-len(name))))
	a, b, c := in.A, in.B, in.C
	switch in.Op {
	case OpMOVE:
		fmt.Fprintf(&sb, "R%d\tR%d", a, b)
	case OpLOADL:
		fmt.Fprintf(&sb, "R%d\t%s", a, pool(b))
	case OpLOADI8:
		fmt.Fprintf(&sb, "R%d\t%d", a, b)
	case OpLOADINEG:
		fmt.Fprintf(&sb, "R%d\t-%d", a, b)
	case OpLOADI16:
		fmt.Fprintf(&sb, "R%d\t%d", a, int16(b))
	case OpLOADI32:
		fmt.Fprintf(&sb, "R%d\t%d", a, int32(uint32(b)<<16|uint32(c)))
	case OpLOADI__1, OpLOADI_0, OpLOADI_1, OpLOADI_2, OpLOADI_3, OpLOADI_4, OpLOADI_5, OpLOADI_6, OpLOADI_7:
		fmt.Fprintf(&sb, "R%d\t(%d)", a, int(in.Op)-int(OpLOADI_0))
	case OpLOADSYM, OpGETGV, OpGETSV, OpGETIV, OpGETCV, OpGETCONST, OpKEY_P, OpKARG:
		fmt.Fprintf(&sb, "R%d\t%s", a, sym(b))
	case OpSETGV, OpSETSV, OpSETIV, OpSETCV, OpSETCONST:
		fmt.Fprintf(&sb, "%s\tR%d", sym(b), a)
	case OpGETMCNST:
		fmt.Fprintf(&sb, "R%d\t(R%d)::%s", a, a, sym(b)[1:])
	case OpSETMCNST:
		fmt.Fprintf(&sb, "(R%d)::%s\tR%d", a+1, sym(b)[1:], a)
	case OpGETUPVAR, OpSETUPVAR:
		fmt.Fprintf(&sb, "R%d\t%d\t%d", a, b, c)
	case OpJMP, OpJMPUW:
		fmt.Fprintf(&sb, "%03d", in.Next+int(int16(a)))
	case OpJMPIF, OpJMPNOT, OpJMPNIL:
		fmt.Fprintf(&sb, "R%d\t%03d", a, in.Next+int(int16(b)))
	case OpSSEND, OpSEND, OpSSENDB, OpSENDB:
		n, k := c&0xf, c>>4
		fmt.Fprintf(&sb, "R%d\t%s\tn=", a, sym(b))
		if n == 15 {
			sb.WriteString("*")
		} else {
			fmt.Fprintf(&sb, "%d", n)
		}
		if k == 15 {
			sb.WriteString("|k=**")
		} else if k > 0 {
			fmt.Fprintf(&sb, "|k=%d", k)
		}
	case OpSSEND0, OpSEND0:
		fmt.Fprintf(&sb, "R%d\t%s", a, sym(b))
	case OpENTER:
		fmt.Fprintf(&sb, "%d:%d:%d:%d:%d:%d:%d:%d (0x%x)",
			(a>>18)&0x1f, (a>>13)&0x1f, (a>>12)&1, (a>>7)&0x1f, (a>>2)&0x1f, (a>>1)&1, a&1, (a>>23)&1, a)
	case OpBLKPUSH, OpARGARY:
		fmt.Fprintf(&sb, "R%d\t%d:%d:%d:%d (%d)", a, (b>>11)&0x3f, (b>>10)&1, (b>>5)&0x1f, (b>>4)&1, b&0xf)
	case OpADDI, OpSUBI:
		fmt.Fprintf(&sb, "R%d\t%d", a, b)
	case OpADDILV, OpSUBILV:
		fmt.Fprintf(&sb, "R%d\tR%d\t%d", a, b, c)
	case OpADD, OpSUB, OpMUL, OpDIV, OpEQ, OpLT, OpLE, OpGT, OpGE:
		fmt.Fprintf(&sb, "R%d\t(R%d)", a, a+1)
	case OpARRAY, OpARYPUSH, OpHASH, OpHASHADD, OpBLKCALL, OpSUPER:
		fmt.Fprintf(&sb, "R%d\t%d", a, b)
	case OpARRAY2:
		fmt.Fprintf(&sb, "R%d\tR%d\t%d", a, b, c)
	case OpAREF, OpASET, OpAPOST:
		fmt.Fprintf(&sb, "R%d\tR%d\t%d", a, b, c)
	case OpSTRING, OpSYMBOL:
		fmt.Fprintf(&sb, "R%d\t%s", a, pool(b))
	case OpLAMBDA, OpBLOCK, OpMETHOD, OpEXEC:
		fmt.Fprintf(&sb, "R%d\tI[%d]", a, b)
	case OpCLASS, OpMODULE, OpDEF:
		fmt.Fprintf(&sb, "R%d\t%s", a, sym(b))
	case OpTDEF, OpSDEF:
		fmt.Fprintf(&sb, "R%d\t%s\tI[%d]", a, sym(b), c)
	case OpALIAS:
		fmt.Fprintf(&sb, "%s\t%s", sym(uint16(a)), sym(b))
	case OpUNDEF:
		sb.WriteString(sym(uint16(a)))
	case OpDEBUG:
		fmt.Fprintf(&sb, "%d\t%d\t%d", a, b, c)
	case OpERR:
		sb.WriteString(pool(uint16(a)))
	case OpGETIDX0:
		fmt.Fprintf(&sb, "R%d\tR%d", a, b)
	default:
		switch OpTable[in.Op].Format {
		case FmtB:
			fmt.Fprintf(&sb, "R%d", a)
		case FmtBB:
			fmt.Fprintf(&sb, "R%d\t%d", a, b)
		case FmtBBB:
			fmt.Fprintf(&sb, "R%d\t%d\t%d", a, b, c)
		}
	}
	return strings.TrimRight(sb.String(), " ")
}
