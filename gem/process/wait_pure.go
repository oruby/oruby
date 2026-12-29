//go:build oruby_pure

package process

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/oruby/oruby/pure"
)

// waitDone waits for done as MRI waits for a child: signal handlers run
// meanwhile, and what one raises, or a Timeout deadline, ends the wait.
func waitDone(mrb *pure.MrbState, done <-chan struct{}) error {
	return waitEvent(mrb, done, nil, nil)
}

// waitEvent is waitDone for the first of done, changed and timer.
func waitEvent(mrb *pure.MrbState, done <-chan struct{}, changed <-chan os.Signal, timer <-chan time.Time) error {
	ctx, wake := mrb.GoContext(), mrb.SignalWake()
	for {
		finished := false
		mrb.Blocking(func() {
			select {
			case <-done:
				finished = true
			case <-changed:
				finished = true
			case <-timer:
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

// leftExec is the command of a system or ` whose wait an exception ended:
// Go still reaps it (exec.Cmd), so a later Process.wait gets its status here.
type leftExec struct {
	pid  int
	done chan struct{}
	raw  waitStatus // once done is closed
}

var leftExecs struct {
	sync.Mutex
	list []*leftExec
}

func leaveExec(l *leftExec) {
	noteChild(l.pid)
	leftExecs.Lock()
	leftExecs.list = append(leftExecs.list, l)
	leftExecs.Unlock()
}

// leftExecOf finds one of those waitpid's pid means: an ended one, which it
// takes off the list, or else one that runs.
func leftExecOf(pid int) (ended, running *leftExec) {
	leftExecs.Lock()
	defer leftExecs.Unlock()
	for i, l := range leftExecs.list {
		// a process group (0, < -1) is not looked up: any of them
		if pid > 0 && l.pid != pid {
			continue
		}
		select {
		case <-l.done:
			leftExecs.list = slices.Delete(leftExecs.list, i, i+1)
			return l, nil
		default:
			running = l
		}
	}
	return nil, running
}

// dropLeftExec takes pid off the list, whether Go knows of its end yet or
// not: a wait4 here got its status, and no later wait may get it again.
func dropLeftExec(pid int) {
	leftExecs.Lock()
	defer leftExecs.Unlock()
	leftExecs.list = slices.DeleteFunc(leftExecs.list, func(l *leftExec) bool { return l.pid == pid })
}

// waitChild is wait4 for a Ruby thread; interrupted is what a signal's
// handler, a Timeout or Thread#raise raised meanwhile. It asks with WNOHANG
// when a child changed (SIGCHLD) or some time passed: a wait4 left blocked on
// another goroutine would reap the child of a later wait.
func waitChild(mrb *pure.MrbState, pid, flags int) (got int, raw waitStatus, err, interrupted error) {
	defer func() {
		switch {
		case got > 0 && (raw.Exited() || raw.Signaled()):
			forgetChild(got)
		case errors.Is(err, syscall.ECHILD) && pid > 0:
			forgetChild(pid)
		}
	}()
	var changed chan os.Signal
	for d := 200 * time.Microsecond; ; d = min(2*d, maxChildPoll) {
		got, err = wait4(pid, &raw, flags|wNoHang)
		if got > 0 {
			dropLeftExec(got) // reaped before Go did
			return got, raw, err, nil
		}
		var running *leftExec
		var ended *leftExec
		if ended, running = leftExecOf(pid); ended != nil {
			return ended.pid, ended.raw, nil, nil
		}
		if err != nil && (running == nil || !errors.Is(err, syscall.ECHILD)) {
			return got, raw, err, nil
		}
		if flags&wNoHang != 0 {
			return 0, 0, nil, nil
		}
		if changed == nil {
			changed = make(chan os.Signal, 1)
			notifyChild(changed)
			defer signal.Stop(changed)
			continue // it may have ended before the signal was asked for
		}
		var done chan struct{}
		if running != nil {
			done = running.done
		}
		if err := waitEvent(mrb, done, changed, time.After(d)); err != nil {
			return 0, 0, nil, err
		}
	}
}
