package pure

import (
	"errors"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
	"weak"
)

func fastWorkerRestarts(t *testing.T) {
	old := workerRestartMin
	workerRestartMin = time.Millisecond
	t.Cleanup(func() { workerRestartMin = old })
}

// A program that does not serve, such as a migration, runs once.
func TestWorkersCommandRunsOnce(t *testing.T) {
	var runs atomic.Int32
	code := RunWorkers(4, func(w *Worker) int {
		w.Open()
		runs.Add(1)
		return 3
	})
	if runs.Load() != 1 || code != 3 {
		t.Fatalf("ran %d times, status %d; want once, 3", runs.Load(), code)
	}
}

// Workers that fail, by an error or a Go panic, are closed and started
// again; the program ends with the first one that ends without an error.
func TestWorkersRestart(t *testing.T) {
	fastWorkerRestarts(t)
	var runs atomic.Int32
	stop := make(chan struct{})
	stopped := false
	code := RunWorkers(3, func(w *Worker) int {
		mrb := w.Open()
		n := runs.Add(1)
		mrb.WorkerServing()
		switch {
		case n == 1:
			mrb.WorkerGroupStop(func() { stopped = true; close(stop) })
			code, _ := mrb.ReportException("test", errors.New("worker fails (expected)"))
			return code
		case n == 2:
			panic("worker panics (expected)")
		case n == 5: // both are back
			return 7
		}
		<-stop
		return 0
	})
	if code != 7 || !stopped || runs.Load() != 5 {
		t.Fatalf("status %d, stopped %v, %d runs; want 7, true, 5", code, stopped, runs.Load())
	}
}

type closeProbe struct{ closed *int }

func (p closeProbe) StateClosed() { *p.closed++ }

// A closed state is freed, also when it raised errors, and its live Data
// values are told.
func TestClosedStateIsFreed(t *testing.T) {
	closed := 0
	var states []weak.Pointer[MrbState]
	for range 20 {
		mrb := OpenShared(NewSharedRuntime())
		states = append(states, weak.Make(mrb))
		v := mrb.DataWrapInterface(mrb.ObjectClass(), closeProbe{&closed}).Value()
		mrb.GCRegister(v)
		_, err := mrb.Funcall(v, "no_such_method")
		if err == nil {
			t.Fatal("no error")
		}
		// an error a Ruby object keeps, as a Thread that failed does
		mrb.GCRegister(mrb.DataWrapInterface(mrb.ObjectClass(), err).Value())
		mrb.Close()
	}
	if closed != 20 {
		t.Errorf("StateClosed ran %d times, want 20", closed)
	}
	left := 0
	for range 50 {
		runtime.GC()
		time.Sleep(5 * time.Millisecond)
		left = 0
		for _, s := range states {
			if s.Value() != nil {
				left++
			}
		}
		if left <= 1 { // the last one may be on the stack
			break
		}
	}
	if left > 1 {
		t.Errorf("%d of 20 closed states are still in use", left)
	}
}
