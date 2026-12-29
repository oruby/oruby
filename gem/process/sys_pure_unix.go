//go:build oruby_pure && unix

package process

import (
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/oruby/oruby/pure"
)

// waitStatus is how a child ended, wait4's word.
type waitStatus = syscall.WaitStatus

const (
	wNoHang   = syscall.WNOHANG
	wUntraced = syscall.WUNTRACED
)

// statusOf and statusInt: Process::Status#to_i.
func statusOf(raw int64) waitStatus  { return waitStatus(raw) }
func statusInt(st waitStatus) int64  { return int64(st) }
func exitedWith(code int) waitStatus { return waitStatus(code << 8) }

func stateStatus(st *os.ProcessState) waitStatus {
	raw, _ := st.Sys().(syscall.WaitStatus)
	return raw
}

func wait4(pid int, st *waitStatus, flags int) (got int, err error) {
	for {
		if got, err = syscall.Wait4(pid, st, flags, nil); err != syscall.EINTR {
			return got, err
		}
	}
}

// maxChildPoll is the longest waitChild waits before it asks again, for a
// SIGCHLD that did not come.
const maxChildPoll = 100 * time.Millisecond

// notifyChild sends to ch when a child stops or ends.
func notifyChild(ch chan os.Signal) { signal.Notify(ch, syscall.SIGCHLD) }

// leaveChild leaves a started child for Process.wait to reap.
func leaveChild(p *os.Process) {
	noteChild(p.Pid)
	_ = p.Release()
}

func kill(_ *pure.MrbState, pid int, sig syscall.Signal) error { return syscall.Kill(pid, sig) }

// killsSelf: a signal to pid reaches this process.
func killsSelf(pid int) bool {
	return pid == os.Getpid() || pid == 0 || pid == -syscall.Getpgrp()
}

func getpgid(pid int) (int, error) { return syscall.Getpgid(pid) }

// cpuTimes are this process's user and system seconds.
func cpuTimes() (utime, stime float64) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, 0
	}
	return float64(ru.Utime.Sec) + float64(ru.Utime.Usec)/1e6, float64(ru.Stime.Sec) + float64(ru.Stime.Usec)/1e6
}

// dupFile is a duplicate of descriptor fd, not inherited.
func dupFile(fd int) (*os.File, error) {
	nfd, err := syscall.Dup(fd)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(nfd)
	return os.NewFile(uintptr(nfd), "redirect"), nil
}

// shellMeta are the characters for which MRI runs a command string with
// /bin/sh rather than splitting it into words (rb_exec_fillarg).
const shellMeta = "*?{}[]<>()~&|\\$;'`\"\n#="

// shellWords are the reserved words and special built-ins that make MRI run
// a command string with the shell.
var shellWords = map[string]bool{
	"case": true, "do": true, "done": true, "elif": true, "else": true, "esac": true, "fi": true,
	"for": true, "if": true, "in": true, "then": true, "until": true, "while": true, "!": true,
	".": true, ":": true, "break": true, "continue": true, "eval": true, "exec": true, "exit": true,
	"export": true, "readonly": true, "return": true, "set": true, "shift": true, "times": true,
	"trap": true, "unset": true,
}

// lineCommand is the command of a String: name is its program, for error
// messages.
func lineCommand(line string) (cmd *exec.Cmd, name string, err error) {
	fields := strings.Fields(line)
	if strings.ContainsAny(line, shellMeta) || len(fields) > 0 && shellWords[fields[0]] {
		return exec.Command("/bin/sh", "-c", line), line, nil
	}
	if len(fields) == 0 {
		return nil, "", &os.PathError{Op: "exec", Path: line, Err: syscall.ENOENT}
	}
	return exec.Command(fields[0], fields[1:]...), fields[0], nil
}

// wordsCommand is the command of a program and its arguments.
func wordsCommand(words []string) *exec.Cmd { return exec.Command(words[0], words[1:]...) }

// shellNotFound: the shell found no such command.
func shellNotFound(cmd *exec.Cmd, st waitStatus) bool {
	return st.Exited() && st.ExitStatus() == 127 && cmd.Path == "/bin/sh"
}

func sameEnvName(a, b string) bool { return a == b }

// textOutput is a command's output as #` gives it.
func textOutput(s string) string { return s }

var signalNumbers = map[string]syscall.Signal{
	"EXIT": 0, "HUP": syscall.SIGHUP, "INT": syscall.SIGINT, "QUIT": syscall.SIGQUIT,
	"ILL": syscall.SIGILL, "TRAP": syscall.SIGTRAP, "ABRT": syscall.SIGABRT, "IOT": syscall.SIGIOT,
	"BUS": syscall.SIGBUS, "FPE": syscall.SIGFPE, "KILL": syscall.SIGKILL, "USR1": syscall.SIGUSR1,
	"SEGV": syscall.SIGSEGV, "USR2": syscall.SIGUSR2, "PIPE": syscall.SIGPIPE, "ALRM": syscall.SIGALRM,
	"TERM": syscall.SIGTERM, "CHLD": syscall.SIGCHLD, "CLD": syscall.SIGCHLD, "CONT": syscall.SIGCONT,
	"STOP": syscall.SIGSTOP, "TSTP": syscall.SIGTSTP, "TTIN": syscall.SIGTTIN, "TTOU": syscall.SIGTTOU,
	"URG": syscall.SIGURG, "XCPU": syscall.SIGXCPU, "XFSZ": syscall.SIGXFSZ, "VTALRM": syscall.SIGVTALRM,
	"PROF": syscall.SIGPROF, "WINCH": syscall.SIGWINCH, "IO": syscall.SIGIO, "SYS": syscall.SIGSYS,
}
