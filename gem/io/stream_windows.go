package io

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
)

const (
	seekData = 3
	seekHole = 4
)

// platformDup duplicates f's handle (DuplicateHandle), as MRI's dup on Windows
func platformDup(f *os.File) (*os.File, error) {
	p := windows.CurrentProcess()
	var h windows.Handle
	if err := windows.DuplicateHandle(p, windows.Handle(f.Fd()), p, &h, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), f.Name()), nil
}

// platformIsatty: a console handle (MRI's rb_w32_isatty)
func platformIsatty(f *os.File) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(f.Fd()), &mode) == nil
}

func closeOnExec(f *os.File) (bool, error) { return true, nil }

func setCloseOnExec(f *os.File, on bool) error { return nil }

func platformFcntl(f *os.File, cmd, arg int) (int, error) {
	return 0, errors.New("fcntl() function is unimplemented on this machine")
}

// rawWrite is one WriteFile on fd; one send on a socket (gem/socket), which
// waits here for room: Go's poller cannot wait for a socket to be writable
func rawWrite(fd uintptr, p []byte) (int, error) {
	if IsSocket(fd) {
		for {
			n, err := SocketSend(fd, p, 0)
			if !errors.Is(err, windows.WSAEWOULDBLOCK) {
				return n, err
			}
			if _, err := SocketReady(fd, true, readSlice); err != nil {
				return 0, err
			}
		}
	}
	if _, nonblock := nonblockModes.Load(int(fd)); nonblock {
		// syswrite of a pipe set non-blocking (IO#nonblock=): what fits
		if t, _ := windows.GetFileType(windows.Handle(fd)); t == windows.FILE_TYPE_PIPE {
			n, err := pipeWriteNowait(windows.Handle(fd), p)
			if err == nil && n == 0 && len(p) > 0 {
				return 0, syscall.EAGAIN
			}
			return n, err
		}
	}
	return syscall.Write(syscall.Handle(fd), p)
}

func fdFlags(fd int) (int, bool) { return 0, false }
