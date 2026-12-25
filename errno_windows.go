//go:build !oruby_pure

package oruby

// #include <errno.h>
import "C"

import "syscall"

// RubyErrno is the errno number Ruby's Errno classes have for a Go
// syscall.Errno. Windows calls fail with Win32 error codes, and Go invents
// values (1<<29 + n) for the POSIX names; Ruby's Errno classes (mruby-errno)
// carry the C runtime's numbers. Win32 codes map as MRI's win32.c errmap
// does; a code with no errno is EINVAL, as there.
func RubyErrno(e syscall.Errno) int {
	if n, ok := win32Errno[e]; ok {
		return n
	}
	// what MRI's rb_w32_map_errno does with a code it does not know (a raw
	// Win32 code would name an unrelated CRT errno: 123 is ENOPROTOOPT)
	return C.EINVAL
}

var win32Errno = map[syscall.Errno]int{
	// Go's invented values
	syscall.EPERM:           C.EPERM,
	syscall.ESRCH:           C.ESRCH,
	syscall.EINTR:           C.EINTR,
	syscall.EIO:             C.EIO,
	syscall.ENXIO:           C.ENXIO,
	syscall.E2BIG:           C.E2BIG,
	syscall.ENOEXEC:         C.ENOEXEC,
	syscall.EBADF:           C.EBADF,
	syscall.ECHILD:          C.ECHILD,
	syscall.EAGAIN:          C.EAGAIN,
	syscall.ENOMEM:          C.ENOMEM,
	syscall.EACCES:          C.EACCES,
	syscall.EFAULT:          C.EFAULT,
	syscall.EBUSY:           C.EBUSY,
	syscall.EEXIST:          C.EEXIST,
	syscall.EXDEV:           C.EXDEV,
	syscall.ENODEV:          C.ENODEV,
	syscall.EISDIR:          C.EISDIR,
	syscall.EINVAL:          C.EINVAL,
	syscall.ENFILE:          C.ENFILE,
	syscall.EMFILE:          C.EMFILE,
	syscall.ENOTTY:          C.ENOTTY,
	syscall.EFBIG:           C.EFBIG,
	syscall.ENOSPC:          C.ENOSPC,
	syscall.ESPIPE:          C.ESPIPE,
	syscall.EROFS:           C.EROFS,
	syscall.EMLINK:          C.EMLINK,
	syscall.EPIPE:           C.EPIPE,
	syscall.EDOM:            C.EDOM,
	syscall.ERANGE:          C.ERANGE,
	syscall.EDEADLK:         C.EDEADLK,
	syscall.ENAMETOOLONG:    C.ENAMETOOLONG,
	syscall.ENOLCK:          C.ENOLCK,
	syscall.ENOSYS:          C.ENOSYS,
	syscall.ENOTEMPTY:       C.ENOTEMPTY,
	syscall.EILSEQ:          C.EILSEQ,
	syscall.EADDRINUSE:      C.EADDRINUSE,
	syscall.EADDRNOTAVAIL:   C.EADDRNOTAVAIL,
	syscall.EAFNOSUPPORT:    C.EAFNOSUPPORT,
	syscall.EALREADY:        C.EALREADY,
	syscall.EBADMSG:         C.EBADMSG,
	syscall.ECANCELED:       C.ECANCELED,
	syscall.ECONNABORTED:    C.ECONNABORTED,
	syscall.ECONNREFUSED:    C.ECONNREFUSED,
	syscall.ECONNRESET:      C.ECONNRESET,
	syscall.EDESTADDRREQ:    C.EDESTADDRREQ,
	syscall.EHOSTUNREACH:    C.EHOSTUNREACH,
	syscall.EIDRM:           C.EIDRM,
	syscall.EINPROGRESS:     C.EINPROGRESS,
	syscall.EISCONN:         C.EISCONN,
	syscall.ELOOP:           C.ELOOP,
	syscall.EMSGSIZE:        C.EMSGSIZE,
	syscall.ENETDOWN:        C.ENETDOWN,
	syscall.ENETRESET:       C.ENETRESET,
	syscall.ENETUNREACH:     C.ENETUNREACH,
	syscall.ENOBUFS:         C.ENOBUFS,
	syscall.ENODATA:         C.ENODATA,
	syscall.ENOLINK:         C.ENOLINK,
	syscall.ENOMSG:          C.ENOMSG,
	syscall.ENOPROTOOPT:     C.ENOPROTOOPT,
	syscall.ENOSR:           C.ENOSR,
	syscall.ENOSTR:          C.ENOSTR,
	syscall.ENOTCONN:        C.ENOTCONN,
	syscall.ENOTRECOVERABLE: C.ENOTRECOVERABLE,
	syscall.ENOTSOCK:        C.ENOTSOCK,
	syscall.ENOTSUP:         C.ENOTSUP,
	syscall.EOPNOTSUPP:      C.EOPNOTSUPP,
	syscall.EOVERFLOW:       C.EOVERFLOW,
	syscall.EOWNERDEAD:      C.EOWNERDEAD,
	syscall.EPROTO:          C.EPROTO,
	syscall.EPROTONOSUPPORT: C.EPROTONOSUPPORT,
	syscall.EPROTOTYPE:      C.EPROTOTYPE,
	syscall.ETIME:           C.ETIME,
	syscall.ETIMEDOUT:       C.ETIMEDOUT,
	syscall.ETXTBSY:         C.ETXTBSY,
	syscall.EWOULDBLOCK:     C.EWOULDBLOCK,
	// Win32 and Winsock error codes (MRI's errmap)
	1:     C.EINVAL,          // ERROR_INVALID_FUNCTION
	2:     C.ENOENT,          // ERROR_FILE_NOT_FOUND
	3:     C.ENOENT,          // ERROR_PATH_NOT_FOUND
	4:     C.EMFILE,          // ERROR_TOO_MANY_OPEN_FILES
	5:     C.EACCES,          // ERROR_ACCESS_DENIED
	6:     C.EBADF,           // ERROR_INVALID_HANDLE
	7:     C.ENOMEM,          // ERROR_ARENA_TRASHED
	8:     C.ENOMEM,          // ERROR_NOT_ENOUGH_MEMORY
	9:     C.ENOMEM,          // ERROR_INVALID_BLOCK
	10:    C.E2BIG,           // ERROR_BAD_ENVIRONMENT
	11:    C.ENOEXEC,         // ERROR_BAD_FORMAT
	12:    C.EINVAL,          // ERROR_INVALID_ACCESS
	13:    C.EINVAL,          // ERROR_INVALID_DATA
	14:    C.ENOMEM,          // ERROR_OUTOFMEMORY
	15:    C.ENOENT,          // ERROR_INVALID_DRIVE
	16:    C.EACCES,          // ERROR_CURRENT_DIRECTORY
	17:    C.EXDEV,           // ERROR_NOT_SAME_DEVICE
	18:    C.ENOENT,          // ERROR_NO_MORE_FILES
	19:    C.EROFS,           // ERROR_WRITE_PROTECT
	20:    C.ENODEV,          // ERROR_BAD_UNIT
	21:    C.ENXIO,           // ERROR_NOT_READY
	22:    C.EACCES,          // ERROR_BAD_COMMAND
	23:    C.EACCES,          // ERROR_CRC
	24:    C.EACCES,          // ERROR_BAD_LENGTH
	25:    C.EIO,             // ERROR_SEEK
	26:    C.EACCES,          // ERROR_NOT_DOS_DISK
	27:    C.EACCES,          // ERROR_SECTOR_NOT_FOUND
	28:    C.EACCES,          // ERROR_OUT_OF_PAPER
	29:    C.EIO,             // ERROR_WRITE_FAULT
	30:    C.EIO,             // ERROR_READ_FAULT
	31:    C.EACCES,          // ERROR_GEN_FAILURE
	32:    C.EACCES,          // ERROR_SHARING_VIOLATION
	33:    C.EACCES,          // ERROR_LOCK_VIOLATION
	34:    C.EACCES,          // ERROR_WRONG_DISK
	36:    C.EACCES,          // ERROR_SHARING_BUFFER_EXCEEDED
	38:    C.EIO,             // ERROR_HANDLE_EOF
	39:    C.ENOSPC,          // ERROR_HANDLE_DISK_FULL
	50:    C.ENOTSUP,         // ERROR_NOT_SUPPORTED
	53:    C.ENOENT,          // ERROR_BAD_NETPATH
	65:    C.EACCES,          // ERROR_NETWORK_ACCESS_DENIED
	67:    C.ENOENT,          // ERROR_BAD_NET_NAME
	80:    C.EEXIST,          // ERROR_FILE_EXISTS
	82:    C.EACCES,          // ERROR_CANNOT_MAKE
	83:    C.EACCES,          // ERROR_FAIL_I24
	87:    C.EINVAL,          // ERROR_INVALID_PARAMETER
	89:    C.EAGAIN,          // ERROR_NO_PROC_SLOTS
	108:   C.EACCES,          // ERROR_DRIVE_LOCKED
	109:   C.EPIPE,           // ERROR_BROKEN_PIPE
	112:   C.ENOSPC,          // ERROR_DISK_FULL
	114:   C.EBADF,           // ERROR_INVALID_TARGET_HANDLE
	120:   C.ENOSYS,          // ERROR_CALL_NOT_IMPLEMENTED
	123:   C.ENOENT,          // ERROR_INVALID_NAME
	128:   C.ECHILD,          // ERROR_WAIT_NO_CHILDREN
	129:   C.ECHILD,          // ERROR_CHILD_NOT_COMPLETE
	130:   C.EBADF,           // ERROR_DIRECT_ACCESS_HANDLE
	131:   C.EINVAL,          // ERROR_NEGATIVE_SEEK
	132:   C.EACCES,          // ERROR_SEEK_ON_DEVICE
	145:   C.ENOTEMPTY,       // ERROR_DIR_NOT_EMPTY
	158:   C.EACCES,          // ERROR_NOT_LOCKED
	161:   C.ENOENT,          // ERROR_BAD_PATHNAME
	164:   C.EAGAIN,          // ERROR_MAX_THRDS_REACHED
	167:   C.EACCES,          // ERROR_LOCK_FAILED
	183:   C.EEXIST,          // ERROR_ALREADY_EXISTS
	193:   C.ENOEXEC,         // ERROR_BAD_EXE_FORMAT (MRI's spawn checks this itself)
	206:   C.ENOENT,          // ERROR_FILENAME_EXCED_RANGE
	215:   C.EAGAIN,          // ERROR_NESTING_NOT_ALLOWED
	216:   C.ENOEXEC,         // ERROR_EXE_MACHINE_TYPE_MISMATCH
	229:   C.EPIPE,           // ERROR_PIPE_LOCAL
	230:   C.EPIPE,           // ERROR_BAD_PIPE
	231:   C.EAGAIN,          // ERROR_PIPE_BUSY
	232:   C.EPIPE,           // ERROR_NO_DATA
	233:   C.EPIPE,           // ERROR_PIPE_NOT_CONNECTED
	267:   C.ENOTDIR,         // ERROR_DIRECTORY
	995:   C.EINTR,           // ERROR_OPERATION_ABORTED
	1816:  C.ENOMEM,          // ERROR_NOT_ENOUGH_QUOTA
	126:   C.ENOENT,          // ERROR_MOD_NOT_FOUND
	1314:  C.EACCES,          // ERROR_PRIVILEGE_NOT_HELD
	1921:  C.ELOOP,           // ERROR_CANT_RESOLVE_FILENAME
	10004: C.EINTR,           // WSAEINTR
	10009: C.EBADF,           // WSAEBADF
	10013: C.EACCES,          // WSAEACCES
	10014: C.EFAULT,          // WSAEFAULT
	10022: C.EINVAL,          // WSAEINVAL
	10024: C.EMFILE,          // WSAEMFILE
	10035: C.EWOULDBLOCK,     // WSAEWOULDBLOCK
	10036: C.EINPROGRESS,     // WSAEINPROGRESS
	10037: C.EALREADY,        // WSAEALREADY
	10038: C.ENOTSOCK,        // WSAENOTSOCK
	10039: C.EDESTADDRREQ,    // WSAEDESTADDRREQ
	10040: C.EMSGSIZE,        // WSAEMSGSIZE
	10041: C.EPROTOTYPE,      // WSAEPROTOTYPE
	10042: C.ENOPROTOOPT,     // WSAENOPROTOOPT
	10043: C.EPROTONOSUPPORT, // WSAEPROTONOSUPPORT
	10045: C.EOPNOTSUPP,      // WSAEOPNOTSUPP
	10047: C.EAFNOSUPPORT,    // WSAEAFNOSUPPORT
	10048: C.EADDRINUSE,      // WSAEADDRINUSE
	10049: C.EADDRNOTAVAIL,   // WSAEADDRNOTAVAIL
	10050: C.ENETDOWN,        // WSAENETDOWN
	10051: C.ENETUNREACH,     // WSAENETUNREACH
	10052: C.ENETRESET,       // WSAENETRESET
	10053: C.ECONNABORTED,    // WSAECONNABORTED
	10054: C.ECONNRESET,      // WSAECONNRESET
	10055: C.ENOBUFS,         // WSAENOBUFS
	10056: C.EISCONN,         // WSAEISCONN
	10057: C.ENOTCONN,        // WSAENOTCONN
	10060: C.ETIMEDOUT,       // WSAETIMEDOUT
	10061: C.ECONNREFUSED,    // WSAECONNREFUSED
	10062: C.ELOOP,           // WSAELOOP
	10063: C.ENAMETOOLONG,    // WSAENAMETOOLONG
	10065: C.EHOSTUNREACH,    // WSAEHOSTUNREACH
	10066: C.ENOTEMPTY,       // WSAENOTEMPTY
}
