package file

import (
	rt "github.com/oruby/oruby/rt"
	"os"
	"syscall"
	"time"
)

func getExtendedStat(stat os.FileInfo) extendedStat {
	s, ok := stat.Sys().(*syscall.Win32FileAttributeData)
	if !ok || s == nil {
		return extendedStat{
			nlink: 1,
			atime: stat.ModTime(),
			ctime: stat.ModTime(),
		}
	}
	return extendedStat{
		ino:     0,
		dev:     0x2,
		nlink:   1,
		uid:     0,
		gid:     0,
		rdev:    0x2,
		blksize: 0,
		blocks:  0,
		atime:   time.Since(time.Unix(0, stat.LastAccessTime.Nanoseconds())),
		ctime:   time.Since(time.Unix(0, stat.CreationTime.Nanoseconds())),
	}
}

func statIsExecutable(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&0111 != 0)
}

func statIsExecutableReal(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&0111 != 0)
}

func statIsGrpowned(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return rt.False
}

func major(dev uint64) uint32 {
	return 0
}

func minor(dev uint64) uint32 {
	return 0
}
