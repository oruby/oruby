package file

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// winInfo is a FileInfo with what MRI's win32 stat adds to it: the file
// index as ino (BY_HANDLE_FILE_INFORMATION.nFileIndexHigh/Low), the link
// count, and the drive number as dev and rdev (0 for A:, 2 for C:). A
// path's file index takes opening the file, so it is read when asked for.
// fstat: IO#stat of an open file, which MRI makes with the CRT's _fstat
// (dev 0, permission bits rw or r for everyone).
type winInfo struct {
	os.FileInfo
	path     string
	nofollow bool
	dev      uint64
	fstat    bool

	once  sync.Once
	ino   uint64
	nlink uint64
}

func withBirth(fi os.FileInfo, err error, path string, nofollow bool) (os.FileInfo, error) {
	if err != nil || fi == nil || path == "" {
		return fi, err
	}
	return &winInfo{FileInfo: fi, path: path, nofollow: nofollow, dev: driveNumber(path)}, nil
}

// fileStatOf is IO#stat: the open file's stat, its index read now (the
// handle may be closed when it is asked for)
func fileStatOf(f *os.File) (os.FileInfo, error) {
	fi, err := f.Stat()
	if err != nil || fi == nil {
		return fi, err
	}
	w := &winInfo{FileInfo: fi, fstat: true}
	w.once.Do(func() { w.ino, w.nlink = handleIndex(windows.Handle(f.Fd())) })
	return w, nil
}

// load reads the file index of a path's stat
func (w *winInfo) load() {
	w.once.Do(func() {
		p, err := windows.UTF16PtrFromString(w.path)
		if err != nil {
			return
		}
		flags := uint32(windows.FILE_FLAG_BACKUP_SEMANTICS)
		if w.nofollow {
			flags |= windows.FILE_FLAG_OPEN_REPARSE_POINT
		}
		h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES,
			windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, windows.OPEN_EXISTING, flags, 0)
		if err != nil {
			return
		}
		defer windows.CloseHandle(h)
		w.ino, w.nlink = handleIndex(h)
	})
}

// handleIndex: the file index and link count of h (0 for a device or pipe)
func handleIndex(h windows.Handle) (ino, nlink uint64) {
	var bi windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(h, &bi) != nil {
		return 0, 0
	}
	return uint64(bi.FileIndexHigh)<<32 | uint64(bi.FileIndexLow), uint64(bi.NumberOfLinks)
}

// driveNumber: MRI's st_dev, the drive letter of path counted from A: (the
// current drive's for a path without one: relative, UNC or a device)
func driveNumber(path string) uint64 {
	if len(path) >= 2 && path[1] == ':' && isASCIILetter(path[0]) {
		return uint64(path[0]&^0x20 - 'A')
	}
	if wd, err := os.Getwd(); err == nil && len(wd) >= 2 && wd[1] == ':' && isASCIILetter(wd[0]) {
		return uint64(wd[0]&^0x20 - 'A')
	}
	if abs, err := filepath.Abs(path); err == nil && len(abs) >= 2 && abs[1] == ':' {
		return uint64(abs[0]&^0x20 - 'A')
	}
	return 0
}

func birthtimeOf(_ os.FileInfo, ext extendedStat) time.Time { return ext.birthtime }

func bareInfo(fi os.FileInfo) os.FileInfo {
	if w, ok := fi.(*winInfo); ok {
		return w.FileInfo
	}
	return fi
}
