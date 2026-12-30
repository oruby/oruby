//go:build !windows

package pure

import (
	"os"
	"os/signal"
	"runtime"
	"slices"
	"strconv"
	"syscall"
)

var rubySignalNames = map[syscall.Signal]string{
	syscall.SIGINT: "INT", syscall.SIGHUP: "HUP", syscall.SIGTERM: "TERM", syscall.SIGQUIT: "QUIT",
	syscall.SIGALRM: "ALRM", syscall.SIGUSR1: "USR1", syscall.SIGUSR2: "USR2",
}

// rubySignals are those whose default handler raises (MRI's
// install_sighandler calls); the sampler has USR1 and USR2 (rbprof_on.go).
var rubySignals = func() []syscall.Signal {
	s := []syscall.Signal{syscall.SIGINT, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGQUIT, syscall.SIGALRM}
	if !rbProfEnabled {
		s = append(s, syscall.SIGUSR1, syscall.SIGUSR2)
	}
	return s
}()

// endsProcess: sig's OS default action is to end the process.
func endsProcess(sig syscall.Signal) bool {
	switch sig {
	case syscall.SIGCHLD, syscall.SIGWINCH, syscall.SIGURG, syscall.SIGCONT, syscall.SIGSTOP, syscall.SIGTSTP, syscall.SIGTTIN, syscall.SIGTTOU:
		return false
	}
	return !slices.Contains(ignoredByOS, sig)
}

// systemSignals are those whose OS default action a program starts with
// (MRI has no handler for them); Go's runtime has one, which drops them or
// prints the goroutines. SIGABRT stays Go's, a crash report as MRI's handler
// gives, and SIGPROF its profiler's.
var systemSignals = append([]syscall.Signal{syscall.SIGTRAP, syscall.SIGXCPU, syscall.SIGXFSZ}, linuxSystemSignals...)

// ignoredSignals: MRI's handler for them does nothing.
var ignoredSignals = []syscall.Signal{syscall.SIGSYS}

// goDefault: with no handler of the program's, Go does sig's OS default
// action.
func goDefault(sig syscall.Signal) bool {
	switch sig {
	case syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGKILL:
		return true
	}
	return !endsProcess(sig)
}

// signalLost: Go's runtime does not pass sig on (SIGPROF is its profiler's;
// SIGPIPE on macOS, os/signal's documentation).
func signalLost(sig syscall.Signal) bool {
	return sig == syscall.SIGPROF || sig == syscall.SIGPIPE && runtime.GOOS == "darwin"
}

// signalExec ends the process by a signal whose handler Go never gives up:
// exec resets it, and the shell in this process's place sends the signal to
// itself. It returns where there is no shell.
func signalExec(sig syscall.Signal) {
	// an ignored signal would stay so through exec
	signal.Notify(make(chan os.Signal, 1), sig)
	_ = syscall.Exec("/bin/sh", []string{"sh", "-c", "kill -" + strconv.Itoa(int(sig)) + " $$"}, []string{})
}
