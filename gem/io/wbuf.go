//go:build !oruby_pure

package io

import (
	"errors"
	"io"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"

	rt "github.com/oruby/oruby/rt"
)

// The write buffer of an IO, as MRI's io.c keeps one (wbuf): a write of a
// buffered IO is held until the buffer is full, and goes out at once at the
// next operation on the IO (a read, seek, pos, flush, close, ...), when
// sync is set, before a child process starts, and at exit. A write is then
// a copy, not a system call.
//
// Buffered, as in MRI: regular files, devices that are not terminals
// (/dev/null, NUL) and STDOUT when it is no terminal. Not: terminals (MRI
// flushes them at each newline), pipes, sockets and STDERR (sync in MRI),
// and an IO set sync. sync = false asks for it on any file but a terminal.
//
// The buffer of an IO is kept by the object's address (mruby does not move
// objects); while it holds bytes the object is a GC root, so the address
// stays its own. At most wbufMaxPending IOs hold bytes at once: a program
// that drops written files without closing them (MRI's GC flushes and
// closes those) gets them written out, and released, from there.

const (
	wbufSize       = 8192
	wbufMaxPending = 64
)

type wbufKey struct {
	mrb *rt.MrbState
	obj uintptr
}

type wbuf struct {
	self rt.Value
	buf  []byte
}

var wbufs = struct {
	sync.Mutex
	m map[wbufKey]*wbuf
}{m: map[wbufKey]*wbuf{}}

// wbufPending counts the IOs holding bytes: none, and a flush point costs
// nothing
var wbufPending atomic.Int32

func init() {
	rt.SetIOFlusher(func(mrb *rt.MrbState, all bool) {
		if all {
			_ = wbufFlushAll(mrb)
			return
		}
		for _, gv := range [...]string{"$stdout", "$stderr"} {
			if v := mrb.GetGV(gv); v.Type() == rt.MrbTTCData {
				_ = wbufFlush(mrb, v)
			}
		}
	})
}

// wbufKinds caches, by *os.File (address), whether a file is buffered by
// default and whether sync = false may buffer it; wbufForget drops it when
// a reopen changes what the file is
type wbufKind struct{ byDefault, may bool }

var wbufKinds sync.Map

func wbufForget(f *os.File) {
	wbufKinds.Delete(uintptr(unsafe.Pointer(f)))
}

// fileKindOf: f of self. Terminals and STDERR are never buffered (MRI
// writes a terminal out at each newline), nor a file not open for writing
// (its write fails at once: IOError); regular files, devices and STDOUT
// are by default; pipes and sockets only with sync = false.
func fileKindOf(mrb *rt.MrbState, self rt.Value, f *os.File) wbufKind {
	key := uintptr(unsafe.Pointer(f))
	if v, ok := wbufKinds.Load(key); ok {
		return v.(wbufKind)
	}
	var k wbufKind
	idx := stdIdx(f)
	if idx != 2 && !platformIsatty(f) && rubyWritable(mrb, self) {
		k.may = true
		if idx == 1 {
			k.byDefault = true
		} else if fi, err := f.Stat(); err == nil {
			m := fi.Mode()
			k.byDefault = m.IsRegular() || m&os.ModeCharDevice != 0
		}
	}
	if _, loaded := wbufKinds.LoadOrStore(key, k); !loaded {
		runtime.AddCleanup(f, func(k uintptr) { wbufKinds.Delete(k) }, key)
	}
	return k
}

// stdIdx: which standard stream f is (0, 1, 2), or -1
// ioFrozen: self is frozen (the flag, read without a call into mruby)
func ioFrozen(self rt.Value) bool { return self.Frozen() }

func stdIdx(f *os.File) int {
	if i := StdIndex(f); i >= 0 {
		return i
	}
	if runtime.GOOS != "windows" {
		if fd := RawFd(f); fd >= 0 && fd <= 2 {
			return fd
		}
	}
	return -1
}

// wbufBuffered: whether a write of self (to w) is buffered
func wbufBuffered(mrb *rt.MrbState, self rt.Value, w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok || f == nil {
		return false
	}
	sync := mrb.IVGet(self, ioSymsOf(mrb).sync)
	if sync.IsNil() {
		return fileKindOf(mrb, self, f).byDefault
	}
	return !sync.Bool() && fileKindOf(mrb, self, f).may
}

// wbufWrite holds parts for self (buffered) and writes out what does not
// fit; written: the bytes taken
func wbufWrite(mrb *rt.MrbState, self rt.Value, w io.Writer, parts [][]byte, total int) (int, error) {
	key := wbufKey{mrb, self.Ptr()}
	wbufs.Lock()
	b := wbufs.m[key]
	wbufs.Unlock()
	if b != nil && len(b.buf)+total > wbufSize {
		if err := wbufFlush(mrb, self); err != nil {
			return 0, err
		}
		b = nil
	}
	if total >= wbufSize {
		// as MRI: what a buffer would not hold goes straight out
		iw := interruptibleWriter(mrb, w)
		n := 0
		for _, p := range parts {
			m, err := iw.Write(p)
			n += m
			if err != nil {
				return n, err
			}
		}
		return n, nil
	}
	if b == nil {
		if int(wbufPending.Load()) >= wbufMaxPending {
			if err := wbufFlushAll(mrb); err != nil {
				return 0, err
			}
		}
		b = &wbuf{self: self, buf: (*wbufPool.Get().(*[]byte))[:0]}
		mrb.GCRegister(self)
		wbufs.Lock()
		wbufs.m[key] = b
		wbufs.Unlock()
		wbufPending.Add(1)
	}
	for _, p := range parts {
		b.buf = append(b.buf, p...)
	}
	return total, nil
}

// wbufHas: self holds unwritten bytes
func wbufHas(mrb *rt.MrbState, self rt.Value) bool {
	if wbufPending.Load() == 0 {
		return false
	}
	wbufs.Lock()
	defer wbufs.Unlock()
	return wbufs.m[wbufKey{mrb, self.Ptr()}] != nil
}

// wbufFlush writes out what self holds
func wbufFlush(mrb *rt.MrbState, self rt.Value) error {
	if wbufPending.Load() == 0 {
		return nil
	}
	key := wbufKey{mrb, self.Ptr()}
	wbufs.Lock()
	b := wbufs.m[key]
	if b != nil {
		delete(wbufs.m, key)
	}
	wbufs.Unlock()
	if b == nil {
		return nil
	}
	w, ok := mrb.Data(b.self).(io.Writer)
	if ok && w != nil && len(b.buf) > 0 {
		n, err := interruptibleWriter(mrb, w).Write(b.buf)
		if err != nil && !errors.Is(err, os.ErrClosed) {
			// what was not written stays, as MRI's wbuf: a later flush or
			// close fails again (EPIPE); close lets go of it then
			wbufs.Lock()
			if cur := wbufs.m[key]; cur != nil {
				// another thread wrote meanwhile: its bytes go after these
				cur.buf = append(append(make([]byte, 0, len(b.buf)-n+len(cur.buf)), b.buf[n:]...), cur.buf...)
				wbufs.Unlock()
				wbufRelease(mrb, b)
				return err
			}
			b.buf = b.buf[n:]
			wbufs.m[key] = b
			wbufs.Unlock()
			return err
		}
	}
	wbufRelease(mrb, b)
	return nil
}

// wbufPool keeps buffers that were written out: an IO that writes and
// reads in turn does not make a new one each time
var wbufPool = sync.Pool{New: func() any { b := make([]byte, 0, wbufSize); return &b }}

// wbufRelease: b is out of the registry and written (or dropped)
func wbufRelease(mrb *rt.MrbState, b *wbuf) {
	wbufPending.Add(-1)
	mrb.GCUnregister(b.self)
	if cap(b.buf) == wbufSize {
		buf := b.buf[:0]
		wbufPool.Put(&buf)
	}
	b.buf = nil
}

// wbufDiscard lets go of what self holds (close after a failed flush)
func wbufDiscard(mrb *rt.MrbState, self rt.Value) {
	if wbufPending.Load() == 0 {
		return
	}
	key := wbufKey{mrb, self.Ptr()}
	wbufs.Lock()
	b := wbufs.m[key]
	delete(wbufs.m, key)
	wbufs.Unlock()
	if b != nil {
		wbufRelease(mrb, b)
	}
}

// WbufFlush writes out what the IO self holds in its write buffer (gem/io/file:
// truncate, size, flock, reopen)
func WbufFlush(mrb *rt.MrbState, self rt.Value) error {
	return mapWriteErr(wbufFlush(mrb, self))
}

// WbufForget: f is reopened onto another file; whether it is buffered is
// asked again
func WbufForget(f *os.File) { wbufForget(f) }

// wbufFlushAll writes out every IO of mrb (exit, a child starting): the
// first error
func wbufFlushAll(mrb *rt.MrbState) error {
	if wbufPending.Load() == 0 {
		return nil
	}
	var selves []rt.Value
	wbufs.Lock()
	for k, b := range wbufs.m {
		if k.mrb == mrb {
			selves = append(selves, b.self)
		}
	}
	wbufs.Unlock()
	var first error
	for _, s := range selves {
		if err := wbufFlush(mrb, s); err != nil && first == nil && !errors.Is(err, os.ErrClosed) {
			first = err
		}
	}
	return first
}
