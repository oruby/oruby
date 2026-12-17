//go:build unix

package nethttp

import (
	"net"
	"os"
	"syscall"
)

// socketConn: a net.Conn over a dup(2) of a Ruby socket's descriptor
func socketConn(fd int) (net.Conn, error) {
	dupFd, err := syscall.Dup(fd)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(dupFd), "openssl-tls")
	conn, err := net.FileConn(f)
	_ = f.Close()
	return conn, err
}
