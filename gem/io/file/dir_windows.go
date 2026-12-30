package file

import (
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"syscall"

	rt "github.com/oruby/oruby/rt"
)

func raiseDirErrno(mrb *rt.MrbState, err error, op string) rt.MrbValue {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		sce := mrb.ClassGet("SystemCallError")
		if exc, e := rt.ObjNew(mrb, sce, op, rt.RubyErrno(errno)); e == nil {
			mrb.ExcRaise(exc.Value())
			return mrb.NilValue()
		}
	}
	return mrb.SysFail(err)
}

func dirChroot(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.Raise(mrb.ENotImplementedError(), "chroot() function is unimplemented on this machine")
}

// dirSysRmdir: a read-only directory is made writable first, as MRI's
// win32 rmdir does (RemoveDirectory refuses it)
func dirSysRmdir(path string) error {
	err := syscall.Rmdir(path)
	if err == nil {
		return nil
	}
	p, perr := syscall.UTF16PtrFromString(path)
	if perr != nil {
		return err
	}
	attr, aerr := syscall.GetFileAttributes(p)
	if aerr != nil || attr&syscall.FILE_ATTRIBUTE_READONLY == 0 {
		return err
	}
	if syscall.SetFileAttributes(p, attr&^syscall.FILE_ATTRIBUTE_READONLY) != nil {
		return err
	}
	if err2 := syscall.Rmdir(path); err2 != nil {
		_ = syscall.SetFileAttributes(p, attr)
		return err2
	}
	return nil
}

// errNotDir is Ruby's ENOTDIR: ERROR_DIRECTORY (Go's syscall.ENOTDIR is
// ERROR_PATH_NOT_FOUND there, which is ENOENT)
const errNotDir = syscall.Errno(267)

// openDir opens a directory a Dir reads, shared for delete: MRI's opendir
// there holds no handle (it reads the listing at once), so the directory
// can go while a Dir of it is open
func openDir(path string) (*os.File, error) {
	if st, err := os.Stat(path); err != nil {
		return nil, err
	} else if !st.IsDir() {
		return nil, &os.PathError{Op: "opendir", Path: path, Err: errNotDir}
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "opendir", Path: path, Err: err}
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, &os.PathError{Op: "opendir", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// dirMkdirMode: a directory made without the owner's write bit is
// read-only, as MRI's win32 mkdir makes it (the only bit Windows keeps)
func dirMkdirMode(path string, perm int) {
	if perm&0200 != 0 {
		return
	}
	if p, err := syscall.UTF16PtrFromString(path); err == nil {
		if attr, err := syscall.GetFileAttributes(p); err == nil {
			_ = syscall.SetFileAttributes(p, attr|syscall.FILE_ATTRIBUTE_READONLY)
		}
	}
}

// Dir#fileno, Dir.for_fd and Dir.fchdir: MRI on Windows has no descriptor
// of a directory either
func dirFileno(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.Raise(mrb.ENotImplementedError(), "Dir#fileno is unimplemented on this machine")
}

func dirForFd(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.Raise(mrb.ENotImplementedError(), "Dir.for_fd is unimplemented on this machine")
}

func dirSFchdir(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.Raise(mrb.ENotImplementedError(), "Dir.fchdir is unimplemented on this machine")
}

// Dir#chdir: by the directory's path, as MRI does without fchdir
func dirChdirInst(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	block := mrb.GetArgsBlock()
	f, err := dirFile(mrb, self)
	if err != nil {
		return raiseDirError(mrb, err)
	}
	if block.IsNil() {
		if err := os.Chdir(f.Name()); err != nil {
			return raiseDirErrno(mrb, err, "chdir")
		}
		return rt.Int(0)
	}
	orig, err := os.Getwd()
	if err != nil {
		return raiseDirErrno(mrb, err, "chdir")
	}
	if err := os.Chdir(f.Name()); err != nil {
		return raiseDirErrno(mrb, err, "chdir")
	}
	res, yerr := rt.YieldArgv(mrb, block.Value(), nil)
	_ = os.Chdir(orig)
	if yerr != nil {
		return mrb.RaiseError(yerr)
	}
	return res
}

// userHomeDir is MRI's rb_w32_home_dir: HOME, USERPROFILE, HOMEDRIVE and
// HOMEPATH, then the profile folder, with / for \
func userHomeDir() (string, error) {
	home := os.Getenv("HOME")
	if home == "" {
		home = os.Getenv("USERPROFILE")
	}
	if home == "" {
		if d, p := os.Getenv("HOMEDRIVE"), os.Getenv("HOMEPATH"); d != "" && p != "" {
			home = d + p
		}
	}
	if home == "" {
		h, err := os.UserHomeDir()
		if err != nil {
			// the WinAPI: the user's profile directory
			u, uerr := user.Current()
			if uerr != nil || u.HomeDir == "" {
				return "", err
			}
			h = u.HomeDir
		}
		home = h
	}
	return filepath.ToSlash(home), nil
}
