//go:build !pure_callprof

// Send counter stubs: see callprof_on.go.
// Port of: (none; oruby profiling aid)

package pure

import "io"

const callProfEnabled = false

func (mrb *MrbState) callProfCount(cls *RClass, mid MrbSym) {}

func (mrb *MrbState) callProfMissing(cls *RClass, mid MrbSym) {}

func callProfEnvPop(e *REnv) {}

func callProfNote(name string) {}

// CallProfileReset clears the send counts (no-op without -tags pure_callprof).
func CallProfileReset() {}

// CallProfileDump writes the top sends (no-op without -tags pure_callprof).
func CallProfileDump(w io.Writer, top int, div uint64) {}

// CallProfileNotesDump writes the event notes (no-op without -tags pure_callprof).
func CallProfileNotesDump(w io.Writer, div uint64) {}
