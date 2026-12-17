package file

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	rt "github.com/oruby/oruby/rt"
)

// getExtendedStat: what Windows has of a stat (MRI's win32 stat): the file
// index as inode, the drive as device, no owner or blocks; ctime is the
// creation time, as MRI's
func getExtendedStat(stat os.FileInfo) extendedStat {
	// the permission bits as MRI's win32 fileattr_to_unixmode makes them:
	// owner read, write unless read-only, execute for a directory or a
	// program; group and others get the owner's read and execute
	mode := uint32(0o400)
	if stat.Mode().Perm()&0o200 != 0 {
		mode |= 0o200
	}
	if winExecutable(stat) {
		mode |= 0o100
	}
	switch {
	case stat.Mode()&os.ModeSymlink != 0:
		mode |= 0o120000 | 0o100
	case stat.IsDir():
		mode |= 0o040000
	default:
		mode |= 0o100000
	}
	mode |= (mode & 0o500) >> 3
	mode |= (mode & 0o500) >> 6
	w, _ := stat.(*winInfo)
	switch {
	case stat.Mode()&os.ModeCharDevice != 0:
		mode = 0o020444 // NUL, CON: MRI's
	case w != nil && w.fstat && stat.Mode().IsRegular():
		// the CRT's _fstat: rw (r when read-only) for everyone
		mode = 0o100444 | uint32(stat.Mode().Perm()&0o200)*0o111/0o100
	}
	ext := extendedStat{
		mode:      mode,
		nlink:     1,
		atime:     stat.ModTime(),
		ctime:     stat.ModTime(),
		birthtime: stat.ModTime(),
	}
	if w != nil {
		ext.dev, ext.rdev = w.dev, w.dev
		w.load()
		ext.ino = w.ino
		if w.nlink > 0 {
			ext.nlink = w.nlink
		}
	}
	if s, ok := stat.Sys().(*syscall.Win32FileAttributeData); ok && s != nil {
		ext.atime = time.Unix(0, s.LastAccessTime.Nanoseconds())
		ext.ctime = time.Unix(0, s.CreationTime.Nanoseconds())
		ext.birthtime = ext.ctime
	}
	return ext
}

// executable: a directory, or a file whose extension runs (MRI's win32
// stat sets the execute bits so)
func winExecutable(stat os.FileInfo) bool {
	if stat.IsDir() {
		return true
	}
	switch strings.ToLower(filepath.Ext(stat.Name())) {
	case ".exe", ".com", ".bat", ".cmd":
		return true
	}
	return false
}

func statIsExecutable(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return rt.Bool(winExecutable(mrb.Data(self).(os.FileInfo)))
}

func statIsExecutableReal(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return rt.Bool(winExecutable(mrb.Data(self).(os.FileInfo)))
}

// no groups on Windows: false, as MRI's
func statIsGrpowned(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return rt.False
}

func major(dev uint64) uint32 { return 0 }

func minor(dev uint64) uint32 { return 0 }

// getuid, geteuid, getgid, getegid: Windows has no Unix ids; MRI's are 0
func getuid() int  { return 0 }
func geteuid() int { return 0 }
func getgid() int  { return 0 }
func getegid() int { return 0 }

// permBits: the permission bits MRI's win32 stat makes (getExtendedStat)
func permBits(stat os.FileInfo) os.FileMode {
	return os.FileMode(getExtendedStat(stat).mode & 0o777)
}
