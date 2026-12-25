//go:build oruby_pure

package socket

import (
	"errors"
	"net"
	"syscall"
	"time"

	rbio "github.com/oruby/oruby/gem/io"
)

// errWouldBlock is an accept or a read finding nothing ready.
var errWouldBlock = errors.New("would block")

// Go's sockets are overlapped ones it waits for: a call that must not wait
// asks Winsock's select first.

// ready waits up to d for c to have a connection, data or EOF.
func ready(c any, d time.Duration) (ok bool, err error) {
	sc, isConn := c.(syscall.Conn)
	if !isConn {
		return false, errors.ErrUnsupported
	}
	rc, err := sc.SyscallConn()
	if err != nil {
		return false, err
	}
	var opErr error
	if err := rc.Control(func(fd uintptr) { ok, opErr = rbio.SocketReady(fd, false, d) }); err != nil {
		return false, err
	}
	return ok, opErr
}

// acceptNonblock accepts a pending connection of l, or errWouldBlock.
func acceptNonblock(l net.Listener) (net.Conn, error) {
	if ok, err := ready(l, 0); err != nil {
		return nil, err
	} else if !ok {
		return nil, errWouldBlock
	}
	return l.Accept()
}

// readNonblock reads what c has, or errWouldBlock.
func readNonblock(c net.Conn, buf []byte) (int, error) {
	if ok, err := ready(c, 0); err != nil {
		return 0, err
	} else if !ok {
		return 0, errWouldBlock
	}
	return c.Read(buf)
}

// waitReadable waits up to d (forever when d < 0) for c to have data or EOF,
// in slices: a close from another thread ends it.
func waitReadable(c net.Conn, d time.Duration) bool {
	const slice = 100 * time.Millisecond
	deadline := time.Now().Add(d)
	for {
		wait := slice
		if d >= 0 {
			wait = max(0, min(slice, time.Until(deadline)))
		}
		if ok, err := ready(c, wait); err != nil || ok {
			return err == nil
		}
		if d >= 0 && !time.Now().Before(deadline) {
			return false
		}
	}
}

// rawFd is c's own handle, for IO.select and fileno.
func rawFd(c any) (int, bool) {
	sc, ok := c.(syscall.Conn)
	if !ok {
		return 0, false
	}
	rc, err := sc.SyscallConn()
	if err != nil {
		return 0, false
	}
	h := -1
	if rc.Control(func(f uintptr) { h = int(f) }) != nil || h < 0 {
		return 0, false
	}
	return h, true
}
