package pure

import (
	"syscall"
	"unsafe"
)

// ignoredByOS are signals only some systems ignore by default
var ignoredByOS []syscall.Signal

var linuxSystemSignals = []syscall.Signal{syscall.SIGIO, syscall.SIGPWR}

// signalUnignore gives an ignored SIGPIPE the OS default action.
// signal.Notify takes the handler it finds as the one to forward SIGPIPE to,
// so with SIG_IGN there Go's own never gets it (runtime.sigfwdgo).
func signalUnignore(sig syscall.Signal) {
	if sig != syscall.SIGPIPE {
		return
	}
	var act [8]uint64 // a zero struct sigaction: SIG_DFL
	_, _, _ = syscall.RawSyscall6(syscall.SYS_RT_SIGACTION, uintptr(sig), uintptr(unsafe.Pointer(&act)), 0, 8, 0, 0)
}
