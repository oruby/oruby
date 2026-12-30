//go:build unix

package file

import (
	"errors"
	"os"
	"syscall"

	rt "github.com/oruby/oruby/rt"
)

func raiseDirErrno(mrb *rt.MrbState, err error, op string) rt.MrbValue {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		sce := mrb.ClassGet("SystemCallError")
		if exc, e := rt.ObjNew(mrb, sce, op, int(errno)); e == nil {
			mrb.ExcRaise(exc.Value())
			return mrb.NilValue()
		}
	}
	return mrb.SysFail(err)
}

func dirChroot(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	dir, err := pathString(mrb, mrb.GetArgsFirst())
	if err != nil {
		return raisePathError(mrb, err)
	}
	err = syscall.Chroot(dir)
	if err != nil {
		return raiseDirErrno(mrb, err, "chroot")
	}
	return rt.Int(0)
}

func dirSysRmdir(path string) error {
	return syscall.Rmdir(path)
}

// dirMkdirMode: mkdir(2) took the mode (Windows marks it afterwards)
func dirMkdirMode(string, int) {}

// openDir opens a directory a Dir reads
func openDir(path string) (*os.File, error) {
	f, err := os.Open(path)
	return f, dirOpenError(err)
}

func dirFileno(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	f, err := dirFile(mrb, self)
	if err != nil {
		return raiseDirError(mrb, err)
	}
	return mrb.Value(int(f.Fd()))
}

func dirForFd(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	fdVal := mrb.GetArgsFirst()
	fd, err := toInt(mrb, fdVal)
	if err != nil {
		return raisePathError(mrb, err)
	}
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return raiseDirErrno(mrb, err, "for_fd")
	}
	if st.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return raiseDirErrno(mrb, syscall.ENOTDIR, "for_fd")
	}
	f := os.NewFile(uintptr(fd), "")
	cls := mrb.ClassPtr(self)
	obj := mrb.ObjAlloc(rt.MrbTTCData, cls)
	rt.SetIV(mrb, obj.Value(), "@path", mrb.NilValue())
	rt.SetIV(mrb, obj.Value(), "@pos", 0)
	rt.SetIV(mrb, obj.Value(), "@closed", false)
	mrb.DataSetInterface(obj.Value(), f)
	return obj
}

func dirFchdirFd(mrb *rt.MrbState, fd int, block rt.Value) rt.MrbValue {
	if block.IsNil() {
		if err := syscall.Fchdir(fd); err != nil {
			return raiseDirErrno(mrb, err, "fchdir")
		}
		return rt.Int(0)
	}
	origFd, err := syscall.Open(".", syscall.O_RDONLY, 0)
	if err != nil {
		return raiseDirErrno(mrb, err, "fchdir")
	}
	defer syscall.Close(origFd)
	if err := syscall.Fchdir(fd); err != nil {
		return raiseDirErrno(mrb, err, "fchdir")
	}
	res, yerr := rt.YieldArgv(mrb, block.Value(), nil)
	_ = syscall.Fchdir(origFd)
	if yerr != nil {
		return mrb.RaiseError(yerr)
	}
	return res
}

func dirSFchdir(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithBlock()
	fd, err := toInt(mrb, args.Item(0))
	if err != nil {
		return raisePathError(mrb, err)
	}
	return dirFchdirFd(mrb, fd, block.Value())
}

func dirChdirInst(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	block := mrb.GetArgsBlock()
	f, err := dirFile(mrb, self)
	if err != nil {
		return raiseDirError(mrb, err)
	}
	return dirFchdirFd(mrb, int(f.Fd()), block.Value())
}

// userHomeDir is the home directory (HOME, then the user database)
func userHomeDir() (string, error) { return os.UserHomeDir() }
