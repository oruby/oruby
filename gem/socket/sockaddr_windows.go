//go:build !oruby_pure

package socket

import "encoding/binary"

// Winsock's sockaddr layout (a 16-bit family, no length byte, as Linux) and
// getaddrinfo/getnameinfo codes: EAI_ values are WSA error codes
const (
	unixPathOffset = 2
	unixPathMax    = 108
	unixFullSize   = true
	eaiFamily      = 10047 // WSAEAFNOSUPPORT
	eaiNoname      = 11001 // WSAHOST_NOT_FOUND
	eaiService     = 10109 // WSATYPE_NOT_FOUND
	niDgram        = 0x10
	niNumericHost  = 0x2
	niNumericServ  = 0x8
)

func putFamily(b []byte, family, _ int) { binary.LittleEndian.PutUint16(b, uint16(family)) }

func getFamily(b []byte) int { return int(binary.LittleEndian.Uint16(b)) }
