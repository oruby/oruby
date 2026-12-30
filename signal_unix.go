//go:build !windows && !oruby_pure

package oruby

import (
	"runtime"
	"syscall"
)

func goRuntimeSignal(sig syscall.Signal) bool { return sig == syscall.SIGURG }

// SignalLost: Go's runtime takes a caught sig and does not pass it on
// (SIGPROF is its profiler's; SIGPIPE on macOS, os/signal's documentation)
func SignalLost(sig syscall.Signal) bool {
	return sig == syscall.SIGPROF || sig == syscall.SIGPIPE && runtime.GOOS == "darwin"
}

// SignalChanged: Go's runtime has a handler for sig, whose default action is
// to end the process, that drops it or prints the goroutines
func SignalChanged(sig syscall.Signal) bool {
	switch sig {
	case syscall.SIGCHLD, syscall.SIGWINCH, syscall.SIGURG, syscall.SIGCONT,
		syscall.SIGSTOP, syscall.SIGTSTP, syscall.SIGTTIN, syscall.SIGTTOU:
		return false
	}
	return true
}
