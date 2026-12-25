package pure

import "syscall"

var rubySignalNames = map[syscall.Signal]string{syscall.SIGINT: "INT", syscall.SIGTERM: "TERM"}

var rubySignals = []syscall.Signal{syscall.SIGINT, syscall.SIGTERM}

func endsProcess(syscall.Signal) bool { return true }
