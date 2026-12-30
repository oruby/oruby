// Timeout.timeout's deadlines on pure (gem/stdlib/ruby/timeout.rb calls
// Kernel.__oruby_timeout_start/stop). Ported from the cgo build's signal.go:
// a Go context per block, derived from the innermost one, which GoContext
// returns, so the Go methods that wait on it (IO, select, sockets) and
// Kernel#sleep give up at the deadline; CheckSignals then raises the block's
// Timeout error. Code that never waits stops at its next safepoint after the
// deadline (thread.go), where the same check raises.

package pure

import (
	"context"
	"time"
)

type timeoutEntry struct {
	token  int64
	ctx    context.Context
	cancel context.CancelFunc
	cause  *timeoutCause
	// stopIntr cancels the request to check deadlines that the context's
	// expiry would send to the running thread (safepoint)
	stopIntr func() bool
}

// timeoutCause is a deadline's context cause, to tell its own expiry from an
// outer one's
type timeoutCause struct{ token int64 }

func (c *timeoutCause) Error() string { return "execution expired" }

func (mrb *MrbState) initTimeout() {
	k := mrb.kernelModule
	k.DefineClassMethodV("__oruby_timeout_start", func(mrb *MrbState, self Value) Value {
		v, err := mrb.Funcall(mrb.GetArgsFirst(), "to_f")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return IntValue(mrb.TimeoutStart(time.Duration(v.Float() * float64(time.Second))))
	}, ArgsReq(1))
	k.DefineClassMethodV("__oruby_timeout_stop", func(mrb *MrbState, self Value) Value {
		mrb.TimeoutStop(mrb.GetArgsFirst().Int())
		return nilValue
	}, ArgsReq(1))
}

// GoContext is the innermost Timeout.timeout deadline of the running thread
func (mrb *MrbState) GoContext() context.Context {
	if n := len(mrb.timeouts); n > 0 {
		return mrb.timeouts[n-1].ctx
	}
	return context.Background()
}

// TimeoutStart begins a deadline d from now inside the current ones and
// returns its token for TimeoutStop
func (mrb *MrbState) TimeoutStart(d time.Duration) int64 {
	mrb.timeoutNext++
	cause := &timeoutCause{mrb.timeoutNext}
	ctx, cancel := context.WithTimeoutCause(mrb.GoContext(), d, cause)
	// at the deadline, a busy thread stops at its next safepoint, which
	// raises the Timeout error (CheckSignals), as MRI's timer interrupt does
	stopIntr := context.AfterFunc(ctx, func() { mrb.intr.Or(intrTimeout) })
	mrb.timeouts = append(mrb.timeouts, timeoutEntry{cause.token, ctx, cancel, cause, stopIntr})
	return cause.token
}

// TimeoutStop ends token's deadline
func (mrb *MrbState) TimeoutStop(token int64) {
	for i := len(mrb.timeouts) - 1; i >= 0; i-- {
		if e := mrb.timeouts[i]; e.token == token {
			e.stopIntr()
			e.cancel()
			mrb.timeouts = append(mrb.timeouts[:i], mrb.timeouts[i+1:]...)
			return
		}
	}
}

// ContextErr is for Go code that waited on GoContext() and saw it done: the
// deadline that passed is raised (the error to RaiseError)
func (mrb *MrbState) ContextErr(context.Context) error { return mrb.CheckSignals() }

// CheckSignals runs the handlers of pending OS signals (signal.go) and raises the outermost Timeout deadline that passed
// (Timeout.__oruby_expire); nil when none did
func (mrb *MrbState) CheckSignals() error {
	if err := mrb.runSignals(true); err != nil {
		return err
	}
	for _, e := range mrb.timeouts {
		// the context's own timer may not have run yet at its deadline
		d, _ := e.ctx.Deadline()
		if e.ctx.Err() == nil && time.Now().Before(d) || e.ctx.Err() != nil && context.Cause(e.ctx) != e.cause {
			continue
		}
		timeout, err := mrb.ConstGet(mrb.objectClass, mrb.Intern("Timeout"))
		if err != nil {
			return err
		}
		_, err = mrb.Funcall(timeout, "__oruby_expire", IntValue(e.token))
		return err
	}
	return nil
}
