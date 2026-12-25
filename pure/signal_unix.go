//go:build !windows

package pure

import "syscall"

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
	return true
}
