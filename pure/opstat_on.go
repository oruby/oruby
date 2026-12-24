//go:build pure_opstat

// Per-opcode execution counter for finding a program's instruction mix
// (build with -tags pure_opstat; without it opstat_off.go compiles the
// counting out).
// Port of: (none; oruby profiling aid)

package pure

import (
	"fmt"
	"io"
	"os"
	"sort"
)

const opStatEnabled = true

// opStatCounts counts executed instructions by opcode, fused ones included.
// Only the interpreter owner increments it.
var opStatCounts [512]uint64

// OpStatReset clears the instruction counts.
func OpStatReset() {
	opStatCounts = [512]uint64{}
	opStatPaths = [pathCount]uint64{}
	clear(opStatIreps)
}

// opStatIreps counts instructions by the bytecode body they belong to: the
// methods, blocks and templates that run interpreted.
var opStatIreps = map[*Irep]uint64{}

func opStatIrep(p *RProc) {
	if p != nil && p.irep != nil {
		opStatIreps[p.irep]++
	}
}

// opStatDumpIreps writes the 60 bodies that ran most, by first source line.
func opStatDumpIreps(w io.Writer, div uint64) {
	type row struct {
		ir *Irep
		n  uint64
	}
	var rows []row
	for ir, n := range opStatIreps {
		rows = append(rows, row{ir, n})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })
	fmt.Fprintf(w, "bytecode bodies (%d):\n", len(rows))
	for i, r := range rows {
		if i == 60 {
			break
		}
		fmt.Fprintf(w, "%12.1f  %s:%d\n", float64(r.n)/float64(div), r.ir.FirstFilename(), r.ir.Line(0))
	}
}

// OpStatDump writes the executed instructions by opcode, most first, with
// counts divided by div (e.g. the number of requests).
func OpStatDump(w io.Writer, div uint64) {
	if div == 0 {
		div = 1
	}
	type row struct {
		op Opcode
		n  uint64
	}
	var rows []row
	var total uint64
	for op, n := range opStatCounts {
		if n > 0 {
			rows = append(rows, row{Opcode(op), n})
			total += n
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })
	fmt.Fprintf(w, "call paths:\n")
	for i, n := range opStatPaths {
		if n > 0 {
			fmt.Fprintf(w, "%12.1f  %s\n", float64(n)/float64(div), opStatPathNames[i])
		}
	}
	fmt.Fprintf(w, "%12.1f  total\n", float64(total)/float64(div))
	for _, r := range rows {
		fmt.Fprintf(w, "%12.1f  %5.1f%%  %s\n", float64(r.n)/float64(div), 100*float64(r.n)/float64(total), opStatName(r.op))
	}
	opStatDumpIreps(w, div)
}

// opStatName names op, a fused one (code.go) by its constant.
func opStatName(op Opcode) string {
	if op < NumOpcodes {
		return op.String()
	}
	fused := []string{"opInvalid", "opCmpJmpIf", "opCmpJmpNot", "opMoveCmpImm", "opMoveCmpReg",
		"opMoveAddImm", "opMoveArith", "opAddILvJmp", "opSubILvJmp", "opFString", "opMovePair",
		"opMoveSend0", "opDefinedIvar", "opSplatSend", "opArrayHash", "opFwdSend", "opWide"}
	if i := int(op) - int(opInvalid); i >= 0 && i < len(fused) {
		return fused[i]
	}
	return fmt.Sprintf("op_%#x", int(op))
}

// IC fill census (diagnostic): ORUBY_FILLSTAT=<file> rewrites <file> every
// 200000 fills with the fills by receiver class, method and reason.
type fillKey struct {
	cls    *RClass
	mid    MrbSym
	reason uint8
}

var (
	fillCounts = map[fillKey]uint64{}
	fillTotal  uint64
	fillOut    = os.Getenv("ORUBY_FILLSTAT")
)

func (mrb *MrbState) noteFill(cls *RClass, mid MrbSym, reason uint8) {
	if fillOut == "" {
		return
	}
	fillCounts[fillKey{cls, mid, reason}]++
	fillTotal++
	if fillTotal%200000 != 0 {
		return
	}
	name := func(c *RClass) string {
		if c.tt == MrbTTSClass {
			if c.attached.Type() == MrbTTClass || c.attached.Type() == MrbTTModule {
				return "S(" + mrb.ClassName(c.attached.class()) + ")"
			}
			s := c.super
			for s != nil && (s.tt == MrbTTIClass || s.tt == MrbTTSClass) {
				s = s.super
			}
			return "S(#<" + mrb.ClassName(s) + ">)"
		}
		return mrb.ClassName(c)
	}
	type row struct {
		k string
		n uint64
	}
	agg := map[string]uint64{}
	reasons := []string{"cold", "serial", "class", "singleton"}
	for k, n := range fillCounts {
		agg[fmt.Sprintf("%-10s %s#%s", reasons[k.reason], name(k.cls), mrb.SymName(k.mid))] += n
	}
	var rows []row
	for k, n := range agg {
		rows = append(rows, row{k, n})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].n > rows[j].n })
	f, err := os.Create(fillOut)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "fills %d\n", fillTotal)
	for i, r := range rows {
		if i == 300 {
			break
		}
		fmt.Fprintf(f, "%9d  %s\n", r.n, r.k)
	}
}
