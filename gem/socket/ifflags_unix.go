//go:build (darwin || linux || freebsd) && !oruby_pure

package socket

import (
	"net"
	"syscall"
)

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
		flags |= syscall.IFF_POINTOPOINT
	}
	if f&net.FlagMulticast != 0 {
		flags |= syscall.IFF_MULTICAST
	}
	if f&net.FlagRunning != 0 {
		flags |= syscall.IFF_RUNNING
	}
	return flags
}
