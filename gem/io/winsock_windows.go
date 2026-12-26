//go:build windows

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
	"golang.org/x/sys/windows"
)

// Winsock calls IO and the socket gem share on Windows, where a Ruby IO's
// descriptor can be a socket handle (gem/socket) and IO.select or
// read_nonblock must treat it as one.

var (
	ws2             = syscall.NewLazyDLL("ws2_32.dll")
	procSelect      = ws2.NewProc("select")
	procRecvfrom    = ws2.NewProc("recvfrom")
	procSend        = ws2.NewProc("send")
	procAccept      = ws2.NewProc("accept")
	procIoctlsocket = ws2.NewProc("ioctlsocket")
)

// Winsock's int results are 32 bits of the return register: compared as
// int32 (SOCKET_ERROR is -1); a SOCKET is the whole register
// (INVALID_SOCKET is ^0)
const (
	socketError   = -1
	invalidSocket = ^uintptr(0)
	fionbio       = 0x8004667e
	fdSetSize     = 64
)

// fdSet is Winsock's fd_set: a count and the sockets (not a bit set)
type fdSet struct {
	count uint32
	array [fdSetSize]syscall.Handle
}

type timeval struct{ sec, usec int32 }

// wsaError: the error of a failed call, from what Proc.Call took of
// GetLastError (WSAGetLastError) on its thread right after it
func wsaError(e error) error {
	if errno, ok := e.(syscall.Errno); ok && errno != 0 {
		return errno
	}
	return syscall.EINVAL
}

// IsSocket reports whether handle h is a socket: a "pipe" to GetFileType
// that GetNamedPipeInfo does not know, and getsockopt does. Winsock is
// asked last: with getsockopt on every handle, file I/O failed with EINVAL
// now and then (gem/nethttp tests). GetNamedPipeInfo alone is not enough,
// it fails on a pipe end without read access (stdout under sshd).
func IsSocket(h uintptr) bool {
	if t, _ := windows.GetFileType(windows.Handle(h)); t != windows.FILE_TYPE_PIPE {
		return false
	}
	var flags uint32
	if windows.GetNamedPipeInfo(windows.Handle(h), &flags, nil, nil, nil) == nil {
		return false
	}
	var typ int32
	l := int32(4)
	return syscall.Getsockopt(syscall.Handle(h), syscall.SOL_SOCKET, 0x1008 /* SO_TYPE */, (*byte)(unsafe.Pointer(&typ)), &l) == nil
}

// Kinds of handle fileKind tells apart
const (
	kindOther = iota
	kindPipe
	kindSocket
)

type handleKind struct {
	h    uintptr
	kind int
}

// fileKinds caches fileKind by *os.File (address): a socket is told from a
// pipe by a Winsock call, too dear for every read and write
var fileKinds sync.Map

// fileKind: whether f is a socket, a pipe or another kind of handle, and
// its handle (0 when f is closed)
func fileKind(f *os.File) (uintptr, int) {
	fd := RawFd(f)
	if fd < 0 {
		return 0, kindOther
	}
	h := uintptr(fd)
	key := uintptr(unsafe.Pointer(f))
	if v, ok := fileKinds.Load(key); ok && v.(handleKind).h == h {
		return h, v.(handleKind).kind
	}
	kind := kindOther
	if t, _ := windows.GetFileType(windows.Handle(h)); t == windows.FILE_TYPE_PIPE {
		kind = kindPipe
		if IsSocket(h) {
			kind = kindSocket
		}
	}
	if _, loaded := fileKinds.Swap(key, handleKind{h, kind}); !loaded {
		runtime.AddCleanup(f, func(k uintptr) { fileKinds.Delete(k) }, key)
	}
	return h, kind
}

// SocketReady waits up to d (0: a look) for socket h to be readable, or
// writable when write is set. A failed connect is ready for writing (it is
// in the exception set on Windows), so the caller's SO_ERROR sees it.
func SocketReady(h uintptr, write bool, d time.Duration) (bool, error) {
	var set, exc fdSet
	set.count, set.array[0] = 1, syscall.Handle(h)
	tv := timeval{int32(d / time.Second), int32(d % time.Second / time.Microsecond)}
	var r, w, e uintptr
	if write {
		exc.count, exc.array[0] = 1, syscall.Handle(h)
		w, e = uintptr(unsafe.Pointer(&set)), uintptr(unsafe.Pointer(&exc))
	} else {
		r = uintptr(unsafe.Pointer(&set))
	}
	n, _, err := procSelect.Call(0, r, w, e, uintptr(unsafe.Pointer(&tv)))
	if int32(n) == socketError {
		return false, wsaError(err)
	}
	return int32(n) > 0, nil
}

// SocketRecvfrom is recvfrom(2): n bytes and the sender's raw address
// (family 0 when the socket is connected)
func SocketRecvfrom(h uintptr, p []byte, flags int, from *syscall.RawSockaddrAny) (int, error) {
	var buf uintptr
	if len(p) > 0 {
		buf = uintptr(unsafe.Pointer(&p[0]))
	}
	l := int32(unsafe.Sizeof(*from))
	n, _, e := procRecvfrom.Call(h, buf, uintptr(len(p)), uintptr(flags), uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(&l)))
	if int32(n) == socketError {
		return 0, wsaError(e)
	}
	return int(int32(n)), nil
}

// SocketSend is send(2) on a connected socket
func SocketSend(h uintptr, p []byte, flags int) (int, error) {
	var buf uintptr
	if len(p) > 0 {
		buf = uintptr(unsafe.Pointer(&p[0]))
	}
	n, _, e := procSend.Call(h, buf, uintptr(len(p)), uintptr(flags))
	if int32(n) == socketError {
		return 0, wsaError(e)
	}
	return int(int32(n)), nil
}

// SocketAccept is accept(2): the new socket and the peer's raw address
func SocketAccept(h uintptr, from *syscall.RawSockaddrAny) (uintptr, error) {
	l := int32(unsafe.Sizeof(*from))
	s, _, e := procAccept.Call(h, uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(&l)))
	if s == invalidSocket {
		return 0, wsaError(e)
	}
	return s, nil
}

// SocketSetNonblock sets the socket's FIONBIO mode
func SocketSetNonblock(h uintptr, on bool) error {
	v := uint32(0)
	if on {
		v = 1
	}
	if r, _, e := procIoctlsocket.Call(h, fionbio, uintptr(unsafe.Pointer(&v))); int32(r) != 0 {
		return wsaError(e)
	}
	return nil
}

// socketRead is a read of a socket, with recv as MRI's rb_w32_read does it:
// ReadFile on a socket reports its errors as NTSTATUS codes made Win32
// ones, which lose Winsock's (ENOTCONN, ECONNRESET). The socket is
// non-blocking; a read that would block waits in slices for the socket to
// be readable, stopping for a signal or a deadline. ok is false for what
// is not a socket.
func socketRead(mrb *rt.MrbState, f *os.File, p []byte) (n int, ok bool, err error) {
	h, kind := fileKind(f)
	if kind != kindSocket {
		return 0, false, nil
	}
	ctx := mrb.GoContext()
	for {
		var from syscall.RawSockaddrAny
		n, err := SocketRecvfrom(h, p, 0, &from)
		if errors.Is(err, windows.WSAEMSGSIZE) {
			n, err = len(p), nil // a datagram cut to len(p), as read(2) does it
		}
		if errors.Is(err, windows.WSAEWOULDBLOCK) {
			if err := socketWait(mrb, ctx, h, false); err != nil {
				return 0, true, err
			}
			continue
		}
		if err != nil {
			return 0, true, err
		}
		if n == 0 && len(p) > 0 {
			return 0, true, io.EOF
		}
		return n, true, nil
	}
}

// socketWrite writes all of p to a socket with send (as socketRead reads)
func socketWrite(mrb *rt.MrbState, f *os.File, p []byte) (total int, ok bool, err error) {
	h, kind := fileKind(f)
	if kind != kindSocket {
		return 0, false, nil
	}
	ctx := mrb.GoContext()
	for total < len(p) {
		n, err := SocketSend(h, p[total:], 0)
		if errors.Is(err, windows.WSAEWOULDBLOCK) {
			if err := socketWait(mrb, ctx, h, true); err != nil {
				return total, true, err
			}
			continue
		}
		if err != nil {
			return total, true, err
		}
		total += n
	}
	return total, true, nil
}

// socketWait: one slice of waiting for h, then the interrupt check
func socketWait(mrb *rt.MrbState, ctx context.Context, h uintptr, write bool) error {
	var err error
	mrb.Blocking(func() { _, err = SocketReady(h, write, readSlice) })
	if err != nil {
		return err
	}
	return interrupted(mrb, ctx)
}

func isSocketFile(f *os.File) bool { return IsSocket(uintptr(RawFd(f))) }
