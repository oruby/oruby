//go:build pure_opstat

// Per-opcode execution counter for finding a program's instruction mix
// (build with -tags pure_opstat; without it opstat_off.go compiles the
// counting out).
// Port of: (none; oruby profiling aid)

package pure

import (
	"fmt"
	"io"
	"sort"
)

const opStatEnabled = true

// opStatCounts counts executed instructions by opcode, fused ones included.
// Only the interpreter owner increments it.
var opStatCounts [512]uint64

// OpStatReset clears the instruction counts.
func OpStatReset() { opStatCounts = [512]uint64{}; opStatPaths = [pathCount]uint64{} }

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
