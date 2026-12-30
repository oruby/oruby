package pure

import "syscall"

var rubySignalNames = map[syscall.Signal]string{syscall.SIGINT: "INT", syscall.SIGTERM: "TERM"}

var rubySignals = []syscall.Signal{syscall.SIGINT, syscall.SIGTERM}

func endsProcess(syscall.Signal) bool { return true }

var systemSignals, ignoredSignals []syscall.Signal

func goDefault(sig syscall.Signal) bool {
	return sig == syscall.SIGINT || sig == syscall.SIGTERM || sig == syscall.SIGHUP
}

func signalLost(syscall.Signal) bool { return false }

func signalExec(syscall.Signal) {}

func signalUnignore(syscall.Signal) {}
