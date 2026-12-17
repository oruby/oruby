//go:build unix

package pure

import "syscall"

// evalServerAttr starts the eval compiler in a process group of its own, so
// that Process.wait with no pid (which waits on the program's own group)
// waits for the children Ruby started, not for it.
func evalServerAttr() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setpgid: true} }
