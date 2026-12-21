//go:build windows

package service

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/debug"
	"golang.org/x/sys/windows/svc/eventlog"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/oruby/oruby"
)

// The service's settings are values of its Parameters key (readable, not
// secret); its secrets are DPAPI blobs in a key only SYSTEM, the
// Administrators and the service itself may open.
const (
	secretsRoot  = `SOFTWARE\oruby\services`
	envName      = "ORUBY_SERVICE"
	envStop      = "ORUBY_SERVICE_STOP"
	valDir       = "AppDirectory"
	valArgs      = "Arguments"
	valStop      = "StopTimeout"
	valPath      = "Path"
	valEnv       = "Environment"
	scopeMachine = 'M' // encrypted for the machine, at install (an administrator)
	scopeService = 'U' // encrypted for the service's account, at its first start

	// file rights: read & execute, and modify (icacls RX and M)
	fileReadExecute = 0x1200A9
	fileModify      = 0x1301BF
)

func paramsKey(name string) string {
	return `SYSTEM\CurrentControlSet\Services\` + name + `\Parameters`
}

// Command runs `oruby service ARGS...`; needCommand: install wants a
// command after -- (an application exe built by oruby runs itself without)
func Command(args []string, needCommand bool) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		return usage()
	}
	sub, rest := args[0], args[1:]
	if sub != "install" && sub != "set-secret" && len(rest) != 1 {
		return usage()
	}
	var err error
	switch sub {
	case "install":
		err = install(rest, needCommand)
	case "remove", "uninstall":
		err = remove(rest[0])
	case "start":
		err = start(rest[0])
	case "stop":
		err = stop(rest[0])
	case "restart":
		if err = stop(rest[0]); err == nil {
			err = start(rest[0])
		}
	case "status":
		err = status(rest[0])
	case "set-secret":
		if len(rest) != 2 {
			return usage()
		}
		err = setSecret(rest[0], rest[1])
	case "run":
		err = runService(rest[0])
	default:
		return usage()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "oruby service %s: %v\n", sub, err)
		if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			fmt.Fprintln(os.Stderr, "(run it from an elevated prompt: Run as administrator)")
		}
		return 1
	}
	return 0
}

type installOptions struct {
	name, dir, account, display, desc string
	secrets, env                      []string
	stopTimeout                       int
	manual                            bool
	command                           []string
}

func parseInstall(args []string) (*installOptions, error) {
	o := &installOptions{stopTimeout: 30}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			o.command = args[i+1:]
			break
		}
		flag, val, hasVal := strings.Cut(a, "=")
		takes := map[string]*string{"--dir": &o.dir, "--account": &o.account, "--display-name": &o.display, "--description": &o.desc}
		switch {
		case takes[flag] != nil || flag == "--secret" || flag == "--env" || flag == "--stop-timeout":
			if !hasVal {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("%s needs a value", flag)
				}
				i++
				val = args[i]
			}
			switch flag {
			case "--secret":
				o.secrets = append(o.secrets, val)
			case "--env":
				if k, _, ok := strings.Cut(val, "="); !ok || k == "" || strings.EqualFold(k, "PATH") {
					return nil, fmt.Errorf("--env %s: NAME=VALUE (not PATH: install with the PATH the app needs)", val)
				}
				o.env = append(o.env, val)
			case "--stop-timeout":
				n, err := strconv.Atoi(val)
				if err != nil || n <= 0 {
					return nil, fmt.Errorf("--stop-timeout: %q is no number of seconds", val)
				}
				o.stopTimeout = n
			default:
				*takes[flag] = val
			}
		case a == "--manual":
			o.manual = true
		case strings.HasPrefix(a, "-"):
			return nil, fmt.Errorf("unknown option %s", a)
		case o.name == "":
			o.name = a
		default:
			return nil, fmt.Errorf("unexpected %q (the command goes after --)", a)
		}
	}
	if o.name == "" {
		return nil, errors.New("no service name")
	}
	for _, a := range o.command {
		if a == "" {
			return nil, errors.New("an empty command argument cannot be stored")
		}
	}
	return o, nil
}

// accountName is the service account for --account
func accountName(account, name string) (string, error) {
	switch strings.ToLower(account) {
	case "", "virtual":
		return `NT SERVICE\` + name, nil
	case "localservice", `nt authority\localservice`:
		return `NT AUTHORITY\LocalService`, nil
	case "networkservice", `nt authority\networkservice`:
		return `NT AUTHORITY\NetworkService`, nil
	case "localsystem", "system":
		return "LocalSystem", nil
	}
	return "", fmt.Errorf("--account %s: virtual, LocalService, NetworkService or LocalSystem", account)
}

func install(args []string, needCommand bool) error {
	o, err := parseInstall(args)
	if err != nil {
		return err
	}
	if needCommand && len(o.command) == 0 {
		return errors.New("no command: oruby service install NAME -- bin/rails server -e production")
	}
	account, err := accountName(o.account, o.name)
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if o.dir == "" {
		o.dir = "."
	}
	if o.dir, err = filepath.Abs(o.dir); err != nil {
		return err
	}
	if fi, err := os.Stat(o.dir); err != nil || !fi.IsDir() {
		return fmt.Errorf("--dir %s: no directory", o.dir)
	}
	// the secrets first: nothing is installed when one is missing
	values, err := readSecrets(o.secrets)
	if err != nil {
		return err
	}

	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	if s, err := m.OpenService(o.name); err == nil {
		s.Close()
		return fmt.Errorf("service %s exists (oruby service remove %s first)", o.name, o.name)
	}
	start := uint32(mgr.StartAutomatic)
	if o.manual {
		start = mgr.StartManual
	}
	display := o.display
	if display == "" {
		display = o.name
	}
	desc := o.desc
	if desc == "" {
		desc = "oruby " + strings.Join(o.command, " ") + " in " + o.dir
	}
	s, err := m.CreateService(o.name, exe, mgr.Config{
		StartType:        start,
		DisplayName:      display,
		Description:      desc,
		ServiceStartName: account,
		SidType:          windows.SERVICE_SID_TYPE_UNRESTRICTED,
		DelayedAutoStart: !o.manual,
	}, "service", "run", o.name)
	if err != nil {
		return err
	}
	defer s.Close()
	ok := false
	defer func() {
		if !ok {
			_ = s.Delete()
			_ = registry.DeleteKey(registry.LOCAL_MACHINE, secretsRoot+`\`+o.name)
		}
	}()

	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, paramsKey(o.name), registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	err = k.SetStringValue(valDir, o.dir)
	if err == nil && len(o.command) > 0 {
		err = k.SetStringsValue(valArgs, o.command)
	}
	if err == nil {
		err = k.SetDWordValue(valStop, uint32(o.stopTimeout))
	}
	// the app's PATH is the one it was installed (and tried) with: a C
	// extension's DLLs (MSYS2's ucrt64\bin) are found through it
	if err == nil && os.Getenv("PATH") != "" {
		err = k.SetStringValue(valPath, os.Getenv("PATH"))
	}
	if err == nil && len(o.env) > 0 {
		err = k.SetStringsValue(valEnv, o.env)
	}
	k.Close()
	if err != nil {
		return err
	}
	// a failure (a crash, or an exit with an error status) restarts it
	err = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 60 * time.Second},
	}, 24*60*60)
	if err == nil {
		err = s.SetRecoveryActionsOnNonCrashFailures(true)
	}
	if err != nil {
		return err
	}

	sid, err := serviceSID(o.name)
	if err != nil {
		return err
	}
	for _, sub := range []string{"log", "tmp"} {
		_ = os.MkdirAll(filepath.Join(o.dir, sub), 0o755)
	}
	read, write := accessDirs(o.dir, exe)
	for _, d := range read {
		if err := setAccess(d, sid, fileReadExecute, windows.GRANT_ACCESS); err != nil {
			return fmt.Errorf("granting %s read access: %w", d, err)
		}
	}
	for _, d := range write {
		if err := setAccess(d, sid, fileModify, windows.GRANT_ACCESS); err != nil {
			return fmt.Errorf("granting %s write access: %w", d, err)
		}
	}
	if err := storeSecrets(o.name, sid, values); err != nil {
		return err
	}
	if err := eventlog.InstallAsEventCreate(o.name, eventlog.Error|eventlog.Warning|eventlog.Info); err != nil &&
		!strings.Contains(err.Error(), "already exists") {
		return err
	}
	ok = true
	fmt.Printf("installed service %s (%s): oruby %s\n  in %s, log %s\n",
		o.name, account, strings.Join(o.command, " "), o.dir, filepath.Join(o.dir, "log", "service.log"))
	if len(values) > 0 {
		fmt.Printf("  secrets: %s\n", strings.Join(o.secrets, ", "))
	}
	fmt.Printf("start it: oruby service start %s\n", o.name)
	return nil
}

// serviceSID is the service's own SID (NT SERVICE\name), which its process
// has whatever account it runs as (SERVICE_SID_TYPE_UNRESTRICTED)
func serviceSID(name string) (*windows.SID, error) {
	sid, _, _, err := windows.LookupSID("", `NT SERVICE\`+name)
	return sid, err
}

// accessDirs are the directories the service reads (the application and
// oruby's) and writes (log/, tmp/, storage/ and db/: what a Rails app
// writes), those that exist
func accessDirs(dir, exe string) (read, write []string) {
	read = []string{dir, filepath.Dir(filepath.Dir(exe))}
	for _, sub := range []string{"log", "tmp", "storage", "db"} {
		d := filepath.Join(dir, sub)
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			write = append(write, d)
		}
	}
	return read, write
}

// setAccess adds an inheritable allow entry for sid to path's access list
// (GRANT_ACCESS), or takes sid's entries out of it (REVOKE_ACCESS)
func setAccess(path string, sid *windows.SID, mask windows.ACCESS_MASK, mode windows.ACCESS_MODE) error {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	old, _, err := sd.DACL()
	if err != nil {
		return err
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: mask,
		AccessMode:        mode,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_UNKNOWN,
			TrusteeValue: windows.TrusteeValueFromSID(sid),
		},
	}}, old)
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

// readSecrets asks for each secret on the console (not echoed), or reads
// one line each from stdin when it is no console (op read ... | oruby ...)
func readSecrets(names []string) (map[string]string, error) {
	values := map[string]string{}
	if len(names) == 0 {
		return values, nil
	}
	in := windows.Handle(os.Stdin.Fd())
	var mode uint32
	console := windows.GetConsoleMode(in, &mode) == nil
	r := bufio.NewReader(os.Stdin)
	for _, n := range names {
		if console {
			fmt.Fprintf(os.Stderr, "%s: ", n)
			_ = windows.SetConsoleMode(in, mode&^windows.ENABLE_ECHO_INPUT)
		}
		line, err := r.ReadString('\n')
		if console {
			_ = windows.SetConsoleMode(in, mode)
			fmt.Fprintln(os.Stderr)
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if err != nil && err != io.EOF {
				return nil, err
			}
			return nil, fmt.Errorf("secret %s: no value", n)
		}
		values[n] = line
	}
	return values, nil
}

// storeSecrets encrypts values for the machine into the service's secrets
// key, which only SYSTEM, the Administrators and the service may open; the
// service encrypts them again for its own account when it first starts
func storeSecrets(name string, sid *windows.SID, values map[string]string) error {
	if len(values) == 0 {
		return nil
	}
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, secretsRoot+`\`+name, registry.ALL_ACCESS)
	if err != nil {
		return err
	}
	defer k.Close()
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;KA;;;SY)(A;OICI;KA;;;BA)(A;OICI;0x2001f;;;" + sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	err = windows.SetSecurityInfo(windows.Handle(k), windows.SE_REGISTRY_KEY,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
	if err != nil {
		return err
	}
	for n, v := range values {
		blob, err := protect([]byte(v), name, true)
		if err != nil {
			return fmt.Errorf("encrypting %s: %w", n, err)
		}
		if err := k.SetBinaryValue(n, append([]byte{scopeMachine}, blob...)); err != nil {
			return err
		}
	}
	return nil
}

// protect is DPAPI's CryptProtectData, for the machine or the calling
// account, bound to the service's name (a blob copied to another service
// does not decrypt)
func protect(data []byte, name string, machine bool) ([]byte, error) {
	flags := uint32(windows.CRYPTPROTECT_UI_FORBIDDEN)
	if machine {
		flags |= windows.CRYPTPROTECT_LOCAL_MACHINE
	}
	return dpapi(data, name, flags, true)
}

func unprotect(data []byte, name string) ([]byte, error) {
	return dpapi(data, name, windows.CRYPTPROTECT_UI_FORBIDDEN, false)
}

func dpapi(data []byte, name string, flags uint32, encrypt bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty")
	}
	ent := []byte("oruby-service:" + strings.ToLower(name))
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	entropy := windows.DataBlob{Size: uint32(len(ent)), Data: &ent[0]}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&in, nil, &entropy, 0, nil, flags, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, &entropy, 0, nil, flags, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	b := unsafe.Slice(out.Data, out.Size)
	res := bytes.Clone(b)
	clear(b)
	return res, nil
}

func setSecret(name, secret string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	s, err := m.OpenService(name)
	m.Disconnect()
	if err != nil {
		return fmt.Errorf("service %s: %w", name, err)
	}
	s.Close()
	values, err := readSecrets([]string{secret})
	if err != nil {
		return err
	}
	sid, err := serviceSID(name)
	if err != nil {
		return err
	}
	if err := storeSecrets(name, sid, values); err != nil {
		return err
	}
	fmt.Printf("secret %s of service %s set: restart the service to use it\n", secret, name)
	return nil
}

func remove(name string) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return fmt.Errorf("service %s: %w", name, err)
	}
	defer s.Close()
	if st, err := s.Query(); err == nil && st.State != svc.Stopped {
		if err := stopService(s, name); err != nil {
			return err
		}
	}
	// what install granted goes too (the service SID is known while the
	// service exists)
	var revokeErr error
	if cfg, err := readConfig(name); err == nil {
		if sid, err := serviceSID(name); err == nil {
			if exe, err := os.Executable(); err == nil {
				read, write := accessDirs(cfg.dir, exe)
				for _, d := range append(write, read...) {
					if err := setAccess(d, sid, 0, windows.REVOKE_ACCESS); err != nil {
						revokeErr = errors.Join(revokeErr, fmt.Errorf("%s: %w", d, err))
					}
				}
			}
		}
	}
	if err := s.Delete(); err != nil {
		return err
	}
	if revokeErr != nil {
		fmt.Fprintf(os.Stderr, "oruby service remove: access entries left: %v\n", revokeErr)
	}
	if err := registry.DeleteKey(registry.LOCAL_MACHINE, secretsRoot+`\`+name); err != nil && !errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return fmt.Errorf("removing its secrets: %w", err)
	}
	_ = eventlog.Remove(name)
	fmt.Printf("removed service %s\n", name)
	return nil
}

func openService(name string) (*mgr.Mgr, *mgr.Service, error) {
	m, err := mgr.Connect()
	if err != nil {
		return nil, nil, err
	}
	s, err := m.OpenService(name)
	if err != nil {
		m.Disconnect()
		return nil, nil, fmt.Errorf("service %s: %w", name, err)
	}
	return m, s, nil
}

func start(name string) error {
	m, s, err := openService(name)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	if err := s.Start(); err != nil {
		return err
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		st, err := s.Query()
		if err != nil {
			return err
		}
		switch st.State {
		case svc.Running:
			fmt.Printf("service %s running (pid %d)\n", name, st.ProcessId)
			return nil
		case svc.Stopped:
			return fmt.Errorf("service %s stopped at once (exit %d): see %s", name, exitCode(st), logPath(name))
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("service %s still starting", name)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func exitCode(st svc.Status) uint32 {
	if st.Win32ExitCode == uint32(windows.ERROR_SERVICE_SPECIFIC_ERROR) {
		return st.ServiceSpecificExitCode
	}
	return st.Win32ExitCode
}

func stop(name string) error {
	m, s, err := openService(name)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	return stopService(s, name)
}

func stopService(s *mgr.Service, name string) error {
	st, err := s.Control(svc.Stop)
	if err != nil {
		if errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			fmt.Printf("service %s is not running\n", name)
			return nil
		}
		return err
	}
	wait := time.Duration(readConfigTimeout(name)+15) * time.Second
	deadline := time.Now().Add(wait)
	for st.State != svc.Stopped {
		if time.Now().After(deadline) {
			return fmt.Errorf("service %s did not stop in %s", name, wait)
		}
		time.Sleep(300 * time.Millisecond)
		if st, err = s.Query(); err != nil {
			return err
		}
	}
	fmt.Printf("service %s stopped\n", name)
	return nil
}

func status(name string) error {
	m, s, err := openService(name)
	if err != nil {
		return err
	}
	defer m.Disconnect()
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return err
	}
	states := map[svc.State]string{svc.Stopped: "stopped", svc.StartPending: "starting", svc.StopPending: "stopping",
		svc.Running: "running", svc.ContinuePending: "continuing", svc.PausePending: "pausing", svc.Paused: "paused"}
	fmt.Printf("%s: %s", name, states[st.State])
	if st.State == svc.Running {
		fmt.Printf(" (pid %d)", st.ProcessId)
	} else if c := exitCode(st); st.State == svc.Stopped && c != 0 {
		fmt.Printf(" (exit %d)", c)
	}
	fmt.Println()
	if c, err := s.Config(); err == nil {
		fmt.Printf("  account %s, start %s\n", c.ServiceStartName, map[uint32]string{mgr.StartAutomatic: "automatic",
			mgr.StartManual: "manual", mgr.StartDisabled: "disabled"}[c.StartType])
	}
	if cfg, err := readConfig(name); err == nil {
		fmt.Printf("  oruby %s\n  in %s\n  log %s\n", strings.Join(cfg.args, " "), cfg.dir, logPath(name))
		if len(cfg.env) > 0 {
			fmt.Printf("  env %s\n", strings.Join(cfg.env, " "))
		}
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, secretsRoot+`\`+name, registry.QUERY_VALUE); err == nil {
		if names, err := k.ReadValueNames(0); err == nil && len(names) > 0 {
			fmt.Printf("  secrets %s\n", strings.Join(names, ", "))
		}
		k.Close()
	}
	return nil
}

type config struct {
	dir         string
	args        []string
	path        string
	env         []string
	stopTimeout time.Duration
}

func readConfig(name string) (*config, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, paramsKey(name), registry.QUERY_VALUE)
	if err != nil {
		return nil, fmt.Errorf("service %s settings: %w", name, err)
	}
	defer k.Close()
	c := &config{stopTimeout: 30 * time.Second}
	if c.dir, _, err = k.GetStringValue(valDir); err != nil {
		return nil, fmt.Errorf("service %s settings: %s: %w", name, valDir, err)
	}
	c.args, _, _ = k.GetStringsValue(valArgs)
	c.path, _, _ = k.GetStringValue(valPath)
	c.env, _, _ = k.GetStringsValue(valEnv)
	if n, _, err := k.GetIntegerValue(valStop); err == nil && n > 0 {
		c.stopTimeout = time.Duration(n) * time.Second
	}
	return c, nil
}

func readConfigTimeout(name string) int {
	if c, err := readConfig(name); err == nil {
		return int(c.stopTimeout / time.Second)
	}
	return 30
}

func logPath(name string) string {
	if c, err := readConfig(name); err == nil {
		return filepath.Join(c.dir, "log", "service.log")
	}
	return "log/service.log"
}

// runService is the service process: under the service manager it reports
// there, from a console it runs in the foreground (Ctrl-C stops it)
func runService(name string) error {
	h := &handler{name: name}
	isService, err := svc.IsWindowsService()
	if err != nil {
		return err
	}
	if !isService {
		h.console = true
		return debug.Run(name, h)
	}
	if l, err := eventlog.Open(name); err == nil {
		h.elog = l
		defer l.Close()
	}
	return svc.Run(name, h)
}

type handler struct {
	name    string
	console bool
	elog    *eventlog.Log
	log     io.Writer
}

// logf writes to log/service.log (and the console), and to the event log
func (h *handler) logf(kind uint32, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	line := time.Now().Format("2006-01-02 15:04:05") + " [oruby service " + h.name + "] " + msg + "\n"
	if h.log != nil {
		io.WriteString(h.log, line)
	}
	if h.console {
		io.WriteString(os.Stderr, line)
	}
	if h.elog != nil {
		switch kind {
		case eventlog.Error:
			h.elog.Error(1, msg)
		case eventlog.Warning:
			h.elog.Warning(1, msg)
		default:
			h.elog.Info(1, msg)
		}
	}
}

// Execute runs the application as a child oruby and stops it on request:
// an event it inherits is set, and it takes that as SIGINT (Child)
func (h *handler) Execute(_ []string, req <-chan svc.ChangeRequest, st chan<- svc.Status) (bool, uint32) {
	st <- svc.Status{State: svc.StartPending, WaitHint: 10000}
	cfg, err := readConfig(h.name)
	if err != nil {
		h.logf(eventlog.Error, "%v", err)
		return true, 1
	}
	if err := os.MkdirAll(filepath.Join(cfg.dir, "log"), 0o755); err != nil {
		h.logf(eventlog.Error, "%v", err)
		return true, 1
	}
	logFile, err := os.OpenFile(filepath.Join(cfg.dir, "log", "service.log"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		h.logf(eventlog.Error, "log: %v", err)
		return true, 1
	}
	defer logFile.Close()
	h.log = logFile

	sa := &windows.SecurityAttributes{InheritHandle: 1}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	ev, err := windows.CreateEvent(sa, 1, 0, nil)
	if err != nil {
		h.logf(eventlog.Error, "stop event: %v", err)
		return true, 1
	}
	defer windows.CloseHandle(ev)

	exe, err := os.Executable()
	if err != nil {
		h.logf(eventlog.Error, "%v", err)
		return true, 1
	}
	cmd := exec.Command(exe, cfg.args...)
	cmd.Dir = cfg.dir
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if h.console {
		cmd.Stdout, cmd.Stderr = io.MultiWriter(logFile, os.Stdout), io.MultiWriter(logFile, os.Stderr)
	}
	env := make([]string, 0, len(os.Environ())+2)
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if cfg.path != "" && strings.EqualFold(k, "PATH") {
			continue
		}
		if !strings.EqualFold(k, envName) && !strings.EqualFold(k, envStop) {
			env = append(env, e)
		}
	}
	if cfg.path != "" {
		env = append(env, "PATH="+cfg.path)
	}
	// --env settings over the service's environment
	for _, e := range cfg.env {
		k, _, _ := strings.Cut(e, "=")
		env = slices.DeleteFunc(env, func(x string) bool { xk, _, _ := strings.Cut(x, "="); return strings.EqualFold(xk, k) })
		env = append(env, e)
	}
	cmd.Env = append(env, envName+"="+h.name, envStop+"="+strconv.FormatUint(uint64(ev), 10))
	cmd.SysProcAttr = &syscall.SysProcAttr{AdditionalInheritedHandles: []syscall.Handle{syscall.Handle(ev)}}
	if err := cmd.Start(); err != nil {
		h.logf(eventlog.Error, "starting oruby %s: %v", strings.Join(cfg.args, " "), err)
		return true, 2
	}
	h.logf(eventlog.Info, "started oruby %s (pid %d) in %s", strings.Join(cfg.args, " "), cmd.Process.Pid, cfg.dir)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	st <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	for {
		select {
		case err := <-done:
			code := cmd.ProcessState.ExitCode()
			if code == 0 {
				h.logf(eventlog.Warning, "the application ended (exit 0)")
				return false, 0
			}
			// an error status: the service manager restarts it
			h.logf(eventlog.Error, "the application failed: %v", err)
			return true, uint32(code)
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				st <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				st <- svc.Status{State: svc.StopPending, WaitHint: uint32((cfg.stopTimeout + 5*time.Second).Milliseconds())}
				h.logf(eventlog.Info, "stopping (SIGINT, %s to end)", cfg.stopTimeout)
				_ = windows.SetEvent(ev)
				select {
				case <-done:
					h.logf(eventlog.Info, "stopped (exit %d)", cmd.ProcessState.ExitCode())
				case <-time.After(cfg.stopTimeout):
					h.logf(eventlog.Warning, "the application did not end in %s: ended it", cfg.stopTimeout)
					_ = cmd.Process.Kill()
					<-done
				}
				return false, 0
			}
		}
	}
}

// Child prepares the application process of a service (ORUBY_SERVICE set
// by the service): its secrets are decrypted into memory, and the stop
// event it inherited becomes SIGINT. The variables go from the environment:
// the application's own children are no part of the service.
func Child() {
	name := os.Getenv(envName)
	if name == "" {
		return
	}
	stopHandle := os.Getenv(envStop)
	os.Unsetenv(envName)
	os.Unsetenv(envStop)
	values, err := loadSecrets(name)
	if err != nil {
		fmt.Fprintf(os.Stderr, "oruby service %s: secrets: %v\n", name, err)
	}
	useSecrets(values)
	if n, err := strconv.ParseUint(stopHandle, 10, 64); err == nil {
		ev := windows.Handle(n)
		_ = windows.SetHandleInformation(ev, windows.HANDLE_FLAG_INHERIT, 0)
		go func() {
			if ev, err := windows.WaitForSingleObject(ev, windows.INFINITE); err != nil || ev != windows.WAIT_OBJECT_0 {
				return
			}
			// as Ctrl-C: Interrupt, or the app's trap (Puma stops gracefully);
			// Ruby may not be up yet
			for !oruby.PostSignal(syscall.SIGINT) {
				time.Sleep(100 * time.Millisecond)
			}
		}()
	}
}

// loadSecrets decrypts the service's secrets; one still encrypted for the
// machine (install) is encrypted again for the service's own account
func loadSecrets(name string) (map[string]string, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, secretsRoot+`\`+name, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		if errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
			return nil, nil
		}
		return nil, err
	}
	defer k.Close()
	names, err := k.ReadValueNames(0)
	if err != nil {
		return nil, err
	}
	values := map[string]string{}
	var errs []error
	for _, n := range names {
		blob, _, err := k.GetBinaryValue(n)
		if err != nil || len(blob) < 2 {
			errs = append(errs, fmt.Errorf("%s: unreadable", n))
			continue
		}
		plain, err := unprotect(blob[1:], name)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", n, err))
			continue
		}
		values[n] = string(plain)
		if blob[0] == scopeMachine {
			if own, err := protect(plain, name, false); err == nil {
				_ = k.SetBinaryValue(n, append([]byte{scopeService}, own...))
			}
		}
		clear(plain)
	}
	return values, errors.Join(errs...)
}
