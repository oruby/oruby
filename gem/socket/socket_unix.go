//go:build darwin || linux || freebsd

package socket

import (
	"context"
	"errors"
	"syscall"
	"unsafe"

	"github.com/oruby/oruby"
	rio "github.com/oruby/oruby/gem/io"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
	"golang.org/x/sys/unix"
)

// The system call primitives of socket.rb on POSIX descriptors.

// waitFd blocks until fd is ready for reading (write=false) or writing.
// Sockets are non-blocking (as in Ruby 3+), blocking calls wait here.
func waitFd(mrb *oruby.MrbState, fd int, write bool) error {
	ev := int16(unix.POLLIN)
	if write {
		ev = unix.POLLOUT
	}
	ctx := mrb.GoContext()
	for {
		events, interrupted, err := pollSocket(mrb, unix.PollFd{Fd: int32(fd), Events: ev}, ctx)
		if err != nil && !errors.Is(err, syscall.EINTR) {
			return err
		}
		if interrupted || err != nil || events == 0 {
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
		if err != nil {
			continue
		}
		if events&unix.POLLNVAL != 0 {
			return errClosed
		}
		if events != 0 {
			return nil
		}
	}
}

// pollSocket lets a Ruby interrupt wake the kernel wait immediately. A
// separate pipe per wait keeps concurrent waits and their wakeups independent.
func pollSocket(mrb *oruby.MrbState, socket unix.PollFd, ctx context.Context) (int16, bool, error) {
	var err error
	fd, finish := rio.PollWakeFD(mrb, ctx)
	if finish == nil {
		// Keep waiting for the socket even when the process is out of FDs.
		fds := [1]unix.PollFd{socket}
		mrb.Blocking(func() { _, err = unix.Poll(fds[:], 100) })
		return fds[0].Revents, false, err
	}
	woken, finished := false, false
	done := func() {
		if !finished {
			finished, woken = true, finish()
		}
	}
	defer done() // also when Blocking raises (Thread#kill)
	fds := [2]unix.PollFd{socket, {Fd: int32(fd), Events: unix.POLLIN}}
	mrb.Blocking(func() {
		for {
			var n int
			// Some kernels don't wake poll when another thread closes
			// the socket. Recheck the descriptor at the old interval.
			n, err = unix.Poll(fds[:], 100)
			if n != 0 || err != nil {
				return
			}
		}
	})
	done()
	return fds[0].Revents, woken, err
}

func isAgain(err error) bool {
	return errors.Is(err, syscall.EAGAIN) || errors.Is(err, syscall.EWOULDBLOCK)
}

func sysSocket(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	fd, err := syscall.Socket(int(a[0].Int64()), int(a[1].Int64()), int(a[2].Int64()))
	if err != nil {
		return sysErr(mrb, err, "", "socket(2)")
	}
	syscall.CloseOnExec(fd)
	syscall.SetNonblock(fd, true)
	return rt.Integer(fd)
}

func sysBind(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	sa, exc := saArg(mrb, a[1])
	if exc != nil {
		return exc
	}
	if err := syscall.Bind(fdArg(a[0]), sa); err != nil {
		return sysErr(mrb, err, "", callFor("bind(2)", a, 2))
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
	err := syscall.Connect(fd, sa)
	for errors.Is(err, syscall.EINTR) {
		err = syscall.Connect(fd, sa)
	}
	if err == nil {
		return rt.Integer(0)
	}
	if nonblock {
		return sysErr(mrb, err, "w", callFor("connect(2)", a, 3))
	}
	if errors.Is(err, syscall.EINPROGRESS) || errors.Is(err, syscall.EALREADY) {
		if err := waitFd(mrb, fd, true); err != nil {
			return sysErr(mrb, err, "", callFor("connect(2)", a, 3))
		}
		n, gerr := syscall.GetsockoptInt(fd, syscall.SOL_SOCKET, syscall.SO_ERROR)
		if gerr != nil {
			return sysErr(mrb, gerr, "", callFor("connect(2)", a, 3))
		}
		if n != 0 {
			return sysErr(mrb, syscall.Errno(n), "", callFor("connect(2)", a, 3))
		}
		return rt.Integer(0)
	}
	return sysErr(mrb, err, "", callFor("connect(2)", a, 3))
}

func sysListen(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	if err := syscall.Listen(fdArg(a[0]), int(a[1].Int64())); err != nil {
		return sysErr(mrb, err, "", "listen(2)")
	}
	return rt.Integer(0)
}

func sysAccept(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	fd := fdArg(a[0])
	for {
		nfd, sa, err := syscall.Accept(fd)
		if err != nil {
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
		syscall.CloseOnExec(nfd)
		syscall.SetNonblock(nfd, true)
		var sab []byte
		if sa != nil {
			sab = sockaddrToBytes(sa)
		} else {
			sab = sockaddrToBytes(&syscall.SockaddrUnix{})
		}
		return mrb.Value([]interface{}{nfd, binStr(mrb, sab)})
	}
}

func sysGetsockname(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	sa, err := syscall.Getsockname(fdArg(mrb.GetArgsFirst()))
	if err != nil {
		return sysErr(mrb, err, "", "getsockname(2)")
	}
	return binStr(mrb, sockaddrToBytes(sa))
}

func sysGetpeername(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	sa, err := syscall.Getpeername(fdArg(mrb.GetArgsFirst()))
	if err != nil {
		return sysErr(mrb, err, "", "getpeername(2)")
	}
	return binStr(mrb, sockaddrToBytes(sa))
}

func sysSetsockopt(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	data, err := rb.Bytes(mrb, a[3])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	var p unsafe.Pointer
	if len(data) > 0 {
		p = unsafe.Pointer(&data[0])
	}
	_, _, e := syscall.Syscall6(syscall.SYS_SETSOCKOPT, uintptr(fdArg(a[0])), uintptr(a[1].Int64()), uintptr(a[2].Int64()),
		uintptr(p), uintptr(len(data)), 0)
	if e != 0 {
		return sysErr(mrb, e, "", "setsockopt(2)")
	}
	return rt.Integer(0)
}

func sysGetsockopt(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	buf := make([]byte, 256)
	l := uint32(len(buf))
	_, _, e := syscall.Syscall6(syscall.SYS_GETSOCKOPT, uintptr(fdArg(a[0])), uintptr(a[1].Int64()), uintptr(a[2].Int64()),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&l)), 0)
	if e != 0 {
		return sysErr(mrb, e, "", "getsockopt(2)")
	}
	return binStr(mrb, buf[:l])
}

func sysShutdown(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	if err := syscall.Shutdown(fdArg(a[0]), int(a[1].Int64())); err != nil {
		return sysErr(mrb, err, "", "shutdown(2)")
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
	var to syscall.Sockaddr
	if !a[3].IsNil() {
		sa, exc := saArg(mrb, a[3])
		if exc != nil {
			return exc
		}
		to = sa
	}
	for {
		var n int
		if to == nil {
			n, err = syscall.SendmsgN(fdArg(a[0]), data, nil, nil, flags)
		} else {
			err = syscall.Sendto(fdArg(a[0]), data, flags, to)
			n = len(data)
		}
		if err != nil {
			if errors.Is(err, syscall.EINTR) {
				continue
			}
			if isAgain(err) && flags&syscall.MSG_DONTWAIT == 0 {
				if werr := waitFd(mrb, fdArg(a[0]), true); werr != nil {
					return sysErr(mrb, werr, "", sendCall(a))
				}
				continue
			}
			return sysErr(mrb, err, "w", sendCall(a))
		}
		return rt.Integer(n)
	}
}

// recv(fd, maxlen, flags, nonblock) -> [data, sockaddr or nil]
func sysRecv(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	fd := fdArg(a[0])
	maxlen := int(a[1].Int64())
	if maxlen < 0 {
		return rb.Raise(mrb, "ArgumentError", "negative buffer size (or size too big)")
	}
	buf := make([]byte, maxlen)
	for {
		n, from, err := syscall.Recvfrom(fd, buf, int(a[2].Int64()))
		if err != nil {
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
		sa := oruby.Nil
		if from != nil {
			sa = binStr(mrb, sockaddrToBytes(from))
		}
		return mrb.Value([]interface{}{binStr(mrb, buf[:n]), sa, n})
	}
}

func sysSocketpair(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	fds, err := syscall.Socketpair(int(a[0].Int64()), int(a[1].Int64()), int(a[2].Int64()))
	if err != nil {
		return sysErr(mrb, err, "", "socketpair(2)")
	}
	syscall.CloseOnExec(fds[0])
	syscall.CloseOnExec(fds[1])
	syscall.SetNonblock(fds[0], true)
	syscall.SetNonblock(fds[1], true)
	return mrb.Value([]int{fds[0], fds[1]})
}

func sysSendIO(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	oob := syscall.UnixRights(fdArg(a[1]))
	if err := syscall.Sendmsg(fdArg(a[0]), []byte{0}, oob, nil, 0); err != nil {
		return sysErr(mrb, err, "", "sendmsg(2)")
	}
	return mrb.NilValue()
}

func sysRecvIO(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	buf := make([]byte, 1)
	oob := make([]byte, syscall.CmsgSpace(4))
	fd := fdArg(mrb.GetArgsFirst())
	_, oobn, _, _, err := syscall.Recvmsg(fd, buf, oob, 0)
	for err != nil && (isAgain(err) || errors.Is(err, syscall.EINTR)) {
		if werr := waitFd(mrb, fd, false); werr != nil {
			return sysErr(mrb, werr, "", "recvmsg(2)")
		}
		_, oobn, _, _, err = syscall.Recvmsg(fd, buf, oob, 0)
	}
	if err != nil {
		return sysErr(mrb, err, "", "recvmsg(2)")
	}
	msgs, err := syscall.ParseSocketControlMessage(oob[:oobn])
	if err != nil || len(msgs) == 0 {
		return mrb.Raise(rb.ClassPath(mrb, "SocketError"), "file descriptor was not passed")
	}
	fds, err := syscall.ParseUnixRights(&msgs[0])
	if err != nil || len(fds) == 0 {
		return mrb.Raise(rb.ClassPath(mrb, "SocketError"), "file descriptor was not passed")
	}
	syscall.CloseOnExec(fds[0])
	return rt.Integer(fds[0])
}

func sysSetNonblock(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	a := mrb.GetArgs().Slice()
	if err := syscall.SetNonblock(int(a[0].Int64()), a[1].Bool()); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.NilValue()
}

// servicesFile: the services database serviceName reads
func servicesFile() string { return "/etc/services" }

// platformInit: what socket.rb defines that the platform lacks (nothing)
func platformInit(*oruby.MrbState, oruby.RClass) {}
