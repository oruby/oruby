//go:build !oruby_pure

package process

import (
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/io/stdstream"
	"github.com/oruby/oruby/gem/rb"
	"golang.org/x/sys/windows"
)

// RLimit pseudo constants: Windows has no resource limits (MRI defines none;
// these keep Process::RLIMIT_* there for code that only names them)
const (
	RLIMIT_CPU    = 0x0
	RLIMIT_FSIZE  = 0x1
	RLIMIT_DATA   = 0x2
	RLIMIT_STACK  = 0x3
	RLIMIT_CORE   = 0x4
	RLIMIT_AS     = 0x5
	RLIMIT_NOFILE = 0x8
	RLIM_INFINITY = 0x7fffffffffffffff
)

func initPlatform(mrb *oruby.MrbState, mProc, mProcUID, mProcGID, mSys oruby.RClass) {
	mrb.DefineModuleFunction(mProc, "times", procTimes, mrb.ArgsNone())
	initClock(mrb, mProc)
	rb.LoadRuby(mrb, "process_windows.rb", notImplementedRb)
}

// what MRI on Windows has as rb_f_notimplement: calling raises
// NotImplementedError, respond_to? says false (Process.respond_to? in
// process.rb reads NOT_IMPLEMENTED)
var notImplementedRb = []byte(`
module Process
  NOT_IMPLEMENTED = %i[getrlimit setrlimit].freeze
  private_constant :NOT_IMPLEMENTED
  NOT_IMPLEMENTED.each do |m|
    define_singleton_method(m) { |*| raise NotImplementedError, "#{m}() function is unimplemented on this machine" }
  end
end
`)

// procTimes: this process's user and kernel time (GetProcessTimes); a
// child's is not kept, as in MRI on Windows
func procTimes(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	var creation, exit, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(windows.CurrentProcess(), &creation, &exit, &kernel, &user); err != nil {
		return mrb.SysFail(err)
	}
	// a FILETIME counts 100 ns intervals
	secs := func(ft windows.Filetime) float64 {
		return float64(uint64(ft.HighDateTime)<<32|uint64(ft.LowDateTime)) / 1e7
	}
	procData := mrb.GetModuleData(self).(*processData)
	return procData.tms.NewInstance(secs(user), secs(kernel), 0.0, 0.0)
}

type limitsMap = int

// checkLimitOption: no resource limits on Windows; the option is accepted
// and does nothing
func (runner *cmdRunner) checkLimitOption(limit int, option oruby.Value) {}

// parseOptionsOS: pgroup: a new process group (the child takes Ctrl-Break
// for itself); umask has no meaning here
func (runner *cmdRunner) parseOptionsOS(options oruby.Value) {
	if runner.pgroup != nil {
		if runner.cmd.SysProcAttr == nil {
			runner.cmd.SysProcAttr = &syscall.SysProcAttr{}
		}
		runner.cmd.SysProcAttr.CreationFlags |= windows.CREATE_NEW_PROCESS_GROUP
	}
	runner.cleanup = func() {}
}

// dupFd duplicates the handle fd, not inherited
func dupFd(fd int) (int, error) {
	p := windows.CurrentProcess()
	var h windows.Handle
	if err := windows.DuplicateHandle(p, windows.Handle(fd), p, &h, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return 0, err
	}
	return int(h), nil
}

// execPrepare: exec runs the command as a child (execCmd); chdir is done
// here, the standard streams it inherits are this process's
func (runner *cmdRunner) execPrepare() (func(), error) {
	restore := func() {}
	if dir := runner.cmd.Dir; dir != "" {
		old, err := os.Getwd()
		if err != nil {
			return restore, err
		}
		if err := os.Chdir(dir); err != nil {
			return restore, err
		}
		restore = func() { _ = os.Chdir(old) }
	}
	return restore, nil
}

// children: the handles of the spawned processes Process.wait reaps, by pid
// (a pid is reused once its last handle closes)
var (
	childrenMu sync.Mutex
	children   = map[int]windows.Handle{}
)

// TrackChild makes a child another gem started (open3) one Process.wait
// and Process.detach find
func TrackChild(pid int) {
	if h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)); err == nil {
		childrenMu.Lock()
		children[pid] = h
		childrenMu.Unlock()
	}
}

func (runner *cmdRunner) run() (int, error) {
	runner.mrb.FlushStdIO() // $stdout/$stderr first, as MRI's prefork
	if runner.err != nil {
		// a redirection target or chdir directory that is not there
		return 0, runner.err
	}
	c := runner.cmd
	shellCmdLine(c)
	if err := c.Start(); err != nil {
		return 0, err
	}
	pid := c.Process.Pid
	TrackChild(pid)
	return pid, nil
}

// setCmdLine: the command line CreateProcess gets, as is
func setCmdLine(a *syscall.SysProcAttr, line string) { a.CmdLine = line }

// shellCmdLine: the command line cmd.exe gets for a command string is the
// string as given, unquoted, as MRI passes it (Go would quote it as one
// argument, escaping its quotes)
func shellCmdLine(c *exec.Cmd) {
	if len(c.Args) == 3 && c.Args[0] == shellArgv0() && c.Args[1] == shellFlag {
		if c.SysProcAttr == nil {
			c.SysProcAttr = &syscall.SysProcAttr{}
		}
		c.SysProcAttr.CmdLine = `"` + c.Path + `" /c ` + c.Args[2]
		return
	}
	// an argument with a single quote is double-quoted, as MRI's
	// join_argv does (Go quotes only blanks and quotes): a Ruby child
	// splits its command line as MRI, where ' quotes too
	quoteNeeded := false
	for _, a := range c.Args {
		if strings.ContainsRune(a, '\'') {
			quoteNeeded = true
			break
		}
	}
	if !quoteNeeded || (c.SysProcAttr != nil && c.SysProcAttr.CmdLine != "") {
		return
	}
	parts := make([]string, len(c.Args))
	for i, a := range c.Args {
		e := syscall.EscapeArg(a)
		if strings.ContainsRune(a, '\'') && !strings.HasPrefix(e, `"`) {
			// trailing backslashes double before the closing quote
			t := len(e) - len(strings.TrimRight(e, `\`))
			e = `"` + e + strings.Repeat(`\`, t) + `"`
		}
		parts[i] = e
	}
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{}
	}
	c.SysProcAttr.CmdLine = strings.Join(parts, " ")
}

// platformGetShell: the command interpreter, as MRI's (COMSPEC)
func platformGetShell() string {
	if shell, ok := os.LookupEnv("COMSPEC"); ok && shell != "" {
		return shell
	}
	return os.Getenv("SystemRoot") + `\System32\cmd.exe`
}

func shellArgv0() string { return platformGetShell() }

// shellFlag: cmd.exe's option for a command string
const shellFlag = "/c"

// shellWords is MRI's win32 w32_spawn test: a command string runs in
// cmd.exe when it has a redirection, pipe or %VAR% outside quotes, or starts
// with a cmd.exe built-in; otherwise directly, split as Windows splits a
// command line. ok false: it needs the shell.
func shellWords(s string) ([]string, bool) {
	if hasRedirection(s) || isInternalCmd(s) {
		return nil, false
	}
	if strings.TrimSpace(s) == "" {
		return nil, true
	}
	words, err := windows.DecomposeCommandLine(s)
	if err != nil || len(words) == 0 {
		return nil, false
	}
	return words, true
}

// internalCommandLine: a cmd.exe built-in with arguments (system "echo",
// "hi") runs in cmd.exe, its arguments quoted as Windows quotes them
// (MRI's rb_w32_uaspawn)
func internalCommandLine(name string, args []string) (string, bool) {
	if !isInternalCmd(name) {
		return "", false
	}
	line := name
	for _, a := range args {
		line += " " + syscall.EscapeArg(a)
	}
	return line, true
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

// platformReaped: Go's cmd.Wait reaped the child; Process.wait(-1) must not
// find it again
func platformReaped(pid int) {
	childrenMu.Lock()
	h, ok := children[pid]
	delete(children, pid)
	childrenMu.Unlock()
	if ok {
		_ = windows.CloseHandle(h)
	}
}

// execCmd: Windows has no exec(2); as MRI does, the command runs as a child
// with this process's standard streams, and this process exits with its
// status
func execCmd(path string, args, env []string, attr *syscall.SysProcAttr) error {
	cmd := &exec.Cmd{Path: path, Args: args, Env: env, Stdin: stdstream.Get(0), Stdout: stdstream.Get(1), Stderr: stdstream.Get(2)}
	if attr != nil {
		a := *attr
		cmd.SysProcAttr = &a
	}
	shellCmdLine(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	err := cmd.Wait()
	if ee, ok := err.(*exec.ExitError); ok {
		os.Exit(ee.ExitCode())
	}
	if err != nil {
		return err
	}
	os.Exit(0)
	return nil
}

// platformWait waits for the child pid (-1 or 0: any spawned child) with
// WaitForSingleObject/WaitForMultipleObjects; WNOHANG: 0 while it runs
func platformWait(pid, flags int, lastState *status) (int, error) {
	const wnohang = 1
	timeout := uint32(windows.INFINITE)
	if flags&wnohang != 0 {
		timeout = 0
	}
	childrenMu.Lock()
	var pids []int
	var handles []windows.Handle
	if pid > 0 {
		h, ok := children[pid]
		if !ok {
			// not a child of ours, or one already reaped (MRI's win32
			// waitpid: its child table)
			childrenMu.Unlock()
			return -1, syscall.ECHILD
		}
		pids, handles = []int{pid}, []windows.Handle{h}
	} else {
		for p, h := range children {
			pids = append(pids, p)
			handles = append(handles, h)
			if len(handles) == 64 { // MAXIMUM_WAIT_OBJECTS
				break
			}
		}
	}
	childrenMu.Unlock()
	if len(handles) == 0 {
		return -1, syscall.ECHILD // as wait4: Process.waitall ends there
	}

	ev, err := windows.WaitForMultipleObjects(handles, false, timeout)
	if err != nil {
		return 0, err
	}
	if ev == uint32(syscall.Errno(windows.WAIT_TIMEOUT)) {
		return 0, nil
	}
	i := int(ev - windows.WAIT_OBJECT_0)
	if i < 0 || i >= len(handles) {
		return 0, syscall.EINVAL
	}
	var code uint32
	if err := windows.GetExitCodeProcess(handles[i], &code); err != nil {
		return 0, err
	}
	childrenMu.Lock()
	delete(children, pids[i])
	childrenMu.Unlock()
	_ = windows.CloseHandle(handles[i])

	lastState.Pid = pids[i]
	platformUpdateState(lastState, syscall.WaitStatus{ExitCode: code})
	return pids[i], nil
}

// platformUpdateState: an exit code is all a Windows process ends with;
// $?.to_i is it shifted left 8, as MRI's
func platformUpdateState(lastState *status, sysState interface{}) {
	ws, ok := sysState.(syscall.WaitStatus)
	if !ok {
		return
	}
	lastState.Exitstatus = int(ws.ExitCode)
	lastState.ToI = ws.ExitCode << 8
	lastState.IsCoredump = false
	lastState.IsExited = true
	lastState.IsSignaled = false
	lastState.IsStopped = false
	lastState.IsSucess = ws.ExitCode == 0
	lastState.platformData = &ws
	lastState.Stopsig = nil
	lastState.Termsig = nil
}

// platformKill: 0 checks that pid runs; INT and BREAK are Ctrl-C/Ctrl-Break
// to its process group (spawned with new_pgroup: true); KILL and TERM end it
func platformKill(pid, sig int) error {
	if pid == os.Getpid() {
		switch sig {
		case 9:
			os.Exit(0) // MRI's TerminateProcess(h, 0)
		case 0:
			return nil
		}
		// Ruby's signal handling is the delivery (Signal.__oruby_deliver__),
		// as in MRI there: no OS signal to send
		return nil
	}
	switch sig {
	case 2: // INT
		return windows.GenerateConsoleCtrlEvent(windows.CTRL_C_EVENT, uint32(pid))
	case 21: // BREAK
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
	case 9: // KILL: exit status 0, as MRI's win32 kill
		return windows.TerminateProcess(h, 0)
	case 15: // TERM
		return windows.TerminateProcess(h, 1)
	}
	return syscall.EINVAL
}

// platformSelfTarget: the signal reaches this process
func platformSelfTarget(pid int) bool { return pid == os.Getpid() || pid == 0 }

// setgroupsSys: no groups on Windows
func setgroupsSys(gids []int) error { return syscall.EWINDOWS }

// getuid, geteuid, getgid, getegid: Windows has no Unix ids; MRI's are 0
func getuid() int  { return 0 }
func geteuid() int { return 0 }
func getgid() int  { return 0 }
func getegid() int { return 0 }

// textModeOutput: a command's output as MRI reads it there, in text mode
// (the universal newline decorator: "\r\n" and "\r" are "\n")
func textModeOutput(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}
