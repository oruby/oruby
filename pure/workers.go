// In-process workers: one program on several interpreters (ORUBY_WORKERS),
// each in its own goroutine, and what happens when one of them fails.
// Port of: none

package pure

import (
	"fmt"
	"os"
	"runtime/debug"
	"sync"
	"time"
)

// A failed worker is started again after workerRestartMin, twice that when it
// fails again, up to workerRestartMax; one that served for workerStable
// starts from the beginning.
var (
	workerRestartMin = time.Second
	workerRestartMax = 30 * time.Second
	workerStable     = time.Minute
	workerCloseWait  = 10 * time.Second
	workerStopWait   = 30 * time.Second
)

// WorkerGroup are the workers of a program.
type WorkerGroup struct {
	shared *SharedRuntime
	run    func(*Worker) int

	mu      sync.Mutex
	stop    chan struct{} // closed when the program ends
	stopped bool
	code    int
	onStop  []func()
	rest    sync.WaitGroup
}

// Worker is one of them: a place an interpreter runs in, and another one
// after it failed. The zero of it (nil) is a program without workers.
type Worker struct {
	group   *WorkerGroup
	id      int
	mrb     *MrbState
	serving chan struct{} // closed by WorkerServing
	since   time.Time
	failed  bool
}

// RunWorkers runs a program: run opens its interpreter with w.Open, runs the
// program and returns its exit status. The first worker starts alone. Only
// when it serves (WorkerServing: a server took its address) do the other n-1
// start, so a program that is no server, such as a migration, runs once.
//
// A worker that an error ends is closed and started again; the others serve
// meanwhile. An exit, a signal or a server that stops ends the program.
func RunWorkers(n int, run func(w *Worker) int) int {
	if n <= 1 {
		return run(nil)
	}
	g := &WorkerGroup{shared: NewSharedRuntime(), run: run, stop: make(chan struct{})}
	first := &Worker{group: g, serving: make(chan struct{})}
	ready := first.serving
	done := make(chan int, 1)
	go func() { done <- first.runOnce() }()
	select {
	case code := <-done:
		select {
		case <-ready:
		default:
			return code // never served: a command, or the boot failed
		}
		done <- code
	case <-ready:
	}
	g.rest.Add(n)
	go func() {
		defer g.rest.Done()
		code := <-done
		first.supervise(code)
	}()
	for i := 1; i < n; i++ {
		w := &Worker{group: g, id: i}
		go func() {
			defer g.rest.Done()
			w.start()
		}()
	}
	<-g.stop
	ended := make(chan struct{})
	go func() { g.rest.Wait(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(workerStopWait): // one is stuck in a request
	}
	return g.code
}

// Open opens the worker's interpreter.
func (w *Worker) Open() *MrbState {
	if w == nil {
		return MrbOpen()
	}
	w.mrb = OpenShared(w.group.shared)
	w.mrb.worker = w
	return w.mrb
}

func (w *Worker) start() {
	select {
	case <-w.group.stop:
		return
	default:
	}
	w.serving = make(chan struct{})
	w.supervise(w.runOnce())
}

// supervise takes what ended the worker and starts it again while it fails.
func (w *Worker) supervise(code int) {
	wait := workerRestartMin
	for {
		if !w.failed {
			w.group.end(code)
			return
		}
		if !w.since.IsZero() && time.Since(w.since) > workerStable {
			wait = workerRestartMin
		}
		select {
		case <-w.group.stop:
			return
		default:
		}
		fmt.Fprintf(os.Stderr, "oruby: worker %d failed; starting it again in %v\n", w.id+1, wait)
		select {
		case <-w.group.stop:
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, workerRestartMax)
		w.serving = make(chan struct{})
		code = w.runOnce()
	}
}

// runOnce runs the program on a new interpreter and closes it. A Go panic
// that no Ruby code was there to take counts as a failure.
func (w *Worker) runOnce() (code int) {
	w.failed, w.since, w.mrb = false, time.Time{}, nil
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "oruby: worker %d: Go panic: %v\n%s", w.id+1, r, debug.Stack())
			w.failed, code = true, 1
		}
		w.close()
	}()
	return w.group.run(w)
}

// close frees the interpreter. A Ruby thread of it may be stuck in Go code,
// which nothing can end: it is left behind then, with its memory.
func (w *Worker) close() {
	mrb := w.mrb
	w.mrb = nil
	if mrb == nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				fmt.Fprintf(os.Stderr, "oruby: worker %d: closing it: %v\n", w.id+1, r)
			}
		}()
		mrb.Close()
	}()
	select {
	case <-done:
	case <-time.After(workerCloseWait):
		fmt.Fprintf(os.Stderr, "oruby: worker %d: a thread of it does not end; its memory stays in use\n", w.id+1)
	}
}

// end stops the program: the first status counts.
func (g *WorkerGroup) end(code int) {
	g.mu.Lock()
	if g.stopped {
		g.mu.Unlock()
		return
	}
	g.stopped, g.code = true, code
	fns := g.onStop
	g.mu.Unlock()
	close(g.stop)
	for _, fn := range fns {
		fn()
	}
}

// WorkerServing tells the program's workers that this one serves.
func (mrb *MrbState) WorkerServing() {
	if w := mrb.worker; w != nil && w.since.IsZero() {
		w.since = time.Now()
		close(w.serving)
	}
}

// WorkerGroupStop has fn run when the program's workers stop; false without
// workers.
func (mrb *MrbState) WorkerGroupStop(fn func()) bool {
	w := mrb.worker
	if w == nil {
		return false
	}
	g := w.group
	g.mu.Lock()
	if !g.stopped {
		g.onStop = append(g.onStop, fn)
		fn = nil
	}
	g.mu.Unlock()
	if fn != nil {
		fn()
	}
	return true
}

// workerFailed: an error ended the program of this worker (ReportException).
func (mrb *MrbState) workerFailed() {
	if mrb.worker != nil {
		mrb.worker.failed = true
	}
}
