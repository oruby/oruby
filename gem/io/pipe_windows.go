package io

import (
	"errors"
	"os"
	"runtime"
	"sync"
	"time"

	rt "github.com/oruby/oruby/rt"
	"golang.org/x/sys/windows"
)

// A pipe is a synchronous handle here (os.Pipe, CreatePipe): ReadFile and
// WriteFile ignore deadlines and a close of the handle. A read with nothing
// to read, or a write into a full pipe, could not be interrupted (a signal,
// Timeout.timeout), IO#close from another thread hung until data or EOF
// came, and a write waited holding the GVL, so the thread that would read
// the pipe never ran. A pipe's read or write runs on its locked OS thread
// with the GVL released instead, and CancelSynchronousIo stops it: every
// readSlice, to check for interrupts as the deadline slices do on Unix, and
// at once when closeIOStream closes the IO (the waiting thread then gets
// "stream closed in another thread", as MRI's).

var procCancelSynchronousIo = windows.NewLazySystemDLL("kernel32.dll").NewProc("CancelSynchronousIo")

func cancelSynchronousIo(thread windows.Handle) {
	_, _, _ = procCancelSynchronousIo.Call(uintptr(thread))
}

// pipeWaiters: the threads waiting in a read or write of a pipe handle
type pipeWaiters struct {
	mu      sync.Mutex
	threads map[windows.Handle]bool
	closing bool
}

var pipeWaitersByHandle sync.Map // windows.Handle -> *pipeWaiters

// register adds thread as a waiter; false when the IO closes
func (pw *pipeWaiters) register(thread windows.Handle) bool {
	pw.mu.Lock()
	defer pw.mu.Unlock()
	if pw.closing {
		return false
	}
	pw.threads[thread] = true
	return true
}

// unregister removes thread; true when the IO closed meanwhile
func (pw *pipeWaiters) unregister(thread windows.Handle) bool {
	pw.mu.Lock()
	defer pw.mu.Unlock()
	delete(pw.threads, thread)
	return pw.closing
}

// closeAll stops the reads and writes in progress until no waiter is left
// (one that had not entered ReadFile yet is caught by the next round)
func (pw *pipeWaiters) closeAll() {
	deadline := time.Now().Add(2 * time.Second)
	for {
		pw.mu.Lock()
		pw.closing = true
		left := len(pw.threads)
		for th := range pw.threads {
			cancelSynchronousIo(th)
		}
		pw.mu.Unlock()
		if left == 0 || time.Now().After(deadline) {
			return
		}
		time.Sleep(time.Millisecond)
	}
}

// cancelPipeWaiters: the IO of handle h closes: its waiting threads end
func cancelPipeWaiters(h windows.Handle) {
	if v, ok := pipeWaitersByHandle.LoadAndDelete(h); ok {
		v.(*pipeWaiters).closeAll()
	}
}

// pipeCall is the frame of one read or write of pipe f: run calls op (one
// attempt) on this locked OS thread with the GVL released, cancelled when
// the slice passes or the IO closes. ok false: f is no pipe.
type pipeCall struct {
	mrb    *rt.MrbState
	thread windows.Handle
	pw     *pipeWaiters
}

func newPipeCall(mrb *rt.MrbState, f *os.File) (*pipeCall, bool) {
	fd, kind := fileKind(f)
	if kind != kindPipe {
		return nil, false
	}
	h := windows.Handle(fd)
	runtime.LockOSThread()
	thread, ok := currentThread()
	if !ok {
		runtime.UnlockOSThread()
		return nil, false
	}
	v, ok := pipeWaitersByHandle.Load(h)
	if !ok {
		v, _ = pipeWaitersByHandle.LoadOrStore(h, &pipeWaiters{threads: map[windows.Handle]bool{}})
	}
	return &pipeCall{mrb: mrb, thread: thread, pw: v.(*pipeWaiters)}, true
}

func (pc *pipeCall) done() {
	runtime.UnlockOSThread()
}

// threadHandles: a handle of each OS thread that waited in a pipe, by
// thread id (opening one for each call costs more than the read)
var threadHandles sync.Map

// currentThread: a handle of this (locked) OS thread for CancelSynchronousIo.
// A cached one of a thread that has exited, whose id this one reuses, is
// replaced.
func currentThread() (windows.Handle, bool) {
	tid := windows.GetCurrentThreadId()
	if v, ok := threadHandles.Load(tid); ok {
		h := v.(windows.Handle)
		if ev, _ := windows.WaitForSingleObject(h, 0); ev == uint32(windows.WAIT_TIMEOUT) {
			return h, true
		}
		threadHandles.Delete(tid)
		_ = windows.CloseHandle(h)
	}
	h, err := windows.OpenThread(windows.THREAD_TERMINATE|windows.SYNCHRONIZE, false, tid)
	if err != nil {
		return 0, false
	}
	threadHandles.Store(tid, h)
	return h, true
}

// run makes one attempt; closed: the IO closed (op may have done part)
func (pc *pipeCall) run(op func()) (closed bool) {
	pc.mrb.Blocking(func() {
		if !pc.pw.register(pc.thread) {
			closed = true
			return
		}
		// the slice: the op is cancelled when it passes (and again while it
		// has not ended); never after it ended, when the thread could be in
		// another I/O
		var mu sync.Mutex
		ended := false
		var tm *time.Timer
		mu.Lock()
		tm = time.AfterFunc(readSlice, func() {
			mu.Lock()
			defer mu.Unlock()
			if !ended {
				cancelSynchronousIo(pc.thread)
				tm.Reset(5 * time.Millisecond)
			}
		})
		mu.Unlock()
		op()
		mu.Lock()
		ended = true
		mu.Unlock()
		tm.Stop()
		// before Blocking takes the GVL back: the closer, holding it,
		// waits for the waiters to go
		closed = pc.pw.unregister(pc.thread)
	})
	return closed
}

func cancelled(err error) bool { return errors.Is(err, windows.ERROR_OPERATION_ABORTED) }

// pipeRead reads f when it is a pipe (ok false: another kind of handle)
func pipeRead(mrb *rt.MrbState, f *os.File, p []byte) (n int, ok bool, err error) {
	pc, ok := newPipeCall(mrb, f)
	if !ok {
		return 0, false, nil
	}
	defer pc.done()
	ctx := mrb.GoContext()
	for {
		closed := pc.run(func() { n, err = f.Read(p) })
		if closed {
			if n > 0 {
				return n, true, nil
			}
			return 0, true, os.ErrClosed
		}
		if n > 0 || err == nil || !cancelled(err) {
			return n, true, err
		}
		if ierr := interrupted(mrb, ctx); ierr != nil {
			return 0, true, ierr
		}
	}
}

// pipeWrite writes all of p to f when it is a pipe (ok false: another kind
// of handle)
func pipeWrite(mrb *rt.MrbState, f *os.File, p []byte) (total int, ok bool, err error) {
	pc, ok := newPipeCall(mrb, f)
	if !ok {
		return 0, false, nil
	}
	defer pc.done()
	ctx := mrb.GoContext()
	for {
		var n int
		closed := pc.run(func() { n, err = f.Write(p[total:]) })
		total += n
		if closed {
			return total, true, os.ErrClosed
		}
		if err == nil || !cancelled(err) {
			return total, true, err
		}
		if total == len(p) {
			return total, true, nil
		}
		if ierr := interrupted(mrb, ctx); ierr != nil {
			return total, true, ierr
		}
	}
}

// windowsPipe: f is a pipe, which pipeWrite writes (a pipe takes no write
// deadline, but its write must not hold the GVL)
func windowsPipe(f *os.File) bool {
	_, kind := fileKind(f)
	return kind == kindPipe
}
