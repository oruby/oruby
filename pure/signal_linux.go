package pure

import "syscall"

// ignoredByOS are signals only some systems ignore by default
var ignoredByOS []syscall.Signal

var linuxSystemSignals = []syscall.Signal{syscall.SIGIO, syscall.SIGPWR}
