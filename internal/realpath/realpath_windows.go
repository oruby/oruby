//go:build windows

package realpath

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// EvalSymlinks is filepath.EvalSymlinks, which on Windows lists every
// parent directory (to fix the case of each name): an account that may
// open a path but not list a directory above it (a service's, for oruby
// below C:\Users\someone) gets access denied. Then it is the final path
// of an opened handle, as MRI's realpath, which lists nothing.
func EvalSymlinks(path string) (string, error) {
	p, err := filepath.EvalSymlinks(path)
	if err == nil || !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return p, err
	}
	if fp, ferr := finalPath(path); ferr == nil {
		return fp, nil
	}
	return p, err
}

// volumeNameDOS: GetFinalPathNameByHandle's VOLUME_NAME_DOS (C:\...)
const volumeNameDOS = 0

func finalPath(path string) (string, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, windows.MAX_PATH)
	for {
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), volumeNameDOS)
		if err != nil {
			return "", err
		}
		if int(n) < len(buf) {
			buf = buf[:n]
			break
		}
		buf = make([]uint16, n+1)
	}
	s := windows.UTF16ToString(buf)
	if rest, ok := strings.CutPrefix(s, `\\?\UNC\`); ok {
		return `\\` + rest, nil
	}
	return strings.TrimPrefix(s, `\\?\`), nil
}
