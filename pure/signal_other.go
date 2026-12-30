//go:build !linux && !windows

package pure

import "syscall"

// ignoredByOS are signals only some systems ignore by default (the BSDs,
// macOS; SIGINFO is 29 on them)
var ignoredByOS = []syscall.Signal{syscall.SIGIO, 29}

var linuxSystemSignals []syscall.Signal

func signalUnignore(syscall.Signal) {}
