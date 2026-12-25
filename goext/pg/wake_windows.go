package pg

import (
	"sync"
	"syscall"

	rbio "github.com/oruby/oruby/gem/io"
	"golang.org/x/sys/windows"
)

// The wake pair behind PG::Connection#socket_io: a socket that becomes
// readable when there is something for the program to consume. Windows has no
// socketpair, so these are two UDP sockets on the loopback, each connected to
// the other: neither takes a datagram from anyone else.

var wsaStart = sync.OnceValue(func() error {
	var data windows.WSAData
	return windows.WSAStartup(0x202, &data)
})

// wakePair is the socket Ruby waits on, and the one that wakes it.
func wakePair() (sock, wake int, err error) {
	if err := wsaStart(); err != nil {
		return -1, -1, err
	}
	var h [2]windows.Handle
	var addrs [2]windows.Sockaddr
	open := 0
	defer func() {
		if err != nil {
			for _, s := range h[:open] {
				_ = windows.Closesocket(s)
			}
		}
	}()
	for i := range h {
		h[i], err = windows.WSASocket(windows.AF_INET, windows.SOCK_DGRAM, windows.IPPROTO_UDP, nil, 0,
			windows.WSA_FLAG_OVERLAPPED|windows.WSA_FLAG_NO_HANDLE_INHERIT)
		if err != nil {
			return -1, -1, err
		}
		open++
		if err = windows.Bind(h[i], &windows.SockaddrInet4{Addr: [4]byte{127, 0, 0, 1}}); err != nil {
			return -1, -1, err
		}
		if addrs[i], err = windows.Getsockname(h[i]); err != nil {
			return -1, -1, err
		}
	}
	for i := range h {
		if err = windows.Connect(h[i], addrs[1-i]); err != nil {
			return -1, -1, err
		}
		if err = rbio.SocketSetNonblock(uintptr(h[i]), true); err != nil {
			return -1, -1, err
		}
	}
	return int(h[0]), int(h[1]), nil
}

func wakeSend(fd int)  { _, _ = rbio.SocketSend(uintptr(fd), []byte{1}, 0) }
func wakeClose(fd int) { _ = windows.Closesocket(windows.Handle(fd)) }

// wakeDrain reads what woke fd.
func wakeDrain(fd int) {
	var buf [64]byte
	var from syscall.RawSockaddrAny
	for {
		if n, err := rbio.SocketRecvfrom(uintptr(fd), buf[:], 0, &from); n <= 0 || err != nil {
			return
		}
	}
}
