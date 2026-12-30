//go:build unix

package stdlib

import (
	"maps"
	"runtime"
	"syscall"
)

// fcntlConstants: Fcntl's constants, the system's
func fcntlConstants() map[string]int {
	consts := map[string]int{
		"F_DUPFD": syscall.F_DUPFD, "F_GETFD": syscall.F_GETFD, "F_SETFD": syscall.F_SETFD,
		"F_GETFL": syscall.F_GETFL, "F_SETFL": syscall.F_SETFL, "F_GETLK": syscall.F_GETLK,
		"F_SETLK": syscall.F_SETLK, "F_SETLKW": syscall.F_SETLKW, "FD_CLOEXEC": syscall.FD_CLOEXEC,
		"F_RDLCK": syscall.F_RDLCK, "F_UNLCK": syscall.F_UNLCK, "F_WRLCK": syscall.F_WRLCK,
		"O_CREAT": syscall.O_CREAT, "O_EXCL": syscall.O_EXCL, "O_NOCTTY": syscall.O_NOCTTY,
		"O_TRUNC": syscall.O_TRUNC, "O_APPEND": syscall.O_APPEND, "O_NONBLOCK": syscall.O_NONBLOCK,
		"O_NDELAY": syscall.O_NONBLOCK, "O_RDONLY": syscall.O_RDONLY, "O_RDWR": syscall.O_RDWR,
		"O_WRONLY": syscall.O_WRONLY, "O_ACCMODE": syscall.O_ACCMODE, "F_DUPFD_CLOEXEC": syscall.F_DUPFD_CLOEXEC,
	}
	if runtime.GOOS == "darwin" {
		// <sys/fcntl.h>: a file's space reserved ahead (F_PREALLOCATE)
		maps.Copy(consts, map[string]int{"F_PREALLOCATE": 42, "F_ALLOCATECONTIG": 2, "F_ALLOCATEALL": 4,
			"F_ALLOCATEPERSIST": 8, "F_PEOFPOSMODE": 3, "F_VOLPOSMODE": 4})
	}
	return consts
}
