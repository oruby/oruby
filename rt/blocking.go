package rt

import "context"

// BlockingCtx is mrb.Blocking for a call that takes a context: ctx ends at
// the deadline of an enclosing Timeout.timeout, and when a signal, Thread#kill
// or Thread#raise interrupts the running Ruby thread. A caller whose call ctx
// ended goes to Interrupted, and calls again when that gives no error.
func BlockingCtx(mrb *MrbState, fn func(ctx context.Context)) {
	ctx, cancel := context.WithCancel(mrb.GoContext())
	defer cancel()
	if wake := mrb.SignalWake(); wake != nil {
		go func() {
			select {
			case <-wake:
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	mrb.Blocking(func() { fn(ctx) })
}

// Interrupted is the error an interrupted wait ends with: what a signal's
// handler raised, or the Timeout error; nil to wait on.
func Interrupted(mrb *MrbState) error {
	if err := mrb.CheckSignals(); err != nil {
		return err
	}
	if ctx := mrb.GoContext(); ctx.Err() != nil {
		if err := mrb.ContextErr(ctx); err != nil {
			return err
		}
		return ERuntimeError("interrupted")
	}
	return nil
}
