package io

import (
	"errors"
	"io"
	"os"

	"github.com/oruby/oruby/gem/io/stdstream"
	"golang.org/x/sys/windows"
)

// Ruby's descriptors 0, 1 and 2 on Windows. An IO's fileno is its handle
// (MRI's are CRT descriptors), but STDIN, STDOUT and STDERR answer 0, 1
// and 2 as in MRI, IO.new(1) is the standard output, and a reopen of one
// of them (IO#reopen, as mspec's output_to_fd does) makes the new handle
// the process's standard handle, as MRI's dup2 does there.

// the handles' ids for SetStdHandle (the table itself is gem/io/stdstream's)
var stdIDs = [3]uint32{windows.STD_INPUT_HANDLE, windows.STD_OUTPUT_HANDLE, windows.STD_ERROR_HANDLE}

// Fileno is IO#fileno of f: 0, 1 or 2 for the standard streams
func Fileno(f *os.File) int {
	if i := StdIndex(f); i >= 0 {
		return i
	}
	return RawFd(f)
}

// StdIndex: which standard stream f is now (-1: none)
func StdIndex(f *os.File) int { return stdstream.Index(f) }

// StdFile is standard stream i (0, 1, 2) as it is now: what a child
// process inherits
func StdFile(i int) *os.File { return stdstream.Get(i) }

// FdHandle is the handle of Ruby descriptor fd (0, 1, 2: the standard
// streams; any other number is a handle)
func FdHandle(fd int) uintptr {
	if fd >= 0 && fd <= 2 {
		if f := stdstream.Get(fd); f != nil {
			if h := RawFd(f); h >= 0 {
				return uintptr(h)
			}
		}
	}
	return uintptr(fd)
}

// SetStdFile makes f standard stream i (after IO#reopen of STDOUT etc.)
func SetStdFile(i int, f *os.File) {
	old := stdstream.Swap(i, f)
	if old != nil && old != f && old != os.Stdin && old != os.Stdout && old != os.Stderr {
		// a stream reopened before: its copy is this table's alone
		defer old.Close()
	}
	if h := RawFd(f); h >= 0 {
		_ = windows.SetStdHandle(stdIDs[i], windows.Handle(h))
	}
}

// notOpened: a read or write refused because the handle was not opened
// for it (MRI checks the mode first and raises IOError): besides EBADF,
// the access denied a handle without that right gets
func notOpened(err error) bool {
	return errors.Is(err, windows.ERROR_ACCESS_DENIED)
}

// closedUnder: a read or write that ended because another thread closed
// the IO (a pipe read is cancelled then, pipe_windows.go)
func closedUnder(err error) bool {
	return errors.Is(err, windows.ERROR_OPERATION_ABORTED)
}

// OnHandleClose, when set, hears of an IO's handle before it closes
// (gem/io/file: the handle a flock of it took)
var OnHandleClose func(h uintptr)

// closeIOStream closes an IO's stream; a socket with closesocket, as
// Winsock asks (CloseHandle may leak its resources). The *os.File is closed
// first with the handle protected from close, so its CloseHandle fails and
// the handle stays valid (no other open can take its number) until
// closesocket ends it.
func closeIOStream(c io.Closer) error {
	f, ok := c.(*os.File)
	if !ok || f == nil {
		return c.Close()
	}
	fd := RawFd(f)
	if fd >= 0 && OnHandleClose != nil {
		OnHandleClose(uintptr(fd))
	}
	if fd >= 0 {
		// a thread waiting in a read or write of the pipe ends now
		// (pipe_windows.go)
		cancelPipeWaiters(windows.Handle(fd))
	}
	if fd < 0 || !IsSocket(uintptr(fd)) || StdIndex(f) >= 0 {
		return f.Close()
	}
	h := windows.Handle(fd)
	const protect = 0x2 // HANDLE_FLAG_PROTECT_FROM_CLOSE
	if windows.SetHandleInformation(h, protect, protect) != nil {
		return f.Close()
	}
	_ = f.Close() // the protected handle survives this CloseHandle
	_ = windows.SetHandleInformation(h, protect, 0)
	return windows.Closesocket(h)
}
