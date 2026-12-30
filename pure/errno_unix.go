//go:build !windows

package pure

import (
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// errnoAliases are second names of a code.
var errnoAliases = func() map[string]syscall.Errno {
	if runtime.GOOS == "darwin" {
		return map[string]syscall.Errno{"ELAST": 107}
	}
	return map[string]syscall.Errno{"EDEADLOCK": syscall.EDEADLK, "ENOTSUP": syscall.EOPNOTSUPP}
}()

// platformErrnos are the codes the system has besides those of every one.
func platformErrnos() []errnoClass {
	var list []errnoClass
	for code := syscall.Errno(1); code < 200; code++ {
		name := unix.ErrnoName(code)
		if code == 107 && runtime.GOOS == "darwin" {
			name = "ENOTCAPABLE" // newer than x/sys's list
		}
		if name == "ELAST" {
			name = "EQFULL"
		}
		if name != "" && strings.Contains(" "+errnoForeign+" ", " "+name+" ") {
			list = append(list, errnoClass{name, code})
		}
	}
	return list
}
