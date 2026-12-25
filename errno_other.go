//go:build !windows && !oruby_pure

package oruby

import "syscall"

// RubyErrno is the errno number Ruby's Errno classes have for a Go
// syscall.Errno: on Unix the same number (see errno_windows.go)
func RubyErrno(e syscall.Errno) int { return int(e) }
