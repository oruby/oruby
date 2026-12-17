package file

import (
	"fmt"
	rt "github.com/oruby/oruby/rt"
	"os"
	"runtime"
	"strconv"
	"time"
)

func initFileStat(mrb *rt.MrbState, fileClass rt.RClass) {
	fileStat := mrb.DefineClassUnder(fileClass, "Stat", mrb.ObjectClass())
	fileStat.AttachType(os.Stat)
	fileStat.Include(mrb.ModuleGet("Comparable"))

	fileStat.DefineMethod("initialize", statInit, mrb.ArgsReq(1))
	fileStat.DefineMethod("<=>", statComp, mrb.ArgsReq(1))
	fileStat.DefineMethod("atime", statAtime, mrb.ArgsNone())
	fileStat.DefineMethod("birthtime", statBirthtime, mrb.ArgsNone())
	fileStat.DefineMethod("blksize", statBlksize, mrb.ArgsNone())
	fileStat.DefineMethod("blockdev?", statIsBlockdev, mrb.ArgsNone())
	fileStat.DefineMethod("blocks", statBlocks, mrb.ArgsNone())
	fileStat.DefineMethod("chardev?", statIsChardev, mrb.ArgsNone())
	fileStat.DefineMethod("ctime", statCtime, mrb.ArgsNone())
	fileStat.DefineMethod("dev", statDev, mrb.ArgsNone())
	fileStat.DefineMethod("dev_major", statDevMajor, mrb.ArgsNone())
	fileStat.DefineMethod("dev_minor", statDevMinor, mrb.ArgsNone())
	fileStat.DefineMethod("directory?", statIsDirectory, mrb.ArgsNone())
	fileStat.DefineMethod("empty?", statIsZero, mrb.ArgsNone())
	fileStat.DefineMethod("executable?", statIsExecutable, mrb.ArgsNone())
	fileStat.DefineMethod("executable_real?", statIsExecutableReal, mrb.ArgsNone())
	fileStat.DefineMethod("file?", statIsFile, mrb.ArgsNone())
	fileStat.DefineMethod("ftype", statFtype, mrb.ArgsNone())
	fileStat.DefineMethod("gid", statGid, mrb.ArgsNone())
	fileStat.DefineMethod("grpowned?", statIsGrpowned, mrb.ArgsNone())
	fileStat.DefineMethod("ino", statIno, mrb.ArgsNone())
	fileStat.DefineMethod("inspect", statInspect, mrb.ArgsNone())
	fileStat.DefineMethod("mode", statMode, mrb.ArgsNone())
	fileStat.DefineMethod("mtime", statMtime, mrb.ArgsNone())
	fileStat.DefineMethod("nlink", statNlink, mrb.ArgsNone())
	fileStat.DefineMethod("owned?", statIsOwned, mrb.ArgsNone())
	fileStat.DefineMethod("pipe?", statIsPipe, mrb.ArgsNone())
	fileStat.DefineMethod("rdev", statRdev, mrb.ArgsNone())
	fileStat.DefineMethod("rdev_major", statIsRdevMajor, mrb.ArgsNone())
	fileStat.DefineMethod("rdev_minor", statIsRdevMinor, mrb.ArgsNone())
	fileStat.DefineMethod("readable?", statIsReadable, mrb.ArgsNone())
	fileStat.DefineMethod("readable_real?", statIsReadableReal, mrb.ArgsNone())
	fileStat.DefineMethod("setgid?", statIsSetgid, mrb.ArgsNone())
	fileStat.DefineMethod("setuid?", statIsSetuid, mrb.ArgsNone())
	fileStat.DefineMethod("size", statSize, mrb.ArgsNone())
	fileStat.DefineMethod("size?", statSizeQ, mrb.ArgsNone())
	fileStat.DefineMethod("socket?", statIsSocket, mrb.ArgsNone())
	fileStat.DefineMethod("sticky?", statIsSticky, mrb.ArgsNone())
	fileStat.DefineMethod("symlink?", statIsSymlink, mrb.ArgsNone())
	fileStat.DefineMethod("uid", statUid, mrb.ArgsNone())
	fileStat.DefineMethod("world_readable?", statIsWorldReadable, mrb.ArgsNone())
	fileStat.DefineMethod("world_writable?", statIsWorldWritable, mrb.ArgsNone())
	fileStat.DefineMethod("writable?", statIsWritable, mrb.ArgsNone())
	fileStat.DefineMethod("writable_real?", statIsWritableReal, mrb.ArgsNone())
	fileStat.DefineMethod("zero?", statIsZero, mrb.ArgsNone())
}

// extendedStat is for platform support to fill this struct using syscall
type extendedStat struct {
	ino       uint64
	dev       uint64
	mode      uint32
	nlink     uint64
	uid       int
	gid       int
	rdev      uint64
	blksize   int64
	blocks    int64
	atime     time.Time
	ctime     time.Time
	birthtime time.Time
}

func statFirst(mrb *rt.MrbState) (os.FileInfo, error) {
	return getStat(mrb, mrb.GetArgsFirst())
}

func statInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	info, err := statFirst(mrb)
	if err != nil {
		return mrb.SysFail(err)
	}
	mrb.DataSetInterface(self, info)
	return self
}

func statComp(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	other, err := statFirst(mrb)
	if err != nil {
		return mrb.NilValue()
	}
	stat := mrb.Data(self).(os.FileInfo)

	if stat.ModTime().Before(other.ModTime()) {
		return rt.Integer(-1)
	}

	if stat.ModTime().After(other.ModTime()) {
		return rt.Integer(1)
	}

	return rt.Integer(0)
}

func statAtime(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	if ext.atime.IsZero() {
		return mrb.NilValue()
	}
	return mrb.Value(ext.atime)
}

func statBirthtime(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	bt := birthtimeOf(stat, ext)
	if bt.IsZero() {
		if runtime.GOOS == "linux" {
			// MRI: statx has no birth time on this file system
			return mrb.Raise(mrb.ClassGet("NotImplementedError"), "birthtime is unimplemented on this filesystem")
		}
		return mrb.NilValue()
	}
	return mrb.Value(bt)
}

func statBlksize(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	if ext.blksize == 0 {
		return mrb.NilValue()
	}
	return rt.Int64(ext.blksize)
}

func statIsBlockdev(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&os.ModeDevice != 0)
}

func statBlocks(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	if ext.blocks == 0 {
		return mrb.NilValue()
	}

	return rt.Int64(ext.blocks)
}

func statIsChardev(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&os.ModeCharDevice != 0)
}

func statCtime(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	if ext.ctime.IsZero() {
		return mrb.NilValue()
	}

	return mrb.Value(ext.ctime)
}

func statDev(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)

	return rt.Int64(int64(ext.dev))
}

func statDevMajor(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	if ext.dev == 0 || runtime.GOOS == "windows" { // a drive number there
		return mrb.NilValue()
	}
	return mrb.Value(major(ext.dev))
}

func statDevMinor(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	if ext.dev == 0 || runtime.GOOS == "windows" { // a drive number there
		return mrb.NilValue()
	}
	return mrb.Value(minor(ext.dev))
}

func statIsDirectory(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.IsDir())
}

func statIsFile(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode().IsRegular())
}

func statFtype(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	mode := stat.Mode()
	if mode&os.ModeSymlink != 0 {
		return mrb.StrNew("link")
	}
	if stat.IsDir() {
		return mrb.StrNew("directory")
	}
	if mode&os.ModeCharDevice != 0 {
		return mrb.StrNew("characterSpecial")
	}
	if mode&os.ModeSocket != 0 {
		return mrb.StrNew("socket")
	}
	if mode&os.ModeDevice != 0 {
		return mrb.StrNew("blockSpecial")
	}
	if mode&os.ModeNamedPipe != 0 {
		return mrb.StrNew("fifo")
	}

	if stat.Mode().IsRegular() {
		return mrb.StrNew("file")
	}
	return mrb.StrNew("unknown")
}

func statGid(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	return rt.Int(int(ext.gid))
}

func statIno(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	return mrb.Value(ext.ino)
}

func statInspect(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	// times as Time#inspect shows them (fractional seconds included)
	inspect := func(t time.Time) string {
		if v, err := rt.Funcall(mrb, mrb.DataValue(t), "inspect"); err == nil {
			return v.String()
		}
		mrb.ExcClear()
		return t.Format("2006-01-02 15:04:05 -0700")
	}
	birthtime := ""
	// MRI shows it on the BSDs and macOS only (ctime stands for it on Windows)
	if !ext.birthtime.IsZero() && runtime.GOOS != "windows" {
		birthtime = ", birthtime=" + inspect(ext.birthtime)
	}

	mode := ext.mode
	if mode == 0 {
		mode = uint32(stat.Mode().Perm())
	}

	return mrb.StrNew(fmt.Sprintf(
		"#<File::Stat dev=0x%x, ino=%d, mode=0%o, nlink=%d, uid=%d, gid=%d, rdev=0x%x, "+
			"size=%d, blksize=%s, blocks=%s, atime=%s, mtime=%s, ctime=%s%s>",
		ext.dev,
		ext.ino,
		mode,
		ext.nlink,
		ext.uid,
		ext.gid,
		ext.rdev,
		stat.Size(),
		intOrNil(ext.blksize), // nil where there is none (Windows), as #blksize
		intOrNil(ext.blocks),
		inspect(ext.atime),
		inspect(stat.ModTime()),
		inspect(ext.ctime),
		birthtime,
	))
}

func intOrNil(n int64) string {
	if n == 0 {
		return "nil"
	}
	return strconv.FormatInt(n, 10)
}

func statMode(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	if ext.mode != 0 {
		return rt.Integer(int(ext.mode))
	}
	return rt.Integer(int(stat.Mode().Perm()))
}

func statMtime(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return mrb.Value(stat.ModTime())
}

func statNlink(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	return mrb.Value(ext.nlink)
}

func statIsOwned(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	return rt.Bool(geteuid() == ext.uid)
}

func statIsPipe(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&os.ModeNamedPipe != 0)
}

func statRdev(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	return mrb.Value(ext.rdev)
}

func statIsRdevMajor(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if runtime.GOOS == "windows" {
		return mrb.NilValue()
	}
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	return rt.Int(int(int(major(ext.rdev))))
}

func statIsRdevMinor(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if runtime.GOOS == "windows" {
		return mrb.NilValue()
	}
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	return rt.Int(int(int(minor(ext.rdev))))
}

func statIsReadable(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	euid := geteuid()

	if euid == 0 {
		return rt.True
	}

	perm := stat.Mode().Perm()

	if euid == ext.uid {
		return rt.Bool((perm&0400 != 0))
	}
	if getegid() == ext.gid {
		return rt.Bool((perm&0040 != 0))
	}

	return rt.Bool(perm&0004 != 0)
}

func statIsReadableReal(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	uid := getuid()

	if uid == 0 {
		return rt.True
	}

	perm := stat.Mode().Perm()

	if uid == ext.uid {
		return rt.Bool((perm&0400 != 0))
	}
	if getgid() == ext.gid {
		return rt.Bool((perm&0040 != 0))
	}

	return rt.Bool(perm&0004 != 0)
}

func statIsSetgid(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&os.ModeSetgid != 0)
}

func statIsSetuid(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&os.ModeSetuid != 0)
}

func statSize(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Int64(stat.Size())
}

func statSizeQ(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	sz := stat.Size()
	if sz == 0 {
		return rt.Nil
	}
	return rt.Int64(sz)
}

func statIsSocket(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&os.ModeSocket != 0)
}

func statIsSticky(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&os.ModeSticky != 0)
}

func statIsSymlink(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Mode()&os.ModeSymlink != 0)
}

func statUid(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	return mrb.Value(ext.uid)
}

func statIsWorldReadable(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	perm := permBits(mrb.Data(self).(os.FileInfo))
	if perm&0004 == 0 {
		return mrb.NilValue()
	}
	return rt.Integer(int(perm))
}

func statIsWorldWritable(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	perm := permBits(mrb.Data(self).(os.FileInfo))
	if perm&0002 == 0 {
		return mrb.NilValue()
	}
	return rt.Integer(int(perm))
}

func statIsWritable(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	euid := geteuid()

	if euid == 0 && runtime.GOOS != "windows" { // root (MRI has no such shortcut on Windows)
		return rt.True
	}

	perm := stat.Mode().Perm()

	if euid == ext.uid {
		return rt.Bool((perm&0200 != 0))
	}
	if getegid() == ext.gid {
		return rt.Bool((perm&0020 != 0))
	}

	return rt.Bool(perm&0002 != 0)
}

func statIsWritableReal(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	ext := getExtendedStat(stat)
	uid := getuid()

	if uid == 0 && runtime.GOOS != "windows" {
		return rt.True
	}

	perm := stat.Mode().Perm()

	if uid == ext.uid {
		return rt.Bool((perm&0200 != 0))
	}
	if getegid() == ext.gid {
		return rt.Bool((perm&0020 != 0))
	}

	return rt.Bool(perm&0002 != 0)
}

func statIsZero(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	stat := mrb.Data(self).(os.FileInfo)
	return rt.Bool(stat.Size() == 0)
}
