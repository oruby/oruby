//go:build !oruby_pure

package socket

import (
	"net"
	"syscall"
)

// posixIfFlags: Socket::Ifaddr#flags, Winsock's IFF_ values (Windows has
// no running flag)
func posixIfFlags(f net.Flags) int64 {
	var flags int64
	if f&net.FlagUp != 0 {
		flags |= syscall.IFF_UP
	}
	if f&net.FlagBroadcast != 0 {
		flags |= syscall.IFF_BROADCAST
	}
	if f&net.FlagLoopback != 0 {
		flags |= syscall.IFF_LOOPBACK
	}
	if f&net.FlagPointToPoint != 0 {
		flags |= syscall.IFF_POINTTOPOINT
	}
	if f&net.FlagMulticast != 0 {
		flags |= syscall.IFF_MULTICAST
	}
	return flags
}
