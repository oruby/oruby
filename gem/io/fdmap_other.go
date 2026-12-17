//go:build !windows

package io

import (
	"io"
	"os"

	"github.com/oruby/oruby/gem/io/stdstream"
)

// Fileno is IO#fileno of f: its descriptor (see fdmap_windows.go)
func Fileno(f *os.File) int { return RawFd(f) }

// StdIndex: which standard stream f is (only Windows tracks it: dup2 keeps
// the descriptor number here)
func StdIndex(*os.File) int { return -1 }

// StdFile is standard stream i (dup2 makes a reopen show through these)
func StdFile(i int) *os.File { return stdstream.Get(i) }

// FdHandle is the descriptor itself
func FdHandle(fd int) uintptr { return uintptr(fd) }

// SetStdFile: nothing to do, dup2 keeps 0, 1 and 2
func SetStdFile(int, *os.File) {}

// closedUnder: os.ErrClosed says it here (the poller wakes the reader)
func closedUnder(error) bool { return false }

// notOpened: only EBADF says it (mapReadErr, mapWriteErr check that)
func notOpened(error) bool { return false }

// closeIOStream closes an IO's stream (Windows closes a socket with
// closesocket)
func closeIOStream(c io.Closer) error { return c.Close() }
