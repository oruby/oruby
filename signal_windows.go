//go:build !oruby_pure

package oruby

import "syscall"

func goRuntimeSignal(sig syscall.Signal) bool { return false }

// SignalLost: see signal_unix.go
func SignalLost(sig syscall.Signal) bool { return false }

// SignalChanged: see signal_unix.go
func SignalChanged(sig syscall.Signal) bool { return false }
