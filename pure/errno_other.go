//go:build !windows

package pure

import "syscall"

func osErrno(e syscall.Errno) syscall.Errno { return e }

func osStrerror(int64) (string, bool) { return "", false }
