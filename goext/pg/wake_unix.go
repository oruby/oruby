//go:build !windows

package pg

import "syscall"

// The wake pair behind PG::Connection#socket_io: a socket that becomes
// readable when there is something for the program to consume.

// wakePair is the socket Ruby waits on, and the one that wakes it.
func wakePair() (sock, wake int, err error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return -1, -1, err
	}
	_ = syscall.SetNonblock(fds[0], true)
	_ = syscall.SetNonblock(fds[1], true)
	return fds[0], fds[1], nil
}

func wakeSend(fd int)  { _, _ = syscall.Write(fd, []byte{1}) }
func wakeClose(fd int) { _ = syscall.Close(fd) }

// wakeDrain reads what woke fd.
func wakeDrain(fd int) {
	var buf [64]byte
	for {
		if n, _ := syscall.Read(fd, buf[:]); n <= 0 {
			return
		}
	}
}
