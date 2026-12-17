//go:build !oruby_pure

package stdlib

import "syscall"

// fcntlConstants: on Windows, as MRI's, only the open flags (Go's values,
// which File's constants and syscall.Open use too)
func fcntlConstants() map[string]int {
	return map[string]int{
		"O_CREAT": syscall.O_CREAT, "O_EXCL": syscall.O_EXCL, "O_TRUNC": syscall.O_TRUNC,
		"O_APPEND": syscall.O_APPEND, "O_NONBLOCK": syscall.O_NONBLOCK, "O_NDELAY": syscall.O_NONBLOCK,
		"O_RDONLY": syscall.O_RDONLY, "O_RDWR": syscall.O_RDWR, "O_WRONLY": syscall.O_WRONLY,
		"O_ACCMODE": syscall.O_RDONLY | syscall.O_WRONLY | syscall.O_RDWR,
	}
}
