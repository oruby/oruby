//go:build oruby_pure && !unix

package socket

import (
	"net"
	"os"
	"path/filepath"
	"syscall"
)

// socketPair connects two sockets through a socket file: Windows has AF_UNIX
// stream sockets, but no socketpair.
func socketPair(socktype, protocol int) (conns [2]net.Conn, err error) {
	if socktype != 1 || protocol != 0 {
		return conns, syscall.EPROTONOSUPPORT
	}
	dir, err := os.MkdirTemp("", "orb")
	if err != nil {
		return conns, err
	}
	defer os.RemoveAll(dir)
	ln, err := net.Listen("unix", filepath.Join(dir, "s"))
	if err != nil {
		return conns, err
	}
	defer ln.Close()
	if conns[0], err = net.Dial("unix", ln.Addr().String()); err != nil {
		return conns, err
	}
	if conns[1], err = ln.Accept(); err != nil {
		conns[0].Close()
	}
	return conns, err
}
