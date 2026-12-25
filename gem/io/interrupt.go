package io

import (
	"context"
	"errors"
	"io"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	rt "github.com/oruby/oruby/rt"
)

// A read that would block (a pipe, a socket, a terminal) waits in slices,
// checking between them for a signal (Ctrl-C, SIGTERM) and for the deadline
// of an enclosing Timeout.timeout or EvalContext (rt.MrbState.GoContext):
// those then raise in Ruby, as MRI interrupts a blocking read. A regular
// file has no deadline (reading it does not block) and is read directly.

const readSlice = 100 * time.Millisecond

type interruptReader struct {
	mrb *rt.MrbState
	f   *os.File
}

// interruptible wraps r when it is a file that can wait
func interruptible(mrb *rt.MrbState, r io.Reader) io.Reader {
	if f, ok := r.(*os.File); ok {
		return &interruptReader{mrb, f}
	}
	// a stream over a pipe (IO.popen)
	if rf, ok := r.(interface{ ReadFile() *os.File }); ok {
		if f := rf.ReadFile(); f != nil {
			return &interruptReader{mrb, f}
		}
	}
	return r
}

func (ir *interruptReader) Read(p []byte) (int, error) {
	if n, ok, err := socketRead(ir.mrb, ir.f, p); ok {
		return n, err
	}
	if n, ok, err := pipeRead(ir.mrb, ir.f, p); ok {
		return n, err
	}
	ctx := ir.mrb.GoContext()
	if rt.Pure && ir.f == os.Stdin {
		// a terminal or pipe Go has no deadlines for: Ctrl-C ends the wait
		if err := waitStdin(ir.mrb, ctx); err != nil {
			return 0, err
		}
	}
	for {
		var n int
		var err error
		ir.mrb.Blocking(func() {
			if err = ir.f.SetReadDeadline(time.Now().Add(readSlice)); err != nil {
				n, err = ir.f.Read(p) // no deadline: a regular file
				return
			}
			n, err = ir.f.Read(p)
			_ = ir.f.SetReadDeadline(time.Time{})
		})
		if n > 0 || err == nil || !errors.Is(err, os.ErrDeadlineExceeded) {
			return n, err
		}
		if err := interrupted(ir.mrb, ctx); err != nil {
			return 0, err
		}
	}
}

// interrupted: the error a waiting call stops with (a signal, the
// deadline of ctx), or nil to wait on
func interrupted(mrb *rt.MrbState, ctx context.Context) error {
	if err := mrb.CheckSignals(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		if err := mrb.ContextErr(ctx); err != nil {
			return err
		}
		return rt.ERuntimeError("interrupted")
	}
	return nil
}

// interruptWriter is the writing side: a write into a full pipe or socket
// waits in slices too
type interruptWriter struct {
	mrb *rt.MrbState
	f   *os.File
}

// nonPollableFiles remembers *os.File pointers (keyed by address) whose
// SetWriteDeadline returned an error (regular files, /dev/null), so subsequent
// writes bypass interruptWriter, mrb.Blocking, and SetWriteDeadline.
var nonPollableFiles sync.Map

func markNonPollableFile(f *os.File) {
	key := uintptr(unsafe.Pointer(f))
	if _, loaded := nonPollableFiles.LoadOrStore(key, struct{}{}); !loaded {
		runtime.AddCleanup(f, func(k uintptr) {
			nonPollableFiles.Delete(k)
		}, key)
	}
}

func isNonPollableFile(f *os.File) bool {
	_, ok := nonPollableFiles.Load(uintptr(unsafe.Pointer(f)))
	return ok
}

func interruptibleWriter(mrb *rt.MrbState, w io.Writer) io.Writer {
	if f, ok := w.(*os.File); ok {
		if isNonPollableFile(f) && !windowsPipe(f) {
			return f
		}
		return &interruptWriter{mrb, f}
	}
	if wf, ok := w.(interface{ WriteFile() *os.File }); ok {
		if f := wf.WriteFile(); f != nil {
			if isNonPollableFile(f) && !windowsPipe(f) {
				return f
			}
			return &interruptWriter{mrb, f}
		}
	}
	return w
}

func (iw *interruptWriter) Write(p []byte) (int, error) {
	if n, ok, err := socketWrite(iw.mrb, iw.f, p); ok {
		return n, err
	}
	if n, ok, err := pipeWrite(iw.mrb, iw.f, p); ok {
		return n, err
	}
	ctx := iw.mrb.GoContext()
	total := 0
	for {
		var n int
		var err error
		iw.mrb.Blocking(func() {
			if err = iw.f.SetWriteDeadline(time.Now().Add(readSlice)); err != nil {
				markNonPollableFile(iw.f)
				n, err = iw.f.Write(p[total:]) // a regular file
				return
			}
			n, err = iw.f.Write(p[total:])
			_ = iw.f.SetWriteDeadline(time.Time{})
		})
		total += n
		if err == nil || !errors.Is(err, os.ErrDeadlineExceeded) {
			return total, err
		}
		if err := interrupted(iw.mrb, ctx); err != nil {
			return total, err
		}
	}
}

// writeOnce is syswrite: one write(2), what it took (part of p when the
// descriptor takes less), waiting first while it would block, as MRI does
func writeOnce(mrb *rt.MrbState, f *os.File, p []byte) (int, error) {
	sc, err := f.SyscallConn()
	if err != nil {
		return f.Write(p)
	}
	ctx := mrb.GoContext()
	for {
		var n int
		var werr, err error
		mrb.Blocking(func() {
			sliced := f.SetWriteDeadline(time.Now().Add(readSlice)) == nil
			err = sc.Write(func(fd uintptr) bool {
				n, werr = rawWrite(fd, p)
				return !errors.Is(werr, syscall.EAGAIN) && !errors.Is(werr, syscall.EINTR)
			})
			if sliced {
				_ = f.SetWriteDeadline(time.Time{})
			}
		})
		if err != nil && errors.Is(err, os.ErrDeadlineExceeded) {
			if err := interrupted(mrb, ctx); err != nil {
				return 0, err
			}
			continue
		}
		if werr != nil {
			return 0, werr
		}
		if err != nil {
			// a blocking descriptor the program made non-blocking: no poller
			return 0, syscall.EAGAIN
		}
		return n, nil
	}
}
