package nethttp

import (
	"errors"
	"io"
	"net"
	"os"
	"sync/atomic"
	"syscall"
	"time"

	rio "github.com/oruby/oruby/gem/io"
	"golang.org/x/sys/windows"
)

// socketConn: a net.Conn over a Ruby socket's SOCKET handle. Go's net
// cannot take one on Windows (net.FileConn), and a duplicate of the handle
// cannot join Go's completion port (the Ruby IO over it has), so the conn
// calls Winsock itself on the non-blocking socket, waiting in short slices
// for its deadlines. The Ruby IO owns the socket: Close leaves it open.
func socketConn(fd int) (net.Conn, error) {
	if !rio.IsSocket(uintptr(fd)) {
		return nil, syscall.ENOTSOCK
	}
	return &winsockConn{h: uintptr(fd)}, nil
}

type winsockConn struct {
	h      uintptr
	closed atomic.Bool
	rd, wd atomic.Pointer[time.Time]
}

// wait: until the socket is ready, the deadline passes or Close
func (c *winsockConn) wait(write bool, deadline *atomic.Pointer[time.Time]) error {
	for {
		if c.closed.Load() {
			return net.ErrClosed
		}
		slice := 100 * time.Millisecond
		if d := deadline.Load(); d != nil && !d.IsZero() {
			left := time.Until(*d)
			if left <= 0 {
				return os.ErrDeadlineExceeded
			}
			slice = min(slice, left)
		}
		ready, err := rio.SocketReady(c.h, write, slice)
		if err != nil || ready {
			return err
		}
	}
}

func (c *winsockConn) Read(p []byte) (int, error) {
	for {
		if c.closed.Load() {
			return 0, net.ErrClosed
		}
		var from syscall.RawSockaddrAny
		n, err := rio.SocketRecvfrom(c.h, p, 0, &from)
		if errors.Is(err, windows.WSAEWOULDBLOCK) {
			if err := c.wait(false, &c.rd); err != nil {
				return 0, err
			}
			continue
		}
		if err != nil {
			return 0, err
		}
		if n == 0 && len(p) > 0 {
			return 0, io.EOF
		}
		return n, nil
	}
}

func (c *winsockConn) Write(p []byte) (int, error) {
	total := 0
	for total < len(p) {
		if c.closed.Load() {
			return total, net.ErrClosed
		}
		n, err := rio.SocketSend(c.h, p[total:], 0)
		if errors.Is(err, windows.WSAEWOULDBLOCK) {
			if err := c.wait(true, &c.wd); err != nil {
				return total, err
			}
			continue
		}
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

func (c *winsockConn) Close() error {
	c.closed.Store(true)
	return nil
}

func (c *winsockConn) addr(get func(syscall.Handle) (syscall.Sockaddr, error)) net.Addr {
	sa, err := get(syscall.Handle(c.h))
	if err != nil {
		return nil
	}
	switch a := sa.(type) {
	case *syscall.SockaddrInet4:
		return &net.TCPAddr{IP: net.IP(a.Addr[:]).To16(), Port: a.Port}
	case *syscall.SockaddrInet6:
		return &net.TCPAddr{IP: net.IP(a.Addr[:]), Port: a.Port}
	case *syscall.SockaddrUnix:
		return &net.UnixAddr{Name: a.Name, Net: "unix"}
	}
	return nil
}

func (c *winsockConn) LocalAddr() net.Addr  { return c.addr(syscall.Getsockname) }
func (c *winsockConn) RemoteAddr() net.Addr { return c.addr(syscall.Getpeername) }

func (c *winsockConn) SetDeadline(t time.Time) error {
	c.rd.Store(&t)
	c.wd.Store(&t)
	return nil
}

func (c *winsockConn) SetReadDeadline(t time.Time) error  { c.rd.Store(&t); return nil }
func (c *winsockConn) SetWriteDeadline(t time.Time) error { c.wd.Store(&t); return nil }
