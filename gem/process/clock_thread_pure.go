//go:build (darwin || linux || freebsd) && oruby_pure

package process

import "golang.org/x/sys/unix"

// threadClock is the clock read for id. Go moves a Ruby thread from one
// system thread to another, whose CPU clocks are unrelated: the difference
// of two readings could even be negative. The process's clock never runs
// back, and is the thread's own while it alone runs.
func threadClock(id int32) int32 {
	if id == unix.CLOCK_THREAD_CPUTIME_ID {
		return unix.CLOCK_PROCESS_CPUTIME_ID
	}
	return id
}
