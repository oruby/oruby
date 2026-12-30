//go:build windows

package io

import (
	"context"
	"errors"
	"io"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	rt "github.com/oruby/oruby/rt"
	"golang.org/x/sys/windows"
)

// IO.select and non-blocking IO on Windows, as MRI's win32 select does it:
// a socket as Winsock's select says; a pipe is readable when PeekNamedPipe
// sees data or its writer is gone, a file or device always, a console when
// it has input events; anything else is writable. There is no exceptional
// condition.

func init() { platformInit = initSelect }

func initSelect(mrb *rt.MrbState, cIO rt.RClass) {
	mrb.KernelModule().DefineModuleFunction("select", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
		var argv [4]interface{}
		args := mrb.GetArgs().Slice()
		for i, arg := range args {
			argv[i] = arg
		}
		value, err := rt.Funcall(mrb, cIO.Value(), "select", argv[:len(args)]...)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return value
	}, mrb.ArgsArg(1, 3))
	cIO.DefineClassMethod("__poll", ioPoll, mrb.ArgsReq(4))
	cIO.DefineMethod("__oruby_wait_one", func(mrb *rt.MrbState, _ rt.Value) rt.MrbValue { return mrb.NilValue() }, mrb.ArgsReq(2))
	cIO.DefineMethod("__read_nonblock", ioReadNonblock, mrb.ArgsReq(1))
	cIO.DefineMethod("__write_nonblock", ioWriteNonblock, mrb.ArgsReq(1))
	cIO.DefineMethod("__nonblock", ioNonblock, mrb.ArgsReq(1))
	cIO.DefineMethod("__nonblock?", ioIsNonblock, mrb.ArgsNone())
	cIO.DefineMethod("__reader_gone?", ioReaderGone, mrb.ArgsNone())
	cIO.DefineMethod("__oruby_ioctl", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		return mrb.Raise(mrb.ClassGet("NotImplementedError"), "ioctl() function is unimplemented on this machine")
	}, mrb.ArgsReq(2))
}

func fdOf(mrb *rt.MrbState, self rt.Value) (int, bool) {
	if f, ok := mrb.Data(self).(*os.File); ok && f != nil {
		fd := RawFd(f)
		return fd, fd >= 0
	}
	if f, ok := mrb.Data(self).(interface{ Fd() uintptr }); ok {
		return int(f.Fd()), true
	}
	return -1, false
}

var procPeekNamedPipe = windows.NewLazySystemDLL("kernel32.dll").NewProc("PeekNamedPipe")

// pipeAvail: the bytes a pipe holds; eof when its writer is gone
func pipeAvail(h windows.Handle) (avail uint32, eof bool, err error) {
	r, _, e := procPeekNamedPipe.Call(uintptr(h), 0, 0, 0, uintptr(unsafe.Pointer(&avail)), 0)
	if r != 0 {
		return avail, false, nil
	}
	if errors.Is(e, windows.ERROR_BROKEN_PIPE) {
		return 0, true, nil
	}
	return 0, false, e
}

// readable reports whether a read of handle h would not wait
func readable(h windows.Handle) (bool, error) {
	t, err := windows.GetFileType(h)
	if err != nil && t == windows.FILE_TYPE_UNKNOWN {
		return false, syscall.EBADF
	}
	switch t {
	case windows.FILE_TYPE_PIPE:
		if IsSocket(uintptr(h)) { // a socket is a "pipe" to GetFileType
			return SocketReady(uintptr(h), false, 0)
		}
		avail, eof, err := pipeAvail(h)
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return false, nil // a write end: never readable
		}
		if err != nil {
			return false, err
		}
		return eof || avail > 0, nil
	case windows.FILE_TYPE_CHAR:
		var mode uint32
		if windows.GetConsoleMode(h, &mode) == nil {
			// a console input handle is signaled while it has input events
			ev, err := windows.WaitForSingleObject(h, 0)
			return err == nil && ev == windows.WAIT_OBJECT_0, nil
		}
	}
	return true, nil
}

// __poll(read_fds, write_fds, err_fds, timeout_ms) -> [ready_r_idx,
// ready_w_idx, ready_e_idx] or nil: checked in slices, as MRI's
// rb_w32_select, until one is ready or the time is up; a Ruby interrupt
// ends the wait
func ioPoll(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	a := mrb.GetArgs().Slice()
	timeout := int(a[3].Int64())
	deadline := time.Now().Add(time.Duration(timeout) * time.Millisecond)
	ctx := mrb.GoContext()
	slice := time.Millisecond
	for {
		res := [3][]int{{}, {}, {}}
		ready := 0
		for kind := 0; kind < 2; kind++ {
			if a[kind].IsNil() {
				continue
			}
			for i, v := range rt.RArraySlice(a[kind]) {
				h := windows.Handle(FdHandle(int(v.Int64()))) // a fileno: 0..2 are the std handles
				ok := true
				if kind == 0 {
					var err error
					if ok, err = readable(h); err != nil {
						if errors.Is(err, syscall.EBADF) || errors.Is(err, windows.ERROR_INVALID_HANDLE) {
							return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
						}
						return mrb.SysFail(err)
					}
				} else if _, err := windows.GetFileType(h); err != nil {
					return mrb.Raise(mrb.ClassGet("IOError"), "closed stream")
				} else if IsSocket(uintptr(h)) {
					var err error
					if ok, err = SocketReady(uintptr(h), true, 0); err != nil {
						return mrb.SysFail(err)
					}
				}
				if ok {
					res[kind] = append(res[kind], i)
					ready++
				}
			}
		}
		if ready > 0 {
			return mrb.Value([]interface{}{res[0], res[1], res[2]})
		}
		wait := slice
		if timeout >= 0 {
			left := time.Until(deadline)
			if left <= 0 {
				return mrb.NilValue()
			}
			if left < wait {
				wait = left
			}
		}
		mrb.Blocking(func() { time.Sleep(wait) })
		if err := interrupted(mrb, ctx); err != nil {
			return mrb.RaiseError(err)
		}
		if slice < readSlice/2 {
			slice *= 2
		}
	}
}

// nonblockModes: the handles set non-blocking; Windows pipes and files have
// no such mode, read_nonblock looks first instead
var nonblockModes sync.Map // fd -> bool

func ioNonblock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return mrb.NilValue()
	}
	if mrb.GetArgsFirst().Bool() {
		nonblockModes.Store(fd, true)
	} else {
		nonblockModes.Delete(fd)
	}
	return mrb.GetArgsFirst()
}

func ioIsNonblock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return rt.False
	}
	_, on := nonblockModes.Load(fd)
	return mrb.BoolValue(on)
}

// RecvNonblock reads what socket self has now into buf: 0 bytes at its end,
// wait when there is nothing yet
func RecvNonblock(mrb *rt.MrbState, self rt.Value, buf []byte) (n int, wait bool, err error) {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return 0, false, syscall.EBADF
	}
	if view := rbufView(mrb, self); len(view) > 0 {
		n = copy(buf, view)
		rbufTake(mrb, self, n)
		return n, false, nil
	}
	var from syscall.RawSockaddrAny
	n, err = SocketRecvfrom(uintptr(fd), buf, 0, &from)
	if errors.Is(err, windows.WSAEWOULDBLOCK) {
		return 0, true, nil
	}
	return max(n, 0), false, err
}

// SendNonblock writes what socket self takes of data now
func SendNonblock(mrb *rt.MrbState, self rt.Value, data []byte) (n int, wait bool, err error) {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return 0, false, syscall.EBADF
	}
	rbufDrop(mrb, self)
	if err := wbufFlush(mrb, self); err != nil {
		return 0, false, mapWriteErr(err)
	}
	n, err = SocketSend(uintptr(fd), data, 0)
	if errors.Is(err, windows.WSAEWOULDBLOCK) {
		return 0, true, nil
	}
	return max(n, 0), false, err
}

// __read_nonblock(maxlen) -> String, :wait_readable or nil at EOF: a pipe
// with nothing in it would wait (:wait_readable); a file or device reads
func ioReadNonblock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return RaiseIOError(mrb, "closed stream")
	}
	maxlen := int(mrb.GetArgsFirst().Int64())
	if sr := textFileReader(mrb, self); sr != nil && maxlen > 0 {
		b, err := sr.partialText(maxlen)
		if errors.Is(err, io.EOF) {
			return mrb.NilValue()
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return binaryStringValue(mrb, b)
	}
	// what ungetc pushed back or a read took ahead comes first (MRI)
	if view := rbufView(mrb, self); len(view) > 0 {
		if maxlen > len(view) {
			maxlen = len(view)
		}
		out := append([]byte(nil), view[:maxlen]...)
		rbufTake(mrb, self, maxlen)
		return binaryStringValue(mrb, out)
	}
	h := windows.Handle(fd)
	if IsSocket(uintptr(fd)) {
		// a socket (non-blocking, gem/socket): recv says when it would wait
		buf := make([]byte, maxlen)
		var from syscall.RawSockaddrAny
		n, err := SocketRecvfrom(uintptr(fd), buf, 0, &from)
		if errors.Is(err, windows.WSAEWOULDBLOCK) {
			return mrb.SymbolValue(mrb.Intern("wait_readable"))
		}
		if err != nil {
			return mrb.SysFail(err)
		}
		if n == 0 && maxlen > 0 {
			return mrb.NilValue()
		}
		return binaryStringValue(mrb, buf[:n])
	}
	if t, _ := windows.GetFileType(h); t == windows.FILE_TYPE_PIPE && maxlen > 0 {
		avail, eof, err := pipeAvail(h)
		if err != nil {
			return mrb.SysFail(err)
		}
		if eof {
			return mrb.NilValue()
		}
		if avail == 0 {
			return mrb.SymbolValue(mrb.Intern("wait_readable"))
		}
		if int(avail) < maxlen {
			maxlen = int(avail)
		}
	} else if ok, err := readable(h); err == nil && !ok {
		return mrb.SymbolValue(mrb.Intern("wait_readable"))
	}
	buf := make([]byte, maxlen)
	n, err := syscall.Read(syscall.Handle(h), buf)
	if errors.Is(err, windows.ERROR_BROKEN_PIPE) {
		return mrb.NilValue()
	}
	if err != nil {
		return mrb.SysFail(err)
	}
	if n == 0 && len(buf) > 0 {
		return mrb.NilValue()
	}
	return binaryStringValue(mrb, buf[:n])
}

// pipeWriteNowait is one write to a pipe in PIPE_NOWAIT mode, as MRI's
// rb_w32_write writes a non-blocking pipe: it takes what fits (n is 0 when
// the pipe is full) and does not wait. The pipe is back in PIPE_WAIT mode
// after it, for the IO's other writes.
// A write larger than the room in the pipe can still wait, so it is cut to
// the pipe's write quota first, as MRI does it.
func pipeWriteNowait(h windows.Handle, p []byte) (int, error) {
	if quota, ok := pipeWriteQuota(h); ok {
		if quota == 0 {
			return 0, nil
		}
		p = p[:min(len(p), quota)]
	}
	mode := uint32(windows.PIPE_NOWAIT)
	if err := windows.SetNamedPipeHandleState(h, &mode, nil, nil); err != nil {
		return syscall.Write(syscall.Handle(h), p)
	}
	n, err := syscall.Write(syscall.Handle(h), p)
	mode = windows.PIPE_WAIT
	_ = windows.SetNamedPipeHandleState(h, &mode, nil, nil)
	return n, err
}

// __reader_gone?: a pipe whose other end is closed (its state is
// FILE_PIPE_CLOSING_STATE); a write to it fails with EPIPE
func ioReaderGone(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return rt.False
	}
	h := windows.Handle(fd)
	if t, _ := windows.GetFileType(h); t != windows.FILE_TYPE_PIPE || IsSocket(uintptr(fd)) {
		return rt.False
	}
	info, ok := pipeLocalInfo(h)
	return mrb.BoolValue(ok && info[8] == 4) // NamedPipeState: FILE_PIPE_CLOSING_STATE
}

// pipeLocalInfo: FILE_PIPE_LOCAL_INFORMATION of pipe h, ten ULONGs
// (WriteQuotaAvailable is [7], NamedPipeState [8])
func pipeLocalInfo(h windows.Handle) ([10]uint32, bool) {
	const filePipeLocalInformation = 24
	var info [10]uint32
	var iosb windows.IO_STATUS_BLOCK
	err := windows.NtQueryInformationFile(h, &iosb, (*byte)(unsafe.Pointer(&info[0])), uint32(unsafe.Sizeof(info)), filePipeLocalInformation)
	return info, err == nil
}

// pipeWriteQuota: the bytes a write to pipe h takes now
// (FILE_PIPE_LOCAL_INFORMATION's WriteQuotaAvailable)
func pipeWriteQuota(h windows.Handle) (int, bool) {
	info, ok := pipeLocalInfo(h)
	return int(info[7]), ok
}

// __write_nonblock(str) -> Integer or :wait_writable: a socket's send, or a
// pipe's write of what fits (pipeWriteNowait); a file takes it whole
func ioWriteNonblock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fd, ok := fdOf(mrb, self)
	if !ok {
		return RaiseIOError(mrb, "closed stream")
	}
	data := mrb.GetArgsFirst().Bytes()
	rbufDrop(mrb, self)
	if err := wbufFlush(mrb, self); err != nil { // as MRI's write_nonblock
		return mrb.RaiseError(mapWriteErr(err))
	}
	if IsSocket(uintptr(fd)) {
		n, err := SocketSend(uintptr(fd), data, 0)
		if errors.Is(err, windows.WSAEWOULDBLOCK) {
			return mrb.SymbolValue(mrb.Intern("wait_writable"))
		}
		if err != nil {
			return mrb.SysFail(err)
		}
		return rt.Int(n)
	}
	if t, _ := windows.GetFileType(windows.Handle(fd)); t == windows.FILE_TYPE_PIPE {
		n, err := pipeWriteNowait(windows.Handle(fd), data)
		if err != nil {
			return mrb.SysFail(err)
		}
		if n == 0 {
			return mrb.SymbolValue(mrb.Intern("wait_writable"))
		}
		return rt.Int(n)
	}
	size := len(data)
	data = textWritten(mrb, self, data)
	n, err := syscall.Write(syscall.Handle(fd), data)
	if err != nil {
		return mrb.SysFail(err)
	}
	if n == len(data) {
		n = size
	}
	return rt.Int(n)
}

func waitStdin(*rt.MrbState, context.Context) error { return nil }
