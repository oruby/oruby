//go:build oruby_pure

package process

import (
	"os"
	"syscall"
	"time"

	"github.com/oruby/oruby/pure"
)

var monoEpoch = time.Now()

func init() {
	pure.Gem("process", func(mrb *pure.MrbState) any {
		proc := mrb.DefineModule("Process")

		proc.Const("CLOCK_REALTIME", pure.IntValue(0))
		proc.Const("CLOCK_MONOTONIC", pure.IntValue(1))
		proc.Const("CLOCK_PROCESS_CPUTIME_ID", pure.IntValue(2))
		proc.Const("CLOCK_THREAD_CPUTIME_ID", pure.IntValue(3))

		proc.DefineModuleFunction("pid", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.IntValue(int64(os.Getpid()))
		}, mrb.ArgsNone())
		proc.DefineModuleFunction("ppid", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.IntValue(int64(os.Getppid()))
		}, mrb.ArgsNone())
		proc.DefineModuleFunction("uid", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.IntValue(int64(os.Getuid()))
		}, mrb.ArgsNone())
		proc.DefineModuleFunction("euid", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.IntValue(int64(os.Geteuid()))
		}, mrb.ArgsNone())
		proc.DefineModuleFunction("gid", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.IntValue(int64(os.Getgid()))
		}, mrb.ArgsNone())
		proc.DefineModuleFunction("egid", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			return pure.IntValue(int64(os.Getegid()))
		}, mrb.ArgsNone())
		proc.DefineModuleFunction("argv0", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			if len(os.Args) > 0 {
				return mrb.StringValue(os.Args[0])
			}
			return mrb.StringValue("")
		}, mrb.ArgsNone())

		proc.DefineModuleFunction("clock_gettime", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			clockID := int64(0)
			if len(args) >= 1 && args[0].IsInt() {
				clockID = args[0].Int()
			}
			unit := "float_second"
			if len(args) >= 2 && args[1].IsSym() {
				unit = mrb.Name(args[1].Sym())
			}
			var ns int64
			switch clockID {
			case 1, 2, 3: // CLOCK_MONOTONIC / CPUTIME
				ns = time.Since(monoEpoch).Nanoseconds()
			default: // CLOCK_REALTIME
				ns = time.Now().UnixNano()
			}
			switch unit {
			case "float_second":
				return pure.FloatValue(float64(ns) / 1e9)
			case "second":
				return pure.IntValue(ns / 1e9)
			case "float_millisecond":
				return pure.FloatValue(float64(ns) / 1e6)
			case "millisecond":
				return pure.IntValue(ns / 1e6)
			case "float_microsecond":
				return pure.FloatValue(float64(ns) / 1e3)
			case "microsecond":
				return pure.IntValue(ns / 1e3)
			case "nanosecond":
				return pure.IntValue(ns)
			default:
				return mrb.Raise(mrb.EArgumentError(), "unexpected unit: "+unit)
			}
		}, mrb.ArgsArg(1, 1))

		proc.DefineModuleFunction("kill", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			if len(args) < 2 {
				return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
			}
			sig := syscall.Signal(0)
			if args[0].IsInt() {
				sig = syscall.Signal(args[0].Int())
			}
			sent := 0
			for _, p := range args[1:] {
				if p.IsInt() {
					if err := syscall.Kill(int(p.Int()), sig); err != nil {
						return mrb.RaiseError(err)
					}
					sent++
				}
			}
			return pure.IntValue(int64(sent))
		}, mrb.ArgsAny())

		tmsCls := mrb.DefineClassUnder(proc, "Tms", mrb.ObjectClass())
		tmsCls.DefineMethod("utime", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return mrb.GetIV(self, "@utime") }, mrb.ArgsNone())
		tmsCls.DefineMethod("stime", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return mrb.GetIV(self, "@stime") }, mrb.ArgsNone())
		tmsCls.DefineMethod("cutime", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return mrb.GetIV(self, "@cutime") }, mrb.ArgsNone())
		tmsCls.DefineMethod("cstime", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return mrb.GetIV(self, "@cstime") }, mrb.ArgsNone())
		proc.DefineModuleFunction("times", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			obj := mrb.Call(tmsCls, "allocate")
			var ru syscall.Rusage
			var utime, stime float64
			if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil {
				utime = float64(ru.Utime.Sec) + float64(ru.Utime.Usec)/1e6
				stime = float64(ru.Stime.Sec) + float64(ru.Stime.Usec)/1e6
			}
			_ = mrb.SetIV(obj, "@utime", pure.FloatValue(utime))
			_ = mrb.SetIV(obj, "@stime", pure.FloatValue(stime))
			_ = mrb.SetIV(obj, "@cutime", pure.FloatValue(0))
			_ = mrb.SetIV(obj, "@cstime", pure.FloatValue(0))
			return obj
		}, mrb.ArgsNone())

		statusCls := mrb.DefineClassUnder(proc, "Status", mrb.ObjectClass())
		statusCls.DefineMethod("exitstatus", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@exitstatus")
		}, mrb.ArgsNone())
		statusCls.DefineMethod("success?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			es := mrb.GetIV(self, "@exitstatus")
			return pure.BoolValue(es.IsInt() && es.Int() == 0)
		}, mrb.ArgsNone())
		statusCls.DefineMethod("exited?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(!mrb.GetIV(self, "@exitstatus").IsNil())
		}, mrb.ArgsNone())
		statusCls.DefineMethod("signaled?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(!mrb.GetIV(self, "@termsig").IsNil())
		}, mrb.ArgsNone())
		statusCls.DefineMethod("termsig", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@termsig")
		}, mrb.ArgsNone())
		statusCls.DefineMethod("pid", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@pid")
		}, mrb.ArgsNone())
		statusCls.DefineMethod("to_i", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			es := mrb.GetIV(self, "@exitstatus")
			if es.IsInt() {
				return pure.IntValue(es.Int() << 8)
			}
			return pure.IntValue(0)
		}, mrb.ArgsNone())

		return proc
	})
}
