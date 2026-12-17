//go:build !oruby_pure

package process

import (
	"fmt"
	"os"

	"github.com/oruby/oruby"
)

type status struct {
	platformData interface{}
	ToI          uint32
	Pid          int
	IsStopped    bool
	Stopsig      *int
	IsSignaled   bool
	Termsig      *int
	IsExited     bool
	Exitstatus   int
	IsSucess     bool
	IsCoredump   bool
	err          error
}

func (s *status) Equal(s2 *status) bool {
	return s2 != nil && s.ToI == s2.ToI
}

func (s *status) BitAnd(v uint32) uint32 {
	return s.ToI & v
}

func (s *status) RShift(v uint32) uint32 {
	return s.ToI >> v
}

func (s *status) ToS() string {
	switch {
	case s.IsSignaled && s.Termsig != nil:
		str := fmt.Sprintf("pid %d SIG%s (signal %d)", s.Pid, signalName(*s.Termsig), *s.Termsig)
		if s.IsCoredump {
			str += " (core dumped)"
		}
		return str
	case s.IsStopped && s.Stopsig != nil:
		return fmt.Sprintf("pid %d stopped SIG%s (signal %d)", s.Pid, signalName(*s.Stopsig), *s.Stopsig)
	}
	return fmt.Sprintf("pid %d exit %d", s.Pid, s.Exitstatus)
}

func (s *status) Inspect() string {
	return "#<Process::Status: " + s.ToS() + ">"
}

func signalName(n int) string {
	for name, v := range map[string]int{"HUP": 1, "INT": 2, "QUIT": 3, "ILL": 4, "TRAP": 5, "ABRT": 6,
		"FPE": 8, "KILL": 9, "SEGV": 11, "PIPE": 13, "ALRM": 14, "TERM": 15, "USR1": 30, "USR2": 31} {
		if v == n {
			return name
		}
	}
	return fmt.Sprint(n)
}

// SetLastStatus sets $? (Process.last_status)
func SetLastStatus(mrb *oruby.MrbState, pid, exitCode int, exited, success bool) {
	st := &status{
		Pid:        pid,
		Exitstatus: exitCode,
		ToI:        uint32(exitCode),
		IsExited:   exited,
		IsSucess:   success,
	}
	mrb.SetGV("$?", mrb.Value(st))
}

// SetLastStatusFrom sets $? from a finished child, with the signal that
// ended or stopped it
func SetLastStatusFrom(mrb *oruby.MrbState, pid int, ps *os.ProcessState) {
	platformReaped(pid) // reaped by cmd.Wait: Process.wait no longer finds it
	st := &status{Pid: pid, Exitstatus: ps.ExitCode(), ToI: uint32(ps.ExitCode()),
		IsExited: ps.Exited(), IsSucess: ps.Success()}
	platformUpdateState(st, ps.Sys())
	st.Pid = pid
	mrb.SetGV("$?", mrb.Value(st))
}

func initStatus(mProc oruby.RClass) {
	mrb := mProc.Mrb()
	cProcessStatus := mProc.DefineClassUnder("Status", mrb.ObjectClass())
	mrb.DefineGoClassUnder(mProc, "Status", &status{})
	// Process::Status.wait's status when there is no child (MRI's pid -1)
	cProcessStatus.DefineClassMethod("__oruby_nochild", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		return mrb.Value(&status{Pid: -1, IsExited: true, IsSucess: true})
	}, mrb.ArgsNone())
	cProcessStatus.DefineClassMethod("__oruby_for", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		pidVal, rawVal := mrb.GetArgs2()
		raw := uint32(rawVal.Int64())
		st := &status{Pid: pidVal.Int(), ToI: raw}
		switch low := int(raw & 0x7f); low {
		case 0:
			st.IsExited = true
			st.Exitstatus = int((raw >> 8) & 0xff)
			st.IsSucess = st.Exitstatus == 0
		case 0x7f:
			st.IsStopped = true
			sig := int((raw >> 8) & 0xff)
			st.Stopsig = &sig
		default:
			st.IsSignaled = true
			sig := low
			st.Termsig = &sig
			st.IsCoredump = (raw & 0x80) != 0
		}
		v := mrb.Value(st)
		mrb.ObjFreeze(v)
		return v
	}, mrb.ArgsReq(2))
	// $? = status, for a wait through a Fiber scheduler (core_ext)
	mrb.DefineModuleFunction(mProc, "__oruby_set_status", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		v := mrb.GetArgsFirst()
		mrb.SetGV("$?", v)
		return v
	}, mrb.ArgsReq(1))
	cProcessStatus.UndefClassMethod("new")
	cProcessStatus.DefineMethod("==", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		st, ok := mrb.Data(self).(*status)
		if !ok || st == nil {
			return mrb.FalseValue()
		}
		other := mrb.GetArgsFirst()
		if other.IsInt() {
			return mrb.BoolValue(int64(st.ToI) == other.Int64())
		}
		if other.Type() == oruby.MrbTTBigInt {
			if z, err := mrb.BigInt(other); err == nil && z.IsUint64() {
				return mrb.BoolValue(uint64(st.ToI) == z.Uint64())
			}
			return mrb.FalseValue()
		}
		if s2, ok := mrb.Data(other).(*status); ok && s2 != nil {
			return mrb.BoolValue(st.ToI == s2.ToI)
		}
		return mrb.FalseValue()
	}, mrb.ArgsReq(1))
	cProcessStatus.DefineAlias("&", "bit_and")
	cProcessStatus.DefineAlias(">>", "r_shift")
	cProcessStatus.DefineAlias("exited?", "is_exited")
	cProcessStatus.DefineAlias("signaled?", "is_signaled")
	cProcessStatus.DefineAlias("stopped?", "is_stopped")
	// WCOREDUMP: the core-dump bit of the wait status, for a signaled process
	cProcessStatus.DefineMethod("coredump?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		st, ok := mrb.Data(self).(*status)
		if !ok || st == nil {
			return mrb.FalseValue()
		}
		return mrb.BoolValue(st.IsSignaled && st.ToI&0x80 != 0)
	}, mrb.ArgsNone())
	cProcessStatus.DefineMethod("success?", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		st, ok := mrb.Data(self).(*status)
		if !ok || st == nil || !st.IsExited {
			return mrb.NilValue()
		}
		return mrb.BoolValue(st.IsSucess)
	}, mrb.ArgsNone())

	// nil unless the process ended that way, as in MRI
	optInt := func(get func(*status) *int) oruby.MrbFuncT {
		return func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			st, ok := mrb.Data(self).(*status)
			if !ok || get(st) == nil {
				return mrb.NilValue()
			}
			return mrb.FixnumValue(*get(st))
		}
	}
	cProcessStatus.DefineMethod("termsig", optInt(func(st *status) *int {
		if !st.IsSignaled {
			return nil
		}
		return st.Termsig
	}), mrb.ArgsNone())
	cProcessStatus.DefineMethod("stopsig", optInt(func(st *status) *int {
		if !st.IsStopped {
			return nil
		}
		return st.Stopsig
	}), mrb.ArgsNone())
	cProcessStatus.DefineMethod("exitstatus", optInt(func(st *status) *int {
		if !st.IsExited {
			return nil
		}
		return &st.Exitstatus
	}), mrb.ArgsNone())
}
