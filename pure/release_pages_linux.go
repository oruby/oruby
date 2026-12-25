package pure

import (
	"bufio"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// ReleaseBootPages gives back the pages of the program file (code and
// read-only data, Go's function tables among it) that are in memory. Booting
// an application runs most of a large compiled program once and serving it
// runs a small part, which comes back from the page cache on its next use.
func (mrb *MrbState) ReleaseBootPages() {
	exe, err := os.Readlink("/proc/self/exe")
	if err != nil {
		return
	}
	f, err := os.Open("/proc/self/smaps")
	if err != nil {
		return
	}
	maps := programMappings(bufio.NewScanner(f), exe)
	_ = f.Close()
	for _, m := range maps {
		_, _, _ = syscall.Syscall(syscall.SYS_MADVISE, m[0], m[1]-m[0], syscall.MADV_DONTNEED)
	}
}

// programMappings lists the address ranges in a /proc/PID/smaps that map exe,
// cannot be written and hold no page of their own: a page the loader has
// relocated (a PIE's read-only data) differs from the file, and MADV_DONTNEED
// would lose it.
func programMappings(sc *bufio.Scanner, exe string) (maps [][2]uintptr) {
	var cur [2]uintptr
	ours := false
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		if !strings.HasSuffix(fields[0], ":") { // from-to perms offset dev inode path
			ours = false
			from, to, ok := strings.Cut(fields[0], "-")
			if !ok || len(fields) < 6 || strings.Contains(fields[1], "w") || strings.Join(fields[5:], " ") != exe {
				continue
			}
			a, err1 := strconv.ParseUint(from, 16, 64)
			b, err2 := strconv.ParseUint(to, 16, 64)
			if err1 == nil && err2 == nil && a < b {
				cur, ours = [2]uintptr{uintptr(a), uintptr(b)}, true
			}
			continue
		}
		if ours && fields[0] == "Anonymous:" {
			if fields[1] == "0" {
				maps = append(maps, cur)
			}
			ours = false
		}
	}
	return maps
}
