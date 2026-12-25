//go:build !oruby_pure

package oruby

import "syscall"

func goRuntimeSignal(sig syscall.Signal) bool { return false }
