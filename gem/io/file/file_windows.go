package file

import (
	"errors"
	"os"
	"sync"
	"syscall"
	"time"

	gemIO "github.com/oruby/oruby/gem/io"
	rt "github.com/oruby/oruby/rt"
	"golang.org/x/sys/windows"
)

// the process umask, which Windows does not have: File.umask keeps it, as
// MRI's (the C runtime's _umask), and nothing else reads it
var (
	umaskMu sync.Mutex
	umask   = 0
)

func fileUmask(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs().Slice()
	umaskMu.Lock()
	defer umaskMu.Unlock()
	if len(args) == 0 {
		return rt.Integer(umask)
	}
	if len(args) > 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 0..1)", len(args))
	}
	newMask, err := parseMode(mrb, args[0])
	if err != nil {
		return mrb.RaiseError(err)
	}
	old := umask
	umask = newMask & 0200 // _umask keeps _S_IWRITE alone
	return rt.Integer(old)
}

// flockVia: a handle that may not lock (LockFileEx wants read or write
// access; an append-only handle has neither) locks through another handle
// of the file, ReOpenFile'd with read access. Locks belong to a handle, and
// a whole-file lock would refuse the first handle's own writes, so that one
// locks the range from 2^63 alone, where no write goes; whole-file locks
// (other handles, MRI's) still meet it there.
type flockVia struct {
	h windows.Handle
}

var (
	flockVias       sync.Map // the IO's handle -> flockVia
	procReOpenFile  = windows.NewLazySystemDLL("kernel32.dll").NewProc("ReOpenFile")
	errLockNoAccess = windows.ERROR_ACCESS_DENIED
)

func init() {
	gemIO.OnHandleClose = func(h uintptr) {
		if v, ok := flockVias.LoadAndDelete(windows.Handle(h)); ok {
			_ = windows.CloseHandle(v.(flockVia).h)
		}
	}
}

// flockRange: the bytes a lock through h covers (offset, length; low and
// high halves)
func flockRange(via bool) (offLow, offHigh, lenLow, lenHigh uint32) {
	if via {
		return 0, 0x80000000, ^uint32(0), 0x7fffffff
	}
	return 0, 0, ^uint32(0), ^uint32(0)
}

func lockFile(h windows.Handle, flags uint32, via bool) error {
	offLow, offHigh, lenLow, lenHigh := flockRange(via)
	ol := &windows.Overlapped{Offset: offLow, OffsetHigh: offHigh}
	return windows.LockFileEx(h, flags, 0, lenLow, lenHigh, ol)
}

func unlockFile(h windows.Handle, via bool) error {
	offLow, offHigh, lenLow, lenHigh := flockRange(via)
	ol := &windows.Overlapped{Offset: offLow, OffsetHigh: offHigh}
	return windows.UnlockFileEx(h, 0, lenLow, lenHigh, ol)
}

// reopenForLock: a handle of h's file that can lock it
func reopenForLock(h windows.Handle) (windows.Handle, error) {
	share := uintptr(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	var err error = errLockNoAccess
	for _, access := range []uint32{windows.GENERIC_READ, windows.GENERIC_WRITE} {
		r, _, e := procReOpenFile.Call(uintptr(h), uintptr(access), share, 0)
		if windows.Handle(r) != windows.InvalidHandle {
			return windows.Handle(r), nil
		}
		err = e
	}
	return windows.InvalidHandle, err
}

// flock with LockFileEx over the whole file, as MRI's win32 flock
func fileFlock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := gemIO.WbufFlush(mrb, self); err != nil { // as MRI's flock
		return mrb.RaiseError(err)
	}
	f := mrb.Data(self).(*os.File)
	lockType := int(mrb.GetArgsFirst().Int())
	h := windows.Handle(f.Fd())

	if lockType&lockUN != 0 {
		lh, via := h, false
		if v, ok := flockVias.Load(h); ok {
			lh, via = v.(flockVia).h, true
		}
		if err := unlockFile(lh, via); err != nil && !errors.Is(err, windows.ERROR_NOT_LOCKED) {
			return mrb.SysFail(err)
		}
		return rt.Integer(0)
	}
	flags := uint32(windows.LOCKFILE_FAIL_IMMEDIATELY)
	if lockType&lockEX != 0 {
		flags |= windows.LOCKFILE_EXCLUSIVE_LOCK
	}
	for {
		lh, via := h, false
		if v, ok := flockVias.Load(h); ok {
			lh, via = v.(flockVia).h, true
		}
		err := lockFile(lh, flags, via)
		if err == nil {
			return rt.Integer(0)
		}
		if !via && errors.Is(err, errLockNoAccess) {
			nh, rerr := reopenForLock(h)
			if rerr != nil {
				return mrb.SysFail(err)
			}
			flockVias.Store(h, flockVia{h: nh})
			continue
		}
		if !errors.Is(err, windows.ERROR_LOCK_VIOLATION) && !errors.Is(err, windows.ERROR_IO_PENDING) {
			return mrb.SysFail(err)
		}
		if lockType&lockNB != 0 {
			return rt.False
		}
		if werr := waitFlock(mrb, 10*time.Millisecond); werr != nil {
			return mrb.RaiseError(werr)
		}
	}
}

// File::LOCK_* (consts.go)
const (
	lockEX = 0x2
	lockNB = 0x4
	lockUN = 0x8
)

func fileMkfifio(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.Raise(mrb.ENotImplementedError(), "mkfifo() function is unimplemented on this machine")
}

// platformDup duplicates f's handle (DuplicateHandle), as MRI's dup on Windows
func platformDup(f *os.File) (*os.File, error) {
	p := windows.CurrentProcess()
	var h windows.Handle
	if err := windows.DuplicateHandle(p, windows.Handle(f.Fd()), p, &h, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), f.Name()), nil
}

// osOpenFile is os.OpenFile as open(2) means its flags: O_CREAT without
// a write mode leaves the file read-only (Go opens it for writing), and a
// name Windows refuses outright is EINVAL, as MRI's C runtime open says
// crtOpenFlags: what the C runtime's open, MRI's there, does with flags
// a read-only open has no use for: TRUNC without CREAT is refused (EINVAL,
// CreateFile's TRUNCATE_EXISTING wants write access), APPEND is dropped
// (Go would ask for append access, and writes would get through)
func crtOpenFlags(name string, flags int) (int, error) {
	if flags&(os.O_WRONLY|os.O_RDWR) != 0 {
		return flags, nil
	}
	if flags&os.O_TRUNC != 0 && flags&os.O_CREATE == 0 {
		return flags, &os.PathError{Op: "open", Path: name, Err: syscall.EINVAL}
	}
	return flags &^ os.O_APPEND, nil
}

func osOpenFile(name string, flags int, perm os.FileMode) (*os.File, error) {
	flags &^= oBinary
	flags, err := crtOpenFlags(name, flags)
	if err != nil {
		return nil, err
	}
	if flags&oShareDelete != 0 {
		h, err := openShareDelete(name, flags&^oShareDelete, perm)
		if err != nil {
			return nil, err
		}
		return os.NewFile(uintptr(h), name), nil
	}
	f, err := os.OpenFile(name, flags, perm)
	if errors.Is(err, errInvalidName) {
		return nil, &os.PathError{Op: "open", Path: name, Err: syscall.EINVAL}
	}
	if err == nil {
		// a directory is no file to open there (MRI's open: EISDIR)
		if fi, serr := f.Stat(); serr == nil && fi.IsDir() {
			_ = f.Close()
			return nil, &os.PathError{Op: "open", Path: name, Err: syscall.EISDIR}
		}
	}
	if err == nil && flags&os.O_CREATE != 0 && flags&(os.O_WRONLY|os.O_RDWR) == 0 {
		_ = f.Close()
		f, err = os.OpenFile(name, flags&^(os.O_CREATE|os.O_EXCL|os.O_TRUNC), 0)
	}
	return f, err
}

func platformOpenFile(name string, mode int, perm os.FileMode) (int, error) {
	mode &^= oBinary
	mode, err := crtOpenFlags(name, mode)
	if err != nil {
		return -1, err
	}
	if mode&oShareDelete != 0 {
		h, err := openShareDelete(name, mode&^oShareDelete, perm)
		return int(h), err
	}
	h, err := syscall.Open(name, mode|syscall.O_CLOEXEC, uint32(perm))
	if err == errInvalidName {
		// a name with | < > and such, which MRI's open (the C runtime's)
		// refuses as EINVAL before Windows maps it to ENOENT
		return int(h), &os.PathError{Op: "open", Path: name, Err: syscall.EINVAL}
	}
	if err == nil && mode&syscall.O_CREAT != 0 && mode&(syscall.O_WRONLY|syscall.O_RDWR) == 0 {
		// Go opens a created file for writing; read-only (as open(2) gives
		// it) the file is opened again once it exists
		syscall.CloseHandle(h)
		h, err = syscall.Open(name, mode&^(syscall.O_CREAT|syscall.O_EXCL|syscall.O_TRUNC)|syscall.O_CLOEXEC, 0)
	}
	return int(h), err
}

func setTimes(name string, atime, mtime time.Time, _ bool) error {
	return os.Chtimes(name, atime, mtime)
}

// lutime: Windows sets the times of the link's target, as MRI's does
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
		if err := setTimes(name, atime, mtime, true); err != nil {
			return mrb.SysFail(err)
		}
	}
	return rt.Integer(len(paths))
}

func fileLchmod(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.Raise(mrb.ENotImplementedError(), "lchmod() function is unimplemented on this machine")
}

// checkFdMode: a Windows handle does not say how it was opened
func checkFdMode(fd int, flags int) error { return nil }

// fdStat checks that fd is an open handle (fstat for IO.new(fd))
func fdStat(fd int) error {
	if _, err := windows.GetFileType(windows.Handle(fd)); err != nil {
		return syscall.EBADF
	}
	return nil
}

// chownPath, lchownPath, chownFile: Windows files have no Unix owner;
// MRI's chown there does nothing and succeeds
func chownPath(string, int, int) error   { return nil }
func lchownPath(string, int, int) error  { return nil }
func chownFile(*os.File, int, int) error { return nil }

// errInvalidName is ERROR_INVALID_NAME, which syscall does not name
const errInvalidName = syscall.Errno(123)

// File::BINARY and File::SHARE_DELETE (MRI's values): Go's OpenFile would
// take them as FILE_FLAG_* bits (0x20000000 is FILE_FLAG_NO_BUFFERING)
const (
	oBinary      = 0x8000
	oShareDelete = 0x20000000
)

// openShareDelete opens name as open(2) means flags, shared for delete as
// well (File::SHARE_DELETE: the file can be removed or renamed while open)
func openShareDelete(name string, flags int, perm os.FileMode) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return windows.InvalidHandle, err
	}
	var access uint32
	switch flags & (os.O_RDONLY | os.O_WRONLY | os.O_RDWR) {
	case os.O_RDONLY:
		access = windows.GENERIC_READ
	case os.O_WRONLY:
		access = windows.GENERIC_WRITE
	case os.O_RDWR:
		access = windows.GENERIC_READ | windows.GENERIC_WRITE
	}
	if flags&os.O_APPEND != 0 && flags&os.O_TRUNC == 0 && access&windows.GENERIC_WRITE != 0 {
		// appending: every write goes to the end
		access = access&^windows.GENERIC_WRITE | windows.FILE_APPEND_DATA | windows.FILE_WRITE_ATTRIBUTES | windows.FILE_WRITE_EA | windows.STANDARD_RIGHTS_WRITE | windows.SYNCHRONIZE
	}
	var disposition uint32
	switch {
	case flags&(os.O_CREATE|os.O_EXCL) == os.O_CREATE|os.O_EXCL:
		disposition = windows.CREATE_NEW
	case flags&(os.O_CREATE|os.O_TRUNC) == os.O_CREATE|os.O_TRUNC:
		disposition = windows.CREATE_ALWAYS
	case flags&os.O_CREATE != 0:
		disposition = windows.OPEN_ALWAYS
	case flags&os.O_TRUNC != 0:
		disposition = windows.TRUNCATE_EXISTING
	default:
		disposition = windows.OPEN_EXISTING
	}
	attrs := uint32(windows.FILE_ATTRIBUTE_NORMAL | windows.FILE_FLAG_BACKUP_SEMANTICS)
	if flags&os.O_CREATE != 0 && perm&0200 == 0 {
		attrs = windows.FILE_ATTRIBUTE_READONLY | windows.FILE_FLAG_BACKUP_SEMANTICS
	}
	share := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE)
	h, err := windows.CreateFile(p, access, share, nil, disposition, attrs, 0)
	if err != nil {
		return windows.InvalidHandle, &os.PathError{Op: "open", Path: name, Err: err}
	}
	return h, nil
}

// sysUnlink is MRI's win32 unlink: a directory is refused (EACCES), a
// read-only file is deleted, a symlink to a directory removed
func sysUnlink(path string) error {
	if fi, err := os.Lstat(path); err == nil && fi.IsDir() {
		return syscall.ERROR_ACCESS_DENIED
	}
	return os.Remove(path)
}
