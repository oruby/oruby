//go:build !pure_opstat

// Port of: (none; oruby profiling aid)

package pure

import "io"

const opStatEnabled = false

var opStatCounts [512]uint64

// OpStatReset clears the instruction counts (no-op without -tags pure_opstat).
func OpStatReset() {}

// OpStatDump writes the instruction counts (no-op without -tags pure_opstat).
func OpStatDump(w io.Writer, div uint64) {}

func opStatIrep(p *RProc) {}

func (mrb *MrbState) noteFill(cls *RClass, mid MrbSym, reason uint8) {}
