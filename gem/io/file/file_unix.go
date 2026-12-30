//go:build unix

package file

import (
	"context"
	"errors"
	gemIO "github.com/oruby/oruby/gem/io"
	rt "github.com/oruby/oruby/rt"
	"golang.org/x/sys/unix"
	"os"
	"syscall"
	"time"
)

func fileUmask(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) == 0 {
		old := syscall.Umask(0)
		syscall.Umask(old)
		return rt.Integer(old)
	}
	if len(args) > 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 0..1)", len(args))
	}
	newMask, err := parseMode(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	old := syscall.Umask(newMask)
	return rt.Integer(old)
}

func fileFlock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := gemIO.WbufFlush(mrb, self); err != nil { // as MRI's flock
		return mrb.RaiseError(err)
	}
	f := mrb.Data(self).(*os.File)
	lockType := mrb.GetArgsFirst().Int()
	fd := int(f.Fd())

	if lockType&syscall.LOCK_NB != 0 {
		if err := syscall.Flock(fd, int(lockType)); err != nil {
			if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
				return rt.False
			}
			return mrb.SysFail(err)
		}
		return rt.Integer(0)
	}
	for {
		err := syscall.Flock(fd, int(lockType)|syscall.LOCK_NB)
		if err == nil {
			return rt.Integer(0)
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) && !errors.Is(err, syscall.EAGAIN) && !errors.Is(err, syscall.EINTR) {
			return mrb.SysFail(err)
		}
		// asked again every 10 ms, outside Ruby: another thread may be the one
		// that unlocks
		rt.BlockingCtx(mrb, func(ctx context.Context) {
			tick := time.NewTicker(10 * time.Millisecond)
			defer tick.Stop()
			for {
				if err = syscall.Flock(fd, int(lockType)|syscall.LOCK_NB); !errors.Is(err, syscall.EWOULDBLOCK) {
					return
				}
				select {
				case <-tick.C:
				case <-ctx.Done():
					return
				}
			}
		})
		if err == nil {
			return rt.Integer(0)
		}
		if err := rt.Interrupted(mrb); err != nil {
			return mrb.RaiseError(err)
		}
	}
}

func fileMkfifio(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	nameV, modeV := mrb.GetArgs2("", 0666)
	name, err := pathString(mrb, nameV)
	if err != nil {
		return raisePathError(mrb, err)
	}
	mode := 0666
	if !modeV.IsNil() && modeV.IsInteger() {
		mode = int(modeV.Int())
	}
	if err := syscall.Mkfifo(name, uint32(mode)); err != nil {
		return mrb.SysFail(&os.PathError{Op: "mkfifo", Path: name, Err: err})
	}
	return rt.Int(0)
}

func platformDup(f *os.File) (*os.File, error) {
	if fd, err := syscall.Dup(int(f.Fd())); err == nil {
		return os.NewFile(uintptr(fd), f.Name()), nil
	}

	name := f.Name()
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}
	ext := getExtendedStat(stat)
	perm := stat.Mode().Perm()
	uid := os.Geteuid()
	flags := os.O_RDONLY

	if uid == 0 && (perm&0111 != 0) {
		flags = os.O_RDWR
	} else if uid == ext.uid && (perm&0101 != 0) {
		flags = os.O_RDWR
	} else if os.Getegid() == ext.gid && (perm&0011 != 0) {
		flags = os.O_RDWR
	}

	return os.OpenFile(name, flags, perm)
}

// osOpenFile is os.OpenFile (Windows adjusts it to open(2)'s meaning)
func osOpenFile(name string, flags int, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(name, flags, perm)
}

func platformOpenFile(name string, mode int, perm os.FileMode) (int, error) {
	fd, err := syscall.Open(name, mode|syscall.O_CLOEXEC, uint32(perm))
	if err != nil {
		return fd, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return fd, nil
}

// setTimes is utimensat(2) with the seconds and nanoseconds of the times: not
// through UnixNano, which wraps for years outside 1678..2262
func setTimes(name string, atime, mtime time.Time, nofollow bool) error {
	ts := []unix.Timespec{
		{Sec: atime.Unix(), Nsec: int64(atime.Nanosecond())},
		{Sec: mtime.Unix(), Nsec: int64(mtime.Nanosecond())},
	}
	flags := 0
	if nofollow {
		flags = unix.AT_SYMLINK_NOFOLLOW
	}
	if err := unix.UtimesNanoAt(unix.AT_FDCWD, name, ts, flags); err != nil {
		return &os.PathError{Op: "chtimes", Path: name, Err: err}
	}
	return nil
}

func fileLutime(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) < 2 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 2+)", len(args))
	}
	atime, err := parseTimeArg(mrb, args[0])
	if err != nil {
		return raisePathError(mrb, err)
	}
	mtime, err := parseTimeArg(mrb, args[1])
	if err != nil {
		return raisePathError(mrb, err)
	}
	paths := args[2:]
	for _, p := range paths {
		name, err := pathString(mrb, p)
		if err != nil {
			return raisePathError(mrb, err)
		}
		if err := setTimes(resolveOrbPath(mrb, name), atime, mtime, true); err != nil {
			return mrb.SysFail(err)
		}
	}
	return rt.Integer(len(paths))
}

func fileLchmod(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	if len(args) < 1 {
		return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments (given 0, expected 1+)")
	}
	modeInt, err := parseMode(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	for _, pathArg := range args[1:] {
		p, err := pathString(mrb, pathArg)
		if err != nil {
			return raisePathError(mrb, err)
		}
		if err := unix.Fchmodat(unix.AT_FDCWD, resolveOrbPath(mrb, p), uint32(modeInt), unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return mrb.SysFail(&os.PathError{Op: "lchmod", Path: p, Err: err})
		}
	}
	return rt.Integer(len(args) - 1)
}

func checkFdMode(fd int, flags int) error {
	curFlags, err := unix.FcntlInt(uintptr(fd), unix.F_GETFL, 0)
	if err == nil {
		curAcc := curFlags & (syscall.O_RDONLY | syscall.O_WRONLY | syscall.O_RDWR)
		newAcc := flags & (syscall.O_RDONLY | syscall.O_WRONLY | syscall.O_RDWR)
		if curAcc != newAcc {
			return syscall.EINVAL
		}
	}
	return nil
}

// fdStat is fstat(2) on fd: an error for a descriptor not open
func fdStat(fd int) error {
	var stat syscall.Stat_t
	return syscall.Fstat(fd, &stat)
}

// chownPath, lchownPath, chownFile: chown(2), lchown(2), fchown(2)
func chownPath(p string, uid, gid int) error   { return os.Chown(p, uid, gid) }
func lchownPath(p string, uid, gid int) error  { return os.Lchown(p, uid, gid) }
func chownFile(f *os.File, uid, gid int) error { return f.Chown(uid, gid) }

// sysUnlink is unlink(2), as MRI's File.delete: a directory is refused
// (EPERM on macOS, EISDIR on Linux), never removed as os.Remove would
func sysUnlink(path string) error {
	for {
		err := syscall.Unlink(path)
		if err != syscall.EINTR {
			return err
		}
	}
}
