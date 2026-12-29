//go:build oruby_pure

package process

import (
	"context"
	"errors"
	"slices"
	"sync"
	"syscall"

	"github.com/oruby/oruby/pure"
)

// waitDone waits for done as MRI waits for a child: signal handlers run
// meanwhile, and what one raises, or a Timeout deadline, ends the wait.
func waitDone(mrb *pure.MrbState, done <-chan struct{}) error {
	ctx, wake := mrb.GoContext(), mrb.SignalWake()
	for {
		finished := false
		mrb.Blocking(func() {
			select {
			case <-done:
				finished = true
			case <-wake:
			case <-ctx.Done():
			}
		})
		if finished {
			return nil
		}
		if err := mrb.CheckSignals(); err != nil {
			return err
		}
		if ctx.Err() != nil {
			if err := mrb.ContextErr(ctx); err != nil {
				return err
			}
			ctx = context.Background() // its block has ended
		}
	}
}

// childWait is a wait4 in progress.
type childWait struct {
	pid, flags int
	done       chan struct{}
	got        int
	raw        waitStatus
	err        error
}

// leftWaits are those an exception ended (waitDone): the child they reap is
// the next Process.wait's.
var leftWaits struct {
	sync.Mutex
	list []*childWait
}

// waitChild is wait4 for a Ruby thread; interrupted is what a signal's
// handler raised.
func waitChild(mrb *pure.MrbState, pid, flags int) (got int, raw waitStatus, err, interrupted error) {
	defer func() {
		switch {
		case got > 0 && (raw.Exited() || raw.Signaled()):
			forgetChild(got)
		case errors.Is(err, syscall.ECHILD) && pid > 0:
			forgetChild(pid)
		}
	}()
	leftWaits.Lock()
	var w *childWait
	for i, l := range leftWaits.list {
		if l.pid == pid && l.flags == flags&^wNoHang {
			w = l
			leftWaits.list = slices.Delete(leftWaits.list, i, i+1)
			break
		}
	}
	leftWaits.Unlock()
	if w == nil {
		got, err = wait4(pid, &raw, flags|wNoHang)
		if got != 0 || err != nil || flags&wNoHang != 0 {
			return got, raw, err, nil
		}
		w = &childWait{pid: pid, flags: flags, done: make(chan struct{})}
		go func() {
			defer close(w.done)
			w.got, w.err = wait4(pid, &w.raw, flags)
		}()
	}
	leave := func() {
		leftWaits.Lock()
		leftWaits.list = append(leftWaits.list, w)
		leftWaits.Unlock()
	}
	if flags&wNoHang != 0 {
		select {
		case <-w.done:
		default:
			leave()
			return 0, 0, nil, nil
		}
	} else {
		reaped := false
		defer func() {
			if !reaped { // also when Thread#kill or #raise ended the wait
				leave()
			}
		}()
		if err := waitDone(mrb, w.done); err != nil {
			return 0, 0, nil, err
		}
		reaped = true
	}
	return w.got, w.raw, w.err, nil
}
