//go:build windows && !oruby_pure

package oruby

import (
	"os"
	"syscall"
	"unsafe"
)

// mapOrbFile maps file read-only (copy-on-write, as MAP_PRIVATE): the view
// outlives both handles, which are closed here
func mapOrbFile(file *os.File, size int) ([]byte, func(), error) {
	h, err := syscall.CreateFileMapping(syscall.Handle(file.Fd()), nil, syscall.PAGE_READONLY, 0, 0, nil)
	if err != nil {
		return nil, nil, err
	}
	addr, err := syscall.MapViewOfFile(h, syscall.FILE_MAP_READ, 0, 0, uintptr(size))
	_ = syscall.CloseHandle(h)
	if err != nil {
		return nil, nil, err
	}
	data := unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&addr))), size)
	return data, func() { _ = syscall.UnmapViewOfFile(addr) }, nil
}
