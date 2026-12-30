//go:build oruby_pure

package process

import (
	"errors"
	"os"
	"syscall"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/gem/signal"
	"github.com/oruby/oruby/pure"
)

func init() {
	pure.Gem("process", func(mrb *pure.MrbState) any {
		proc := mrb.DefineModule("Process")
		mrb.GVSet(mrb.Intern("$$"), pure.IntValue(int64(os.Getpid())))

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

		initClock(mrb, proc)

		proc.DefineModuleFunction("kill", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			args := mrb.GetArgs()
			if len(args) < 2 {
				return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2+)", len(args))
			}
			// a signal number, or a name with or without SIG; a negative
			// number or "-NAME" signals the process groups (MRI)
			var signo int
			if v := args[0]; v.IsInt() {
				signo = int(v.Int())
			} else if n, ok := extraSignals[mrb.String(v)]; ok {
				signo = int(n)
			} else {
				n, err := signal.Number(mrb, v, true, false)
				if err != nil {
					return mrb.RaiseError(err)
				}
				signo = n
			}
			group := signo < 0
			if group {
				signo = -signo
			}
			sig := syscall.Signal(signo)
			sent := 0
			for _, p := range args[1:] {
				n, err := rb.Int(mrb, p)
				if err != nil {
					return rb.TypeError(mrb, err)
				}
				pid := int(n)
				if group {
					pid = -pid
				}
				if err := kill(mrb, pid, sig); err != nil {
					return mrb.SysFail(err)
				}
				sent++
				if sig != 0 && killsSelf(pid) {
					// to itself: the handler runs before kill returns (MRI)
					mrb.SignalWait(sig)
					if err := mrb.CheckSignals(); err != nil {
						return mrb.RaiseError(err)
					}
				}
			}
			return pure.IntValue(int64(sent))
		}, mrb.ArgsAny())
		proc.DefineModuleFunction("getpgid", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			pid := mrb.GetArgsFirst()
			if !pid.IsInt() {
				return mrb.Raise(mrb.ETypeError(), "no implicit conversion into Integer")
			}
			pg, err := getpgid(int(pid.Int()))
			if err != nil {
				return mrb.SysFail(err)
			}
			return pure.IntValue(int64(pg))
		}, mrb.ArgsReq(1))

		tmsCls := mrb.DefineClassUnder(proc, "Tms", mrb.ObjectClass())
		tmsCls.DefineMethod("utime", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return mrb.GetIV(self, "@utime") }, mrb.ArgsNone())
		tmsCls.DefineMethod("stime", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return mrb.GetIV(self, "@stime") }, mrb.ArgsNone())
		tmsCls.DefineMethod("cutime", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return mrb.GetIV(self, "@cutime") }, mrb.ArgsNone())
		tmsCls.DefineMethod("cstime", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return mrb.GetIV(self, "@cstime") }, mrb.ArgsNone())
		proc.DefineModuleFunction("times", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			obj := mrb.Call(tmsCls, "allocate")
			utime, stime := cpuTimes()
			_ = mrb.SetIV(obj, "@utime", pure.FloatValue(utime))
			_ = mrb.SetIV(obj, "@stime", pure.FloatValue(stime))
			_ = mrb.SetIV(obj, "@cutime", pure.FloatValue(0))
			_ = mrb.SetIV(obj, "@cstime", pure.FloatValue(0))
			return obj
		}, mrb.ArgsNone())

		statusCls := mrb.DefineClassUnder(proc, "Status", mrb.ObjectClass())
		statusCls.DefineClassMethod("__oruby_for", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			pid, raw := mrb.GetArgs2()
			return processStatus(mrb, statusCls, pid.Int(), statusOf(raw.Int()))
		}, mrb.ArgsReq(2))
		initExec(mrb, statusCls)
		initMore(mrb, proc, statusCls)
		waiterCls := mrb.DefineClassUnder(proc, "Waiter", mrb.ClassGet("Thread"))
		waiterCls.DefineMethod("pid", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@pid")
		}, mrb.ArgsNone())
		proc.DefineModuleFunction("detach", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			pid, err := rb.Int(mrb, mrb.GetArgsFirst())
			if err != nil {
				return rb.TypeError(mrb, err)
			}
			type waitResult struct {
				raw waitStatus
				err error
			}
			completion := make(chan waitResult, 1)
			body := mrb.ProcNewCFunc(func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
				var result waitResult
				for wake, waiting := mrb.SignalWake(), true; waiting; {
					mrb.Blocking(func() {
						select {
						case result = <-completion:
							waiting = false
						case <-wake: // Thread#kill or #raise: Blocking raises
						}
					})
				}
				if errors.Is(result.err, syscall.ECHILD) {
					return mrb.NilValue()
				}
				if result.err != nil {
					return mrb.RaiseError(result.err)
				}
				return processStatus(mrb, statusCls, pid, result.raw)
			})
			result, err := mrb.FuncallWithBlock(waiterCls.Value(), "new", body.Value())
			if err != nil {
				return mrb.RaiseError(err)
			}
			_ = mrb.SetIV(result, "@pid", pure.IntValue(pid))
			go func() {
				var r waitResult
				if pid <= 0 || int64(int(pid)) != pid {
					r.err = syscall.ECHILD
				} else {
					_, r.err = wait4(int(pid), &r.raw, 0)
				}
				completion <- r
			}()
			return result
		}, mrb.ArgsReq(1))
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
		statusCls.DefineMethod("coredump?", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return pure.BoolValue(mrb.GetIV(self, "@coredump").Truthy())
		}, mrb.ArgsNone())
		statusCls.DefineMethod("termsig", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@termsig")
		}, mrb.ArgsNone())
		statusCls.DefineMethod("pid", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, "@pid")
		}, mrb.ArgsNone())
		statusCls.DefineMethod("to_i", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			if raw := mrb.GetIV(self, "@raw"); raw.IsInt() {
				return raw
			}
			es := mrb.GetIV(self, "@exitstatus")
			if es.IsInt() {
				return pure.IntValue(es.Int() << 8)
			}
			return pure.IntValue(0)
		}, mrb.ArgsNone())

		return proc
	})
}

func processStatus(mrb *pure.MrbState, cls *pure.RClass, pid int64, raw waitStatus) pure.Value {
	obj := mrb.Call(cls, "allocate")
	_ = mrb.SetIV(obj, "@pid", pure.IntValue(pid))
	_ = mrb.SetIV(obj, "@raw", pure.IntValue(statusInt(raw)))
	if raw.Exited() {
		_ = mrb.SetIV(obj, "@exitstatus", pure.IntValue(int64(raw.ExitStatus())))
	}
	if raw.Signaled() {
		_ = mrb.SetIV(obj, "@termsig", pure.IntValue(int64(raw.Signal())))
		if raw.CoreDump() {
			_ = mrb.SetIV(obj, "@coredump", pure.TrueValue())
		}
	}
	return obj.Freeze()
}
