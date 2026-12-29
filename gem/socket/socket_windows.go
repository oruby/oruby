package socket

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"github.com/oruby/oruby"
	rio "github.com/oruby/oruby/gem/io"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
	"golang.org/x/sys/windows"
)

// The system call primitives of socket.rb on Winsock. A socket's fileno is
// its SOCKET handle, as in MRI. Sockets are overlapped (an IO over one
// reads and writes through Go's poller) and non-blocking (FIONBIO), so a
// primitive that would block waits in waitFd, where an interrupt or a
// Timeout can stop it.

func hnd(fd int) syscall.Handle { return syscall.Handle(uintptr(fd)) }

// wsaErrnos: Winsock's errors as the errnos socket.go and the Errno
// classes know (Go's Windows errnos for the POSIX names)
var wsaErrnos = map[syscall.Errno]syscall.Errno{
	10004: syscall.EINTR, 10009: syscall.EBADF, 10013: syscall.EACCES, 10014: syscall.EFAULT,
	10022: syscall.EINVAL, 10024: syscall.EMFILE, 10035: syscall.EWOULDBLOCK, 10036: syscall.EINPROGRESS,
	10037: syscall.EALREADY, 10038: syscall.ENOTSOCK, 10039: syscall.EDESTADDRREQ, 10040: syscall.EMSGSIZE,
	10041: syscall.EPROTOTYPE, 10042: syscall.ENOPROTOOPT, 10043: syscall.EPROTONOSUPPORT,
	10044: syscall.ESOCKTNOSUPPORT, 10045: syscall.EOPNOTSUPP, 10046: syscall.EPFNOSUPPORT,
	10047: syscall.EAFNOSUPPORT, 10048: syscall.EADDRINUSE, 10049: syscall.EADDRNOTAVAIL,
	10050: syscall.ENETDOWN, 10051: syscall.ENETUNREACH, 10052: syscall.ENETRESET,
	10053: syscall.ECONNABORTED, 10054: syscall.ECONNRESET, 10055: syscall.ENOBUFS, 10056: syscall.EISCONN,
	10057: syscall.ENOTCONN, 10058: syscall.ESHUTDOWN, 10060: syscall.ETIMEDOUT, 10061: syscall.ECONNREFUSED,
	10063: syscall.ENAMETOOLONG, 10064: syscall.EHOSTDOWN, 10065: syscall.EHOSTUNREACH,
}

// wsaErr: err with a Winsock code as its errno
func wsaErr(err error) error {
	var e syscall.Errno
	if errors.As(err, &e) {
		if m, ok := wsaErrnos[e]; ok {
			return m
		}
	}
	return err
}

// waitFd blocks until the socket is ready for reading (write=false) or
// writing, looking in slices for a signal or a deadline in between
func waitFd(mrb *oruby.MrbState, fd int, write bool) error {
	ctx := mrb.GoContext()
	for {
		var ready bool
		var err error
		mrb.Blocking(func() { ready, err = rio.SocketReady(uintptr(fd), write, 100*time.Millisecond) })
		if err != nil {
			return wsaErr(err)
		}
		if ready {
			return nil
		}
		if err := mrb.CheckSignals(); err != nil {
			return err
		}
		if ctx.Err() != nil {
			if err := mrb.ContextErr(ctx); err != nil {
				return err
			}
			return oruby.ERuntimeError("interrupted")
		}
	}
}

func isAgain(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, windows.WSAEWOULDBLOCK)
}

// newSocket: an overlapped, non-inherited socket
func newSocket(family, typ, proto int) (syscall.Handle, error) {
	h, err := windows.WSASocket(int32(family), int32(typ), int32(proto), nil, 0,
		windows.WSA_FLAG_OVERLAPPED|windows.WSA_FLAG_NO_HANDLE_INHERIT)
	if err != nil {
		return 0, wsaErr(err)
	}
	return syscall.Handle(h), nil
}

func sysSocket(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	h, err := newSocket(int(a[0].Int64()), int(a[1].Int64()), int(a[2].Int64()))
	if err != nil {
		return sysErr(mrb, err, "", "socket(2)")
	}
	if err := rio.SocketSetNonblock(uintptr(h), true); err != nil {
		syscall.Closesocket(h)
		return sysErr(mrb, wsaErr(err), "", "socket(2)")
	}
	return rt.Integer(int(h))
}

func sysBind(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	sa, exc := saArg(mrb, a[1])
	if exc != nil {
		return exc
	}
	if err := syscall.Bind(hnd(fdArg(a[0])), sa); err != nil {
		return sysErr(mrb, wsaErr(err), "", callFor("bind(2)", a, 2))
	}
	return rt.Integer(0)
}

func sysConnect(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	sa, exc := saArg(mrb, a[1])
	if exc != nil {
		return exc
	}
	nonblock := a[2].Bool()
	fd := fdArg(a[0])
	err := wsaErr(syscall.Connect(hnd(fd), sa))
	if err == nil {
		return rt.Integer(0)
	}
	// a non-blocking connect under way is WSAEWOULDBLOCK, and asked again
	// WSAEALREADY or (older Windows) WSAEINVAL, as MRI's rb_w32_connect sees
	if isAgain(err) {
		err = syscall.EINPROGRESS
	}
	if nonblock {
		return sysErr(mrb, err, "w", callFor("connect(2)", a, 3))
	}
	if errors.Is(err, syscall.EINPROGRESS) || errors.Is(err, syscall.EALREADY) {
		if err := waitFd(mrb, fd, true); err != nil {
			return sysErr(mrb, err, "", callFor("connect(2)", a, 3))
		}
		n, gerr := getsockoptInt(hnd(fd), syscall.SOL_SOCKET, 0x1007 /* SO_ERROR */)
		if gerr != nil {
			return sysErr(mrb, wsaErr(gerr), "", callFor("connect(2)", a, 3))
		}
		if n != 0 {
			return sysErr(mrb, wsaErr(syscall.Errno(n)), "", callFor("connect(2)", a, 3))
		}
		return rt.Integer(0)
	}
	return sysErr(mrb, err, "", callFor("connect(2)", a, 3))
}

func getsockoptInt(h syscall.Handle, level, opt int) (int, error) {
	var v int32
	l := int32(4)
	err := syscall.Getsockopt(h, int32(level), int32(opt), (*byte)(unsafe.Pointer(&v)), &l)
	return int(v), err
}

func sysListen(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	if err := syscall.Listen(hnd(fdArg(a[0])), int(a[1].Int64())); err != nil {
		return sysErr(mrb, wsaErr(err), "", "listen(2)")
	}
	return rt.Integer(0)
}

// rawSockaddr: the address recvfrom or accept filled in (nil: none)
func rawSockaddr(rsa *syscall.RawSockaddrAny) syscall.Sockaddr {
	if rsa.Addr.Family == syscall.AF_UNIX {
		// Go names an unbound AF_UNIX peer "@" (Linux's abstract names)
		pp := (*syscall.RawSockaddrUnix)(unsafe.Pointer(rsa))
		n := 0
		for n < len(pp.Path) && pp.Path[n] != 0 {
			n++
		}
		return &syscall.SockaddrUnix{Name: string(unsafe.Slice((*byte)(unsafe.Pointer(&pp.Path[0])), n))}
	}
	sa, err := rsa.Sockaddr()
	if err != nil {
		return nil
	}
	return sa
}

func unixName(sa syscall.Sockaddr) syscall.Sockaddr {
	if u, ok := sa.(*syscall.SockaddrUnix); ok && u.Name == "@" {
		return &syscall.SockaddrUnix{}
	}
	return sa
}

func sysAccept(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	fd := fdArg(a[0])
	for {
		var rsa syscall.RawSockaddrAny
		nh, err := rio.SocketAccept(uintptr(fd), &rsa)
		if err != nil {
			err = wsaErr(err)
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			if isAgain(err) && !a[1].Bool() {
				if werr := waitFd(mrb, fd, false); werr != nil {
					return sysErr(mrb, werr, "", "accept(2)")
				}
				continue
			}
			if a[1].Bool() {
				return sysErr(mrb, err, "r", "accept(2)")
			}
			return sysErr(mrb, err, "", "accept(2)")
		}
		_ = windows.SetHandleInformation(windows.Handle(nh), windows.HANDLE_FLAG_INHERIT, 0)
		_ = rio.SocketSetNonblock(nh, true)
		sa := rawSockaddr(&rsa)
		if sa == nil {
			sa = &syscall.SockaddrUnix{}
		}
		return mrb.Value([]interface{}{int(nh), binStr(mrb, sockaddrToBytes(sa))})
	}
}

// sysGetsockname: an unbound socket has no name to Winsock (WSAEINVAL);
// MRI's rb_w32_getsockname gives the zero address of its family then, as
// POSIX getsockname does
func sysGetsockname(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	h := hnd(fdArg(mrb.GetArgsFirst()))
	sa, err := syscall.Getsockname(h)
	if errors.Is(err, windows.WSAEINVAL) {
		switch socketFamily(h) {
		case syscall.AF_INET:
			sa, err = &syscall.SockaddrInet4{}, nil
		case syscall.AF_INET6:
			sa, err = &syscall.SockaddrInet6{}, nil
		case syscall.AF_UNIX:
			sa, err = &syscall.SockaddrUnix{}, nil
		}
	}
	if err != nil {
		return sysErr(mrb, wsaErr(err), "", "getsockname(2)")
	}
	return binStr(mrb, sockaddrToBytes(unixName(sa)))
}

// socketFamily: the address family h was made with (-1: unknown)
func socketFamily(h syscall.Handle) int {
	var info windows.WSAProtocolInfo
	l := int32(unsafe.Sizeof(info))
	if syscall.Getsockopt(h, 0xffff, 0x2005 /* SO_PROTOCOL_INFOW */, (*byte)(unsafe.Pointer(&info)), &l) != nil {
		return -1
	}
	return int(info.AddressFamily)
}

// unbound reports whether h has no local address yet
func unbound(h syscall.Handle) bool {
	_, err := syscall.Getsockname(h)
	return errors.Is(err, windows.WSAEINVAL)
}

func sysGetpeername(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	sa, err := syscall.Getpeername(hnd(fdArg(mrb.GetArgsFirst())))
	if err != nil {
		return sysErr(mrb, wsaErr(err), "", "getpeername(2)")
	}
	return binStr(mrb, sockaddrToBytes(unixName(sa)))
}

func sysSetsockopt(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	data, err := rb.Bytes(mrb, a[3])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	var p *byte
	if len(data) > 0 {
		p = &data[0]
	}
	if err := syscall.Setsockopt(hnd(fdArg(a[0])), int32(a[1].Int64()), int32(a[2].Int64()), p, int32(len(data))); err != nil {
		return sysErr(mrb, wsaErr(err), "", "setsockopt(2)")
	}
	return rt.Integer(0)
}

func sysGetsockopt(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	buf := make([]byte, 256)
	l := int32(len(buf))
	if err := syscall.Getsockopt(hnd(fdArg(a[0])), int32(a[1].Int64()), int32(a[2].Int64()), &buf[0], &l); err != nil {
		return sysErr(mrb, wsaErr(err), "", "getsockopt(2)")
	}
	return binStr(mrb, buf[:l])
}

func sysShutdown(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	if err := syscall.Shutdown(hnd(fdArg(a[0])), int(a[1].Int64())); err != nil {
		return sysErr(mrb, wsaErr(err), "", "shutdown(2)")
	}
	return rt.Integer(0)
}

// send(fd, data, flags, dest_sockaddr_or_nil)
func sysSend(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	data, err := rb.Bytes(mrb, a[1])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	flags := int(a[2].Int64())
	dontwait := flags&msgDontwait != 0
	flags &^= msgDontwait
	var to syscall.Sockaddr
	if !a[3].IsNil() {
		sa, exc := saArg(mrb, a[3])
		if exc != nil {
			return exc
		}
		to = sa
	}
	fd := fdArg(a[0])
	for {
		var n int
		if to == nil {
			n, err = rio.SocketSend(uintptr(fd), data, flags)
		} else {
			err = windows.Sendto(windows.Handle(fd), data, flags, xsysSockaddr(to))
			n = len(data)
		}
		if err != nil {
			err = wsaErr(err)
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			if isAgain(err) && !dontwait {
				if werr := waitFd(mrb, fd, true); werr != nil {
					return sysErr(mrb, werr, "", sendCall(a))
				}
				continue
			}
			return sysErr(mrb, err, "w", sendCall(a))
		}
		return rt.Integer(n)
	}
}

// xsysSockaddr: sa for x/sys/windows (syscall.Sendto is a stub on Windows)
func xsysSockaddr(sa syscall.Sockaddr) windows.Sockaddr {
	switch a := sa.(type) {
	case *syscall.SockaddrInet4:
		return &windows.SockaddrInet4{Port: a.Port, Addr: a.Addr}
	case *syscall.SockaddrInet6:
		return &windows.SockaddrInet6{Port: a.Port, ZoneId: a.ZoneId, Addr: a.Addr}
	case *syscall.SockaddrUnix:
		return &windows.SockaddrUnix{Name: a.Name}
	}
	return nil
}

// recv(fd, maxlen, flags, nonblock) -> [data, sockaddr or nil, n]
func sysRecv(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	fd := fdArg(a[0])
	maxlen := int(a[1].Int64())
	if maxlen < 0 {
		return rb.Raise(mrb, "ArgumentError", "negative buffer size (or size too big)")
	}
	flags := int(a[2].Int64()) &^ msgDontwait
	buf := make([]byte, maxlen)
	for {
		var rsa syscall.RawSockaddrAny
		n, err := rio.SocketRecvfrom(uintptr(fd), buf, flags, &rsa)
		if errors.Is(err, windows.WSAEMSGSIZE) {
			n, err = len(buf), nil // a datagram cut to maxlen, as recvfrom(2) does it
		}
		if errors.Is(err, windows.WSAEINVAL) && !a[3].Bool() && unbound(hnd(fd)) {
			// nothing can reach an unbound socket: POSIX recv waits
			if werr := waitUnbound(mrb, hnd(fd)); werr != nil {
				return sysErr(mrb, werr, "", recvCall(a))
			}
			continue
		}
		if err != nil {
			err = wsaErr(err)
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			if isAgain(err) && !a[3].Bool() {
				if werr := waitFd(mrb, fd, false); werr != nil {
					return sysErr(mrb, werr, "", recvCall(a))
				}
				continue
			}
			if a[3].Bool() {
				return sysErr(mrb, err, "r", recvCall(a))
			}
			return sysErr(mrb, err, "", recvCall(a))
		}
		from := rawSockaddr(&rsa)
		if u, ok := from.(*syscall.SockaddrUnix); from == nil || ok && u.Name == "" {
			// Windows names no sender on a unix stream socket; POSIX
			// recvfrom gives the peer's address there
			if peer, err := syscall.Getpeername(hnd(fd)); err == nil {
				if _, unix := peer.(*syscall.SockaddrUnix); unix {
					from = unixName(peer)
				}
			}
		}
		sa := oruby.Nil
		if from != nil {
			sa = binStr(mrb, sockaddrToBytes(from))
		}
		return mrb.Value([]interface{}{binStr(mrb, buf[:n]), sa, n})
	}
}

// waitUnbound waits in slices, as a recv on an unbound socket does, until
// the socket is bound (by another thread) or an interrupt stops it
func waitUnbound(mrb *oruby.MrbState, h syscall.Handle) error {
	ctx := mrb.GoContext()
	for unbound(h) {
		mrb.Blocking(func() { time.Sleep(100 * time.Millisecond) })
		if err := mrb.CheckSignals(); err != nil {
			return err
		}
		if ctx.Err() != nil {
			if err := mrb.ContextErr(ctx); err != nil {
				return err
			}
			return oruby.ERuntimeError("interrupted")
		}
	}
	return nil
}

// sysSocketpair: Winsock has no socketpair, so a pair is connected over
// loopback as MRI's rb_w32_socketpair does it (AF_UNIX through a socket
// file in the temp folder, which is gone once both ends are connected)
func sysSocketpair(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	family, typ, proto := int(a[0].Int64()), int(a[1].Int64()), int(a[2].Int64())
	var fds [2]syscall.Handle
	var err error
	if typ == syscall.SOCK_DGRAM && family != syscall.AF_UNIX {
		fds, err = dgramPair(family, proto)
	} else {
		fds, err = streamPair(family, typ, proto)
	}
	if err != nil {
		return sysErr(mrb, wsaErr(err), "", "socketpair(2)")
	}
	for _, h := range fds {
		_ = rio.SocketSetNonblock(uintptr(h), true)
	}
	return mrb.Value([]int{int(fds[0]), int(fds[1])})
}

func loopback(family int) syscall.Sockaddr {
	if family == syscall.AF_INET6 {
		return &syscall.SockaddrInet6{Addr: [16]byte{15: 1}}
	}
	return &syscall.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}
}

func streamPair(family, typ, proto int) (fds [2]syscall.Handle, err error) {
	if family == syscall.AF_UNSPEC {
		family = syscall.AF_INET
	}
	var addr syscall.Sockaddr
	var path string
	if family == syscall.AF_UNIX {
		b := make([]byte, 8)
		_, _ = rand.Read(b)
		path = filepath.Join(os.TempDir(), "oruby-sp-"+hex.EncodeToString(b))
		addr = &syscall.SockaddrUnix{Name: path}
		proto = 0
	} else {
		addr = loopback(family)
	}
	l, err := newSocket(family, typ, proto)
	if err != nil {
		return fds, err
	}
	defer syscall.Closesocket(l)
	if path != "" {
		defer os.Remove(path)
	}
	if err = syscall.Bind(l, addr); err != nil {
		return fds, err
	}
	if err = syscall.Listen(l, 1); err != nil {
		return fds, err
	}
	if path == "" {
		if addr, err = syscall.Getsockname(l); err != nil {
			return fds, err
		}
	}
	c, err := newSocket(family, typ, proto)
	if err != nil {
		return fds, err
	}
	if err = syscall.Connect(c, addr); err != nil {
		syscall.Closesocket(c)
		return fds, err
	}
	var rsa syscall.RawSockaddrAny
	s, err := rio.SocketAccept(uintptr(l), &rsa)
	if err != nil {
		syscall.Closesocket(c)
		return fds, err
	}
	_ = windows.SetHandleInformation(windows.Handle(s), windows.HANDLE_FLAG_INHERIT, 0)
	// the accepted end first, as MRI's rb_w32_socketpair
	return [2]syscall.Handle{syscall.Handle(s), c}, nil
}

func dgramPair(family, proto int) (fds [2]syscall.Handle, err error) {
	if family == syscall.AF_UNSPEC {
		family = syscall.AF_INET
	}
	var addrs [2]syscall.Sockaddr
	for i := range fds {
		if fds[i], err = newSocket(family, syscall.SOCK_DGRAM, proto); err == nil {
			if err = syscall.Bind(fds[i], loopback(family)); err == nil {
				addrs[i], err = syscall.Getsockname(fds[i])
			}
		}
		if err != nil {
			for _, h := range fds[:i+1] {
				if h != 0 {
					syscall.Closesocket(h)
				}
			}
			return fds, err
		}
	}
	for i := range fds {
		if err = syscall.Connect(fds[i], addrs[1-i]); err != nil {
			syscall.Closesocket(fds[0])
			syscall.Closesocket(fds[1])
			return fds, err
		}
	}
	return fds, nil
}

// send_io and recv_io pass descriptors, which Windows sockets cannot
func sysSendIO(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	return mrb.Raise(mrb.ClassGet("NotImplementedError"), "send_io() function is unimplemented on this machine")
}

func sysRecvIO(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	return mrb.Raise(mrb.ClassGet("NotImplementedError"), "recv_io() function is unimplemented on this machine")
}

func sysSetNonblock(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	if err := rio.SocketSetNonblock(uintptr(a[0].Int64()), a[1].Bool()); err != nil {
		return mrb.RaiseError(wsaErr(err))
	}
	return mrb.NilValue()
}

// servicesFile: Windows keeps the services database with the hosts file
func servicesFile() string {
	return filepath.Join(os.Getenv("SystemRoot"), "System32", "drivers", "etc", "services")
}

// platformInit: Winsock has no control messages (no SCM_RIGHTS), and MRI
// defines no Socket::AncillaryData there
func platformInit(mrb *oruby.MrbState, sock oruby.RClass) {
	if sock.ConstDefinedAt("AncillaryData") {
		_, _ = rt.Funcall(mrb, sock.Value(), "remove_const", mrb.SymbolValue(mrb.Intern("AncillaryData")))
	}
}
