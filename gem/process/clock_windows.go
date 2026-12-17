//go:build !oruby_pure

package process

import (
	"time"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
	"golang.org/x/sys/windows"
)

// the clock ids of MRI on Windows (MinGW's time.h)
const (
	clockRealtime       = 0
	clockMonotonic      = 1
	clockProcessCputime = 2
	clockThreadCputime  = 3
)

func initClock(mrb *oruby.MrbState, mProc oruby.RClass) {
	mProc.Const("CLOCK_REALTIME", clockRealtime)
	mProc.Const("CLOCK_MONOTONIC", clockMonotonic)
	mProc.Const("CLOCK_PROCESS_CPUTIME_ID", clockProcessCputime)
	mProc.Const("CLOCK_THREAD_CPUTIME_ID", clockThreadCputime)
	mProc.DefineModuleFunction("clock_gettime", clockGettime, mrb.ArgsArg(1, 1))
	mProc.DefineModuleFunction("clock_getres", clockGetres, mrb.ArgsArg(1, 1))
}

var clockSymbols = map[string]int32{
	"GETTIMEOFDAY_BASED_CLOCK_REALTIME":        clockRealtime,
	"TIME_BASED_CLOCK_REALTIME":                clockRealtime,
	"GETRUSAGE_BASED_CLOCK_PROCESS_CPUTIME_ID": clockProcessCputime,
	"TIMES_BASED_CLOCK_PROCESS_CPUTIME_ID":     clockProcessCputime,
	"CLOCK_BASED_CLOCK_PROCESS_CPUTIME_ID":     clockProcessCputime,
	"TIMES_BASED_CLOCK_MONOTONIC":              clockMonotonic,
}

func clockID(mrb *oruby.MrbState, v oruby.Value) (int32, oruby.MrbValue) {
	switch v.Type() {
	case oruby.MrbTTInteger:
		if id := v.Int64(); id >= clockRealtime && id <= clockThreadCputime {
			return int32(id), nil
		}
	case oruby.MrbTTSymbol:
		if id, ok := clockSymbols[mrb.SymString(v.Symbol())]; ok {
			return id, nil
		}
	}
	return 0, mrb.Raise(rb.ClassPath(mrb, "Errno::EINVAL"), "Invalid argument - clock_gettime")
}

// the monotonic clock counts from this process's start (Go's monotonic
// reading of time.Now)
var monoStart = time.Now()

// clockNanos: the thread CPU clock is the process's, which Go threads share
func clockNanos(id int32) (int64, error) {
	switch id {
	case clockRealtime:
		return time.Now().UnixNano(), nil
	case clockMonotonic:
		return int64(time.Since(monoStart)), nil
	}
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &creation, &exit, &kernel, &user); err != nil {
		return 0, err
	}
	ticks := func(ft windows.Filetime) int64 { return int64(uint64(ft.HighDateTime)<<32 | uint64(ft.LowDateTime)) }
	return (ticks(kernel) + ticks(user)) * 100, nil
}

func clockGettime(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	id, exc := clockID(mrb, a[0])
	if exc != nil {
		return exc
	}
	ns, err := clockNanos(id)
	if err != nil {
		return mrb.RaiseError(err)
	}
	unit := oruby.Nil
	if len(a) > 1 {
		unit = a[1]
	}
	return clockValue(mrb, ns, unit)
}

// clockGetres: 100 ns, a FILETIME tick; the emulated clocks report their
// unit, as MRI's (1 us for gettimeofday, 1 s for time)
func clockGetres(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	if _, exc := clockID(mrb, a[0]); exc != nil {
		return exc
	}
	res := int64(100)
	if a[0].Type() == oruby.MrbTTSymbol {
		switch mrb.SymString(a[0].Symbol()) {
		case "GETTIMEOFDAY_BASED_CLOCK_REALTIME":
			res = 1_000
		case "TIME_BASED_CLOCK_REALTIME":
			res = 1_000_000_000
		}
	}
	unit := oruby.Nil
	if len(a) > 1 {
		unit = a[1]
	}
	return clockValue(mrb, res, unit)
}
