//go:build !pure_callprof

// Send counter stubs: see callprof_on.go.
// Port of: (none; oruby profiling aid)

package pure

import "io"

const callProfEnabled = false

func (mrb *MrbState) callProfCount(cls *RClass, mid MrbSym) {}

func (mrb *MrbState) callProfMissing(cls *RClass, mid MrbSym) {}

const (
	callProfKw      uint8 = 1
	callProfOptHash uint8 = 2
	callProfKwRest  uint8 = 4
)

func (mrb *MrbState) callProfVMKw(cls *RClass, mid MrbSym) {}

func (mrb *MrbState) callProfShape(cls *RClass, mid MrbSym, tag uint8) {}

func (mrb *MrbState) callProfArgs(recv Value, mid MrbSym, args []Value, kw bool) {}

func callProfEnvPop(e *REnv) {}

func callProfNote(name string) {}

func callProfCaller() string { return "" }

// CallProfileReset clears the send counts (no-op without -tags pure_callprof).
func CallProfileReset() {}

// CallProfileDump writes the top sends (no-op without -tags pure_callprof).
func CallProfileDump(w io.Writer, top int, div uint64) {}

// CallProfileNotesDump writes the event notes (no-op without -tags pure_callprof).
func CallProfileNotesDump(w io.Writer, div uint64) {}
