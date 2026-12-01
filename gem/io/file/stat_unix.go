package file

import (
	rt "github.com/oruby/oruby/rt"
	"golang.org/x/sys/unix"
	"os"
)

func statIsExecutableReal(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	uid := os.Getuid()

	if uid == 0 { // root: any execute bit (MRI's rb_stat_x)
		return rt.Bool(stat.Mode().Perm()&0111 != 0)
	}

	perm := stat.Mode().Perm()

	if uid == ext.uid {
		return rt.Bool((perm&0100 != 0))
	}
	if os.Getgid() == ext.gid {
		return rt.Bool((perm&0010 != 0))
	}

	return rt.Bool(perm&0001 != 0)
}

func statIsExecutable(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	euid := os.Geteuid()

	if euid == 0 { // root: any execute bit (MRI's rb_stat_x)
		return rt.Bool(stat.Mode().Perm()&0111 != 0)
	}

	perm := stat.Mode().Perm()

	if euid == ext.uid {
		return rt.Bool((perm&0100 != 0))
	}
	if os.Getegid() == ext.gid {
		return rt.Bool((perm&0010 != 0))
	}

	return rt.Bool(perm&0001 != 0)
}

func statIsGrpowned(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	if ext.gid == os.Getegid() {
		return rt.True
	}
	groups, err := os.Getgroups()
	if err == nil {
		for _, g := range groups {
			if g == ext.gid {
				return rt.True
			}
		}
	}
	return rt.False
}

func major(dev uint64) uint32 {
	return unix.Major(dev)
}

func minor(dev uint64) uint32 {
	return unix.Minor(dev)
}
