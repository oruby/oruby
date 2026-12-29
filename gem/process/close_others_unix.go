//go:build unix

package process

import (
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// closeOthers is close_others: true: every descriptor >= 3 the child would
// inherit gets close-on-exec for the start (Go's fork has no hook in the
// child); the function returned clears the flag again. keep: descriptors
// the child is given ({fd => fd}).
func closeOthers(keep map[int]int) func() {
	entries, err := os.ReadDir("/dev/fd")
	if err != nil {
		return func() {}
	}
	var marked []int
	for _, e := range entries {
		fd, err := strconv.Atoi(e.Name())
		if err != nil || fd < 3 {
			continue
		}
		if _, ok := keep[fd]; ok {
			continue
		}
		fl, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0)
		if err != nil || fl&unix.FD_CLOEXEC != 0 {
			continue // closed (the directory's own) or closing already
		}
		if _, err := unix.FcntlInt(uintptr(fd), unix.F_SETFD, fl|unix.FD_CLOEXEC); err == nil {
			marked = append(marked, fd)
		}
	}
	return func() {
		for _, fd := range marked {
			if fl, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil {
				_, _ = unix.FcntlInt(uintptr(fd), unix.F_SETFD, fl&^unix.FD_CLOEXEC)
			}
		}
	}
}
