package signal

import "syscall"

// signals has the signals of this platform (signal_<os>.go): names (without
// SIG) to numbers, on both runtimes.
var signals map[string]int

// order is MRI's (signal.c, siglist): Signal.list's, and of two names of one
// number the first is signame's.
var order = []string{
	"EXIT", "HUP", "INT", "QUIT", "ILL", "TRAP", "ABRT", "IOT", "EMT", "FPE", "KILL", "BUS", "SEGV", "SYS",
	"PIPE", "ALRM", "TERM", "URG", "STOP", "TSTP", "CONT", "CHLD", "CLD", "TTIN", "TTOU", "IO", "XCPU",
	"XFSZ", "VTALRM", "PROF", "WINCH", "USR1", "USR2", "PWR", "POLL", "INFO",
}

func init() {
	signals = make(map[string]int)
	signals["EXIT"] = 0
	signals["INT"] = int(syscall.SIGINT)
	signals["KILL"] = int(syscall.SIGKILL)
	platformInitSignals()
}

// eachSignal calls fn for the signals in Signal.list's order.
func eachSignal(fn func(name string, signo int)) {
	for _, name := range order {
		if signo, ok := signals[name]; ok {
			fn(name, signo)
		}
	}
}
