//go:build oruby_pure && unix

package socket

import (
	"errors"
	"net"
	"os"
	"syscall"
	"time"
)

// errWouldBlock is accept(2) or read(2) finding nothing ready.
var errWouldBlock = errors.New("would block")

// rawOnce runs f once on c's descriptor, without waiting for readiness: the
// nonblocking call MRI's accept_nonblock and read_nonblock make.
func rawOnce(c any, f func(fd int) error) error {
	sc, ok := c.(syscall.Conn)
	if !ok {
		return errors.ErrUnsupported
	}
	rc, err := sc.SyscallConn()
	if err != nil {
		return err
	}
	// Control, not Read: a listener's RawConn supports only Control, and
	// the descriptor is nonblocking already
	var opErr error
	if err := rc.Control(func(fd uintptr) { opErr = f(int(fd)) }); err != nil {
		return err
	}
	if opErr == syscall.EAGAIN || opErr == syscall.EWOULDBLOCK {
		return errWouldBlock
	}
	return opErr
}

// acceptNonblock accepts a pending connection of l, or errWouldBlock.
func acceptNonblock(l net.Listener) (net.Conn, error) {
	var nfd int
	err := rawOnce(l, func(fd int) error {
		var e error
		nfd, _, e = syscall.Accept(fd)
		return e
	})
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(nfd)
	f := os.NewFile(uintptr(nfd), "socket")
	defer f.Close()
	return net.FileConn(f)
}

// readNonblock reads what c has, or errWouldBlock; 0 bytes and nil is EOF.
func readNonblock(c net.Conn, buf []byte) (int, error) {
	var n int
	err := rawOnce(c, func(fd int) error {
		var e error
		n, e = syscall.Read(fd, buf)
		return e
	})
	if n < 0 {
		n = 0
	}
	return n, err
}

// waitReadable waits up to d (forever when d < 0) for c to have data or
// EOF. A peek decides, since an edge-triggered poller does not signal data
// left from an earlier read.
func waitReadable(c net.Conn, d time.Duration) bool {
	sc, ok := c.(syscall.Conn)
	if !ok {
		return true
	}
	rc, err := sc.SyscallConn()
	if err != nil {
		return true
	}
	if d >= 0 {
		_ = c.SetReadDeadline(time.Now().Add(d))
		defer c.SetReadDeadline(time.Time{})
	}
	var b [1]byte
	err = rc.Read(func(fd uintptr) bool {
		_, _, e := syscall.Recvfrom(int(fd), b[:], syscall.MSG_PEEK)
		return e != syscall.EAGAIN && e != syscall.EWOULDBLOCK
	})
	return err == nil
}

// rawFd is c's own descriptor, for IO.select and fileno. Not File(): its dup
// shares the file description, and the os.File may set it blocking, which
// would stall the listener's nonblocking accept(2).
func rawFd(c any) (int, bool) {
	sc, ok := c.(syscall.Conn)
	if !ok {
		return 0, false
	}
	rc, err := sc.SyscallConn()
	if err != nil {
		return 0, false
	}
	fd := -1
	if rc.Control(func(f uintptr) { fd = int(f) }) != nil || fd < 0 {
		return 0, false
	}
	return fd, true
}
