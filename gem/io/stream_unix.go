//go:build !windows

package io

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	seekData = unix.SEEK_DATA
	seekHole = unix.SEEK_HOLE
)

func platformDup(f *os.File) (*os.File, error) {
	fd, err := syscall.Dup(RawFd(f))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), f.Name()), nil
}

func platformIsatty(f *os.File) bool {
	_, err := unix.IoctlGetWinsize(RawFd(f), unix.TIOCGWINSZ)
	return err == nil
}

func closeOnExec(f *os.File) (bool, error) {
	r, err := unix.FcntlInt(uintptr(RawFd(f)), unix.F_GETFD, 0)
	if err != nil {
		return false, err
	}
	return r&unix.FD_CLOEXEC != 0, nil
}

func setCloseOnExec(f *os.File, on bool) error {
	fd := uintptr(RawFd(f))
	r, err := unix.FcntlInt(fd, unix.F_GETFD, 0)
	if err != nil {
		return err
	}
	if on {
		r |= unix.FD_CLOEXEC
	} else {
		r &^= unix.FD_CLOEXEC
	}
	_, err = unix.FcntlInt(fd, unix.F_SETFD, r)
	return err
}

// platformFcntl is fcntl(fd, cmd, arg) with an integer argument
func platformFcntl(f *os.File, cmd, arg int) (int, error) {
	return unix.FcntlInt(uintptr(RawFd(f)), cmd, arg)
}

// rawWrite is one write(2) on fd
func rawWrite(fd uintptr, p []byte) (int, error) {
	n, err := syscall.Write(int(fd), p)
	if n < 0 {
		n = 0
	}
	return n, err
}

// fdFlags is fcntl(fd, F_GETFL); ok false for a descriptor not open
func fdFlags(fd int) (int, bool) {
	r, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	return r, err == nil
}
