//go:build oruby_pure && unix

package socket

import (
	"net"
	"os"
	"syscall"
)

// socketPair is socketpair(2) of AF_UNIX as two connections.
func socketPair(socktype, protocol int) (conns [2]net.Conn, err error) {
	syscall.ForkLock.RLock()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, socktype, protocol)
	if err == nil {
		syscall.CloseOnExec(fds[0])
		syscall.CloseOnExec(fds[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return conns, err
	}
	for i, fd := range fds {
		f := os.NewFile(uintptr(fd), "socketpair")
		c, cerr := net.FileConn(f) // of a duplicate
		f.Close()
		if cerr != nil && err == nil {
			err = cerr
		}
		conns[i] = c
	}
	if err != nil {
		for _, c := range conns {
			if c != nil {
				c.Close()
			}
		}
	}
	return conns, err
}
