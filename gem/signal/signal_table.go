package signal

import "syscall"

// signals is Signal.list: names (without SIG) to numbers for this platform
// (signal_<os>.go), on both runtimes.
var signals map[string]int

// names MRI lists after the canonical name of the same number
var aliases = map[string]bool{"IOT": true, "CLD": true, "POLL": true}

func init() {
	signals = make(map[string]int)
	signals["EXIT"] = 0
	signals["INT"] = int(syscall.SIGINT)
	signals["KILL"] = int(syscall.SIGKILL)
	platformInitSignals()
}
