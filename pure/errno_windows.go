package pure

import (
	"syscall"
	"unicode"
	"unicode/utf8"
)

// osErrno is the errno a Win32 or Winsock error code stands for, by MRI's
// win32.c errmap (as the cgo build's errno_windows.go): Go has the POSIX
// names as values of its own, but ENOENT is ERROR_FILE_NOT_FOUND and ENOTDIR
// ERROR_PATH_NOT_FOUND, which MRI reports as ENOENT.
func osErrno(e syscall.Errno) syscall.Errno {
	if n, ok := win32Errno[e]; ok {
		return n
	}
	return e
}

// osStrerror is MRI's message for code there: the C library's for a POSIX
// errno, Windows' own for a socket's.
func osStrerror(code int64) (string, bool) {
	e := syscall.Errno(code)
	switch e {
	case syscall.ENOENT:
		return "No such file or directory", true
	case syscall.ENOTDIR:
		return "Not a directory", true
	}
	if wsa, ok := winsockCode[e]; ok {
		return wsa.Error(), true
	}
	if e < syscall.APPLICATION_ERROR {
		return "", false
	}
	s := e.Error()
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:], true
}

// winsockCode are the errnos only sockets have, by the code whose text is
// their message.
var winsockCode = func() map[syscall.Errno]syscall.Errno {
	m := map[syscall.Errno]syscall.Errno{}
	for code, e := range win32Errno {
		if code > 10035 && code < 10062 || code == 10065 {
			m[e] = code
		}
	}
	return m
}()

var win32Errno = map[syscall.Errno]syscall.Errno{
	1:     syscall.EINVAL,          // ERROR_INVALID_FUNCTION
	2:     syscall.ENOENT,          // ERROR_FILE_NOT_FOUND
	3:     syscall.ENOENT,          // ERROR_PATH_NOT_FOUND
	4:     syscall.EMFILE,          // ERROR_TOO_MANY_OPEN_FILES
	5:     syscall.EACCES,          // ERROR_ACCESS_DENIED
	6:     syscall.EBADF,           // ERROR_INVALID_HANDLE
	7:     syscall.ENOMEM,          // ERROR_ARENA_TRASHED
	8:     syscall.ENOMEM,          // ERROR_NOT_ENOUGH_MEMORY
	9:     syscall.ENOMEM,          // ERROR_INVALID_BLOCK
	10:    syscall.E2BIG,           // ERROR_BAD_ENVIRONMENT
	11:    syscall.ENOEXEC,         // ERROR_BAD_FORMAT
	12:    syscall.EINVAL,          // ERROR_INVALID_ACCESS
	13:    syscall.EINVAL,          // ERROR_INVALID_DATA
	14:    syscall.ENOMEM,          // ERROR_OUTOFMEMORY
	15:    syscall.ENOENT,          // ERROR_INVALID_DRIVE
	16:    syscall.EACCES,          // ERROR_CURRENT_DIRECTORY
	17:    syscall.EXDEV,           // ERROR_NOT_SAME_DEVICE
	18:    syscall.ENOENT,          // ERROR_NO_MORE_FILES
	19:    syscall.EROFS,           // ERROR_WRITE_PROTECT
	20:    syscall.ENODEV,          // ERROR_BAD_UNIT
	21:    syscall.ENXIO,           // ERROR_NOT_READY
	22:    syscall.EACCES,          // ERROR_BAD_COMMAND
	23:    syscall.EACCES,          // ERROR_CRC
	24:    syscall.EACCES,          // ERROR_BAD_LENGTH
	25:    syscall.EIO,             // ERROR_SEEK
	26:    syscall.EACCES,          // ERROR_NOT_DOS_DISK
	27:    syscall.EACCES,          // ERROR_SECTOR_NOT_FOUND
	28:    syscall.EACCES,          // ERROR_OUT_OF_PAPER
	29:    syscall.EIO,             // ERROR_WRITE_FAULT
	30:    syscall.EIO,             // ERROR_READ_FAULT
	31:    syscall.EACCES,          // ERROR_GEN_FAILURE
	32:    syscall.EACCES,          // ERROR_SHARING_VIOLATION
	33:    syscall.EACCES,          // ERROR_LOCK_VIOLATION
	34:    syscall.EACCES,          // ERROR_WRONG_DISK
	36:    syscall.EACCES,          // ERROR_SHARING_BUFFER_EXCEEDED
	38:    syscall.EIO,             // ERROR_HANDLE_EOF
	39:    syscall.ENOSPC,          // ERROR_HANDLE_DISK_FULL
	50:    syscall.ENOTSUP,         // ERROR_NOT_SUPPORTED
	53:    syscall.ENOENT,          // ERROR_BAD_NETPATH
	65:    syscall.EACCES,          // ERROR_NETWORK_ACCESS_DENIED
	67:    syscall.ENOENT,          // ERROR_BAD_NET_NAME
	80:    syscall.EEXIST,          // ERROR_FILE_EXISTS
	82:    syscall.EACCES,          // ERROR_CANNOT_MAKE
	83:    syscall.EACCES,          // ERROR_FAIL_I24
	87:    syscall.EINVAL,          // ERROR_INVALID_PARAMETER
	89:    syscall.EAGAIN,          // ERROR_NO_PROC_SLOTS
	108:   syscall.EACCES,          // ERROR_DRIVE_LOCKED
	109:   syscall.EPIPE,           // ERROR_BROKEN_PIPE
	112:   syscall.ENOSPC,          // ERROR_DISK_FULL
	114:   syscall.EBADF,           // ERROR_INVALID_TARGET_HANDLE
	120:   syscall.ENOSYS,          // ERROR_CALL_NOT_IMPLEMENTED
	123:   syscall.ENOENT,          // ERROR_INVALID_NAME
	128:   syscall.ECHILD,          // ERROR_WAIT_NO_CHILDREN
	129:   syscall.ECHILD,          // ERROR_CHILD_NOT_COMPLETE
	130:   syscall.EBADF,           // ERROR_DIRECT_ACCESS_HANDLE
	131:   syscall.EINVAL,          // ERROR_NEGATIVE_SEEK
	132:   syscall.EACCES,          // ERROR_SEEK_ON_DEVICE
	145:   syscall.ENOTEMPTY,       // ERROR_DIR_NOT_EMPTY
	158:   syscall.EACCES,          // ERROR_NOT_LOCKED
	161:   syscall.ENOENT,          // ERROR_BAD_PATHNAME
	164:   syscall.EAGAIN,          // ERROR_MAX_THRDS_REACHED
	167:   syscall.EACCES,          // ERROR_LOCK_FAILED
	183:   syscall.EEXIST,          // ERROR_ALREADY_EXISTS
	193:   syscall.ENOEXEC,         // ERROR_BAD_EXE_FORMAT (MRI's spawn checks this itself)
	206:   syscall.ENOENT,          // ERROR_FILENAME_EXCED_RANGE
	215:   syscall.EAGAIN,          // ERROR_NESTING_NOT_ALLOWED
	216:   syscall.ENOEXEC,         // ERROR_EXE_MACHINE_TYPE_MISMATCH
	229:   syscall.EPIPE,           // ERROR_PIPE_LOCAL
	230:   syscall.EPIPE,           // ERROR_BAD_PIPE
	231:   syscall.EAGAIN,          // ERROR_PIPE_BUSY
	232:   syscall.EPIPE,           // ERROR_NO_DATA
	233:   syscall.EPIPE,           // ERROR_PIPE_NOT_CONNECTED
	267:   syscall.ENOTDIR,         // ERROR_DIRECTORY
	995:   syscall.EINTR,           // ERROR_OPERATION_ABORTED
	1816:  syscall.ENOMEM,          // ERROR_NOT_ENOUGH_QUOTA
	126:   syscall.ENOENT,          // ERROR_MOD_NOT_FOUND
	1314:  syscall.EACCES,          // ERROR_PRIVILEGE_NOT_HELD
	1921:  syscall.ELOOP,           // ERROR_CANT_RESOLVE_FILENAME
	10004: syscall.EINTR,           // WSAEINTR
	10009: syscall.EBADF,           // WSAEBADF
	10013: syscall.EACCES,          // WSAEACCES
	10014: syscall.EFAULT,          // WSAEFAULT
	10022: syscall.EINVAL,          // WSAEINVAL
	10024: syscall.EMFILE,          // WSAEMFILE
	10035: syscall.EWOULDBLOCK,     // WSAEWOULDBLOCK
	10036: syscall.EINPROGRESS,     // WSAEINPROGRESS
	10037: syscall.EALREADY,        // WSAEALREADY
	10038: syscall.ENOTSOCK,        // WSAENOTSOCK
	10039: syscall.EDESTADDRREQ,    // WSAEDESTADDRREQ
	10040: syscall.EMSGSIZE,        // WSAEMSGSIZE
	10041: syscall.EPROTOTYPE,      // WSAEPROTOTYPE
	10042: syscall.ENOPROTOOPT,     // WSAENOPROTOOPT
	10043: syscall.EPROTONOSUPPORT, // WSAEPROTONOSUPPORT
	10045: syscall.EOPNOTSUPP,      // WSAEOPNOTSUPP
	10047: syscall.EAFNOSUPPORT,    // WSAEAFNOSUPPORT
	10048: syscall.EADDRINUSE,      // WSAEADDRINUSE
	10049: syscall.EADDRNOTAVAIL,   // WSAEADDRNOTAVAIL
	10050: syscall.ENETDOWN,        // WSAENETDOWN
	10051: syscall.ENETUNREACH,     // WSAENETUNREACH
	10052: syscall.ENETRESET,       // WSAENETRESET
	10053: syscall.ECONNABORTED,    // WSAECONNABORTED
	10054: syscall.ECONNRESET,      // WSAECONNRESET
	10055: syscall.ENOBUFS,         // WSAENOBUFS
	10056: syscall.EISCONN,         // WSAEISCONN
	10057: syscall.ENOTCONN,        // WSAENOTCONN
	10060: syscall.ETIMEDOUT,       // WSAETIMEDOUT
	10061: syscall.ECONNREFUSED,    // WSAECONNREFUSED
	10062: syscall.ELOOP,           // WSAELOOP
	10063: syscall.ENAMETOOLONG,    // WSAENAMETOOLONG
	10065: syscall.EHOSTUNREACH,    // WSAEHOSTUNREACH
	10066: syscall.ENOTEMPTY,       // WSAENOTEMPTY
}

// errnoAliases are second names of a code.
var errnoAliases = map[string]syscall.Errno{"EDEADLOCK": syscall.EDEADLK}

// platformErrnos are the codes the system has besides those of every one.
func platformErrnos() []errnoClass { return nil }
