//go:build oruby_pure

package process

import (
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/oruby/oruby/pure"
	"golang.org/x/sys/windows"
)

// Children, signals and command lines on Windows for the pure runtime, by
// the same rules as the cgo build's process_windows.go.

// waitStatus is an exit code, all that a Windows process ends with.
type waitStatus uint32

func (st waitStatus) Exited() bool           { return true }
func (st waitStatus) ExitStatus() int        { return int(st) }
func (st waitStatus) Signaled() bool         { return false }
func (st waitStatus) CoreDump() bool         { return false }
func (st waitStatus) Signal() syscall.Signal { return 0 }

const (
	wNoHang   = 1
	wUntraced = 2
)

// statusOf and statusInt: Process::Status#to_i, the code shifted left 8.
func statusOf(raw int64) waitStatus  { return waitStatus(uint32(raw) >> 8) }
func statusInt(st waitStatus) int64  { return int64(uint32(st) << 8) }
func exitedWith(code int) waitStatus { return waitStatus(code) }

func stateStatus(st *os.ProcessState) waitStatus { return waitStatus(uint32(st.ExitCode())) }

// children are the handles of the processes Process.wait reaps, by pid (a
// pid is used again once its last handle closes).
var children = struct {
	sync.Mutex
	handles map[int]windows.Handle
}{handles: map[int]windows.Handle{}}

// TrackChild makes a child another gem started (open3) one Process.wait and
// Process.detach find.
func TrackChild(pid int) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err == nil {
		children.Lock()
		children.handles[pid] = h
		children.Unlock()
	}
}

// leaveChild leaves a started child for Process.wait to reap.
func leaveChild(p *os.Process) {
	noteChild(p.Pid)
	TrackChild(p.Pid)
	_ = p.Release()
}

// maxChildPoll is the longest waitChild waits before it asks again: there
// is no SIGCHLD.
const maxChildPoll = 5 * time.Millisecond

func notifyChild(chan os.Signal) {}

// wait4 waits for the child pid, or any (-1, 0).
func wait4(pid int, st *waitStatus, flags int) (int, error) {
	timeout := uint32(windows.INFINITE)
	if flags&wNoHang != 0 {
		timeout = 0
	}
	for {
		var pids []int
		var handles []windows.Handle
		children.Lock()
		for p, h := range children.handles {
			if (pid <= 0 || p == pid) && len(handles) < 64 { // MAXIMUM_WAIT_OBJECTS
				pids, handles = append(pids, p), append(handles, h)
			}
		}
		children.Unlock()
		if len(handles) == 0 {
			return -1, syscall.ECHILD
		}
		ev, err := windows.WaitForMultipleObjects(handles, false, timeout)
		if ev == uint32(windows.WAIT_TIMEOUT) {
			return 0, nil
		}
		i := int(ev - windows.WAIT_OBJECT_0)
		if err == nil && (i < 0 || i >= len(handles)) {
			err = syscall.EINVAL
		}
		// the one that takes it out of the table reaps it: another thread
		// that waited for the same child looks again
		children.Lock()
		if err != nil {
			gone := false
			for j, p := range pids {
				gone = gone || children.handles[p] != handles[j]
			}
			children.Unlock()
			if gone {
				continue // another thread closed a handle waited for here
			}
			return -1, err
		}
		h, ok := children.handles[pids[i]]
		if !ok || h != handles[i] {
			children.Unlock()
			continue
		}
		delete(children.handles, pids[i])
		children.Unlock()
		var code uint32
		err = windows.GetExitCodeProcess(h, &code)
		_ = windows.CloseHandle(h)
		*st = waitStatus(code)
		return pids[i], err
	}
}

const sigBreak = syscall.Signal(21) // Ctrl-Break, SIGBREAK of MRI there

// kill: 0 checks that pid runs, INT and BREAK are Ctrl-C and Ctrl-Break to
// its process group, KILL and TERM end it. To this process it is Ruby's own
// delivery: there is no OS signal to send.
func kill(mrb *pure.MrbState, pid int, sig syscall.Signal) error {
	if killsSelf(pid) {
		switch sig {
		case 0:
		case syscall.SIGKILL:
			os.Exit(0) // MRI's TerminateProcess(h, 0)
		default:
			mrb.SignalSelf(sig)
		}
		return nil
	}
	switch sig {
	case syscall.SIGINT:
		return windows.GenerateConsoleCtrlEvent(windows.CTRL_C_EVENT, uint32(pid))
	case sigBreak:
		return windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(pid))
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return syscall.ESRCH
	}
	defer windows.CloseHandle(h)
	switch sig {
	case 0:
		return nil
	case syscall.SIGKILL:
		return windows.TerminateProcess(h, 0) // as MRI's
	case syscall.SIGTERM:
		return windows.TerminateProcess(h, 1)
	}
	return syscall.EINVAL
}

// killsSelf: a signal to pid reaches this process.
func killsSelf(pid int) bool { return pid == os.Getpid() || pid == 0 }

func getpgid(int) (int, error) { return 0, syscall.ENOSYS }

// cpuTimes are this process's user and kernel seconds.
func cpuTimes() (utime, stime float64) {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &creation, &exit, &kernel, &user); err != nil {
		return 0, 0
	}
	secs := func(ft windows.Filetime) float64 { // of 100 ns
		return float64(uint64(ft.HighDateTime)<<32|uint64(ft.LowDateTime)) / 1e7
	}
	return secs(user), secs(kernel)
}

// dupFile is a duplicate of descriptor fd (0 to 2: the standard streams; a
// handle otherwise), not inherited.
func dupFile(fd int) (*os.File, error) {
	from := windows.Handle(fd)
	switch fd {
	case 0:
		from = windows.Handle(os.Stdin.Fd())
	case 1:
		from = windows.Handle(os.Stdout.Fd())
	case 2:
		from = windows.Handle(os.Stderr.Fd())
	}
	p := windows.CurrentProcess()
	var h windows.Handle
	if err := windows.DuplicateHandle(p, from, p, &h, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), "redirect"), nil
}

// lineCommand is the command of a String: name is its program, for error
// messages. It runs in cmd.exe when it has a redirection, pipe or %VAR%
// outside quotes or starts with a built-in, and else directly; either way
// CreateProcess gets the line as it is (MRI's w32_spawn).
func lineCommand(line string) (cmd *exec.Cmd, name string, err error) {
	if hasRedirection(line) || isInternalCmd(line) {
		return shellCommand(line), line, nil
	}
	words, err := windows.DecomposeCommandLine(line)
	if strings.TrimSpace(line) == "" || err != nil || len(words) == 0 {
		return nil, "", &os.PathError{Op: "exec", Path: line, Err: syscall.ENOENT}
	}
	cmd = exec.Command(words[0], words[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: line}
	return cmd, words[0], nil
}

func shellCommand(line string) *exec.Cmd {
	shell := os.Getenv("COMSPEC")
	if shell == "" {
		shell = os.Getenv("SystemRoot") + `\System32\cmd.exe`
	}
	cmd := exec.Command(shell)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + shell + `" /c ` + line}
	return cmd
}

// wordsCommand is the command of a program and its arguments; a built-in of
// cmd.exe (system "echo", "hi") runs in it.
func wordsCommand(words []string) *exec.Cmd {
	if isInternalCmd(words[0]) {
		line := words[0]
		for _, w := range words[1:] {
			line += " " + syscall.EscapeArg(w)
		}
		return shellCommand(line)
	}
	return exec.Command(words[0], words[1:]...)
}

// shellNotFound: cmd.exe's exit status does not tell.
func shellNotFound(*exec.Cmd, waitStatus) bool { return false }

func sameEnvName(a, b string) bool { return strings.EqualFold(a, b) }

// textOutput is a command's output as #` gives it: read in text mode.
func textOutput(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// setPgroup: a new process group (the child takes Ctrl-Break for itself).
func setPgroup(cmd *exec.Cmd, _ int) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
}

var signalNumbers = map[string]syscall.Signal{
	"EXIT": 0, "HUP": syscall.SIGHUP, "INT": syscall.SIGINT, "QUIT": syscall.SIGQUIT,
	"ILL": syscall.SIGILL, "TRAP": syscall.SIGTRAP, "ABRT": syscall.SIGABRT, "BUS": syscall.SIGBUS,
	"FPE": syscall.SIGFPE, "KILL": syscall.SIGKILL, "SEGV": syscall.SIGSEGV, "PIPE": syscall.SIGPIPE,
	"ALRM": syscall.SIGALRM, "TERM": syscall.SIGTERM, "BREAK": sigBreak,
}

// hasRedirection is MRI's win32.c has_redirection: < > | & or a newline
// outside quotes, or a %VAR% reference
func hasRedirection(cmd string) bool {
	var quote byte
	for i := 0; i < len(cmd); i++ {
		switch c := cmd[i]; c {
		case '\'', '"':
			if quote == 0 {
				quote = c
			} else if quote == c {
				quote = 0
			}
		case '>', '<', '|', '&', '\n':
			if quote == 0 {
				return true
			}
		case '%':
			j := i + 1
			if j >= len(cmd) || cmd[j] != '_' && !isAlpha(cmd[j]) {
				continue
			}
			for j++; j < len(cmd) && (cmd[j] == '_' || isAlpha(cmd[j]) || cmd[j] >= '0' && cmd[j] <= '9'); j++ {
			}
			if j < len(cmd) && cmd[j] == '%' {
				return true
			}
			i = j
		case '\\':
			i++
		}
	}
	return false
}

func isAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// isInternalCmd is MRI's win32.c is_internal_cmd for cmd.exe: the first
// word (an @ line, or a word ended by a blank, a redirection or "." then
// one) is a cmd.exe built-in
func isInternalCmd(cmd string) bool {
	i := 0
	for i < len(cmd) && (cmd[i] == ' ' || cmd[i] == '\t' || cmd[i] == '\n' || cmd[i] == '\r' || cmd[i] == '\v' || cmd[i] == '\f') {
		i++
	}
	if i == len(cmd) {
		return false
	}
	if cmd[i] == '@' {
		return true
	}
	start := i
	for i < len(cmd) && isAlpha(cmd[i]) {
		i++
	}
	if i-start > 8 {
		return false
	}
	name := strings.ToLower(cmd[start:i])
	var next byte
	if i < len(cmd) {
		next = cmd[i]
		if next == '.' {
			next = 0
			if i+1 < len(cmd) {
				next = cmd[i+1]
			}
		}
	}
	switch next {
	case '<', '>', '|':
		return true
	case 0, ' ', '\t', '\n':
	default:
		return false
	}
	return cmdInternals[name]
}

// cmdInternals: cmd.exe's built-in commands (MRI's szInternalCmds, NT)
var cmdInternals = map[string]bool{
	"assoc": true, "break": true, "call": true, "cd": true, "chdir": true, "cls": true,
	"color": true, "copy": true, "date": true, "del": true, "dir": true, "echo": true,
	"endlocal": true, "erase": true, "exit": true, "for": true, "ftype": true, "goto": true,
	"if": true, "md": true, "mkdir": true, "move": true, "path": true, "pause": true,
	"popd": true, "prompt": true, "pushd": true, "rd": true, "rem": true, "ren": true,
	"rename": true, "rmdir": true, "set": true, "setlocal": true, "shift": true, "start": true,
	"time": true, "title": true, "type": true, "ver": true, "verify": true, "vol": true,
}
