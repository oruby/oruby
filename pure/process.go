// The Process module: clocks.
// Port of: mrbgems/mruby-process/src/clock.c (clock_gettime)

package pure

import "time"

// Clock ids (Process::CLOCK_*), as mruby-process numbers them.
const (
	clockRealtime  = 0
	clockMonotonic = 1
)

// processStart is the origin of CLOCK_MONOTONIC: a monotonic reading.
var processStart = time.Now()

func (mrb *MrbState) initProcess() {
	pm := mrb.DefineModule("Process")
	mrb.ConstSet(pm, mrb.Intern("CLOCK_REALTIME"), IntValue(clockRealtime))
	mrb.ConstSet(pm, mrb.Intern("CLOCK_MONOTONIC"), IntValue(clockMonotonic))
	mrb.DefineClassMethodV(pm, "clock_gettime", processClockGettime, ArgsArg(1, 1))
}

// processClockGettime is Process.clock_gettime(clock_id, unit = :float_second).
func processClockGettime(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	var ns int64
	id := a[0]
	if id.tt == MrbTTSymbol {
		switch mrb.Name(id.Sym()) {
		case "CLOCK_REALTIME":
			id = IntValue(clockRealtime)
		case "CLOCK_MONOTONIC":
			id = IntValue(clockMonotonic)
		}
	}
	switch {
	case id.tt == MrbTTInteger && id.Int() == clockRealtime:
		ns = time.Now().UnixNano()
	case id.tt == MrbTTInteger && id.Int() == clockMonotonic:
		ns = int64(time.Since(processStart))
	default:
		return mrb.Raisef(mrb.errClass("SystemCallError", mrb.standardError), "Invalid argument - clock_gettime(%s)", mrb.inspectString(a[0]))
	}
	unit := "float_second"
	if len(a) > 1 && a[1].tt == MrbTTSymbol {
		unit = mrb.Name(a[1].Sym())
	}
	switch unit {
	case "float_second":
		return FloatValue(float64(ns) / 1e9)
	case "float_millisecond":
		return FloatValue(float64(ns) / 1e6)
	case "float_microsecond":
		return FloatValue(float64(ns) / 1e3)
	case "second":
		return IntValue(ns / 1e9)
	case "millisecond":
		return IntValue(ns / 1e6)
	case "microsecond":
		return IntValue(ns / 1e3)
	case "nanosecond":
		return IntValue(ns)
	}
	return mrb.Raisef(mrb.argumentError, "unexpected unit: %s", unit)
}
