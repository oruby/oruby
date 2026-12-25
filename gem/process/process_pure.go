//go:build oruby_pure

package process

import (
	"errors"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/pure"
)

var monoEpoch = time.Now()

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
			// a signal number, or a name with or without SIG; a negative
			// number or "-NAME" signals the process groups (MRI)
			var sig syscall.Signal
			group := false
			switch v := args[0]; {
			case v.IsInt():
				n := v.Int()
				if n < 0 {
					group, n = true, -n
				}
				sig = syscall.Signal(n)
			case v.IsSym() || v.IsString():
				name := v.String()
				if v.IsSym() {
					name = mrb.Name(v.Sym())
				}
				if strings.HasPrefix(name, "-") {
					group, name = true, name[1:]
				}
				name = strings.TrimPrefix(name, "SIG")
				n, ok := signalNumber(name)
				if !ok {
					return mrb.Raise(mrb.EArgumentError(), "unsupported signal 'SIG"+name+"'")
				}
				sig = syscall.Signal(n)
			default:
				return mrb.Raise(mrb.EArgumentError(), "bad signal type "+mrb.String(mrb.Call(mrb.Call(v, "class"), "name")))
			}
			sent := 0
			for _, p := range args[1:] {
				if !p.IsInt() {
					return mrb.Raise(mrb.ETypeError(), "no implicit conversion into Integer")
				}
				pid := int(p.Int())
				if group {
					pid = -pid
				}
				if err := syscall.Kill(pid, sig); err != nil {
					return mrb.SysFail(err)
				}
				sent++
				if sig != 0 && (pid == os.Getpid() || pid == 0 || pid == -syscall.Getpgrp()) {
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
			pg, err := syscall.Getpgid(int(pid.Int()))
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
		statusCls.DefineClassMethod("__oruby_for", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
			pid, raw := mrb.GetArgs2()
			return processStatus(mrb, statusCls, pid.Int(), syscall.WaitStatus(raw.Int()))
		}, mrb.ArgsReq(2))
		initExec(mrb, statusCls)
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
				raw syscall.WaitStatus
				err error
			}
			completion := make(chan waitResult, 1)
			body := mrb.ProcNewCFunc(func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
				var result waitResult
				mrb.Blocking(func() { result = <-completion })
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
					for {
						_, r.err = syscall.Wait4(int(pid), &r.raw, 0, nil)
						if !errors.Is(r.err, syscall.EINTR) {
							break
						}
					}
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

func processStatus(mrb *pure.MrbState, cls *pure.RClass, pid int64, raw syscall.WaitStatus) pure.Value {
	obj := mrb.Call(cls, "allocate")
	_ = mrb.SetIV(obj, "@pid", pure.IntValue(pid))
	_ = mrb.SetIV(obj, "@raw", pure.IntValue(int64(raw)))
	if raw.Exited() {
		_ = mrb.SetIV(obj, "@exitstatus", pure.IntValue(int64(raw.ExitStatus())))
	}
	if raw.Signaled() {
		_ = mrb.SetIV(obj, "@termsig", pure.IntValue(int64(raw.Signal())))
	}
	return obj.Freeze()
}

// signalNumber is the number of signal name (without SIG), 0 being EXIT.
func signalNumber(name string) (int64, bool) {
	n, ok := signalNumbers[name]
	return int64(n), ok
}

var signalNumbers = map[string]syscall.Signal{
	"EXIT": 0, "HUP": syscall.SIGHUP, "INT": syscall.SIGINT, "QUIT": syscall.SIGQUIT,
	"ILL": syscall.SIGILL, "TRAP": syscall.SIGTRAP, "ABRT": syscall.SIGABRT, "IOT": syscall.SIGIOT,
	"BUS": syscall.SIGBUS, "FPE": syscall.SIGFPE, "KILL": syscall.SIGKILL, "USR1": syscall.SIGUSR1,
	"SEGV": syscall.SIGSEGV, "USR2": syscall.SIGUSR2, "PIPE": syscall.SIGPIPE, "ALRM": syscall.SIGALRM,
	"TERM": syscall.SIGTERM, "CHLD": syscall.SIGCHLD, "CLD": syscall.SIGCHLD, "CONT": syscall.SIGCONT,
	"STOP": syscall.SIGSTOP, "TSTP": syscall.SIGTSTP, "TTIN": syscall.SIGTTIN, "TTOU": syscall.SIGTTOU,
	"URG": syscall.SIGURG, "XCPU": syscall.SIGXCPU, "XFSZ": syscall.SIGXFSZ, "VTALRM": syscall.SIGVTALRM,
	"PROF": syscall.SIGPROF, "WINCH": syscall.SIGWINCH, "IO": syscall.SIGIO, "SYS": syscall.SIGSYS,
}
