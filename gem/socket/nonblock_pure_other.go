//go:build oruby_pure && !unix

package socket

import (
	"errors"
	"net"
	"time"
)

var errWouldBlock = errors.New("would block")

func acceptNonblock(l net.Listener) (net.Conn, error) { return l.Accept() }

func readNonblock(c net.Conn, buf []byte) (int, error) { return c.Read(buf) }

func waitReadable(c net.Conn, d time.Duration) bool { return true }
func rawFd(c any) (int, bool)                       { return 0, false }
