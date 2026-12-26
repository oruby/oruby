package file

import (
	"bytes"
	"encoding/binary"
	"unsafe"

	"golang.org/x/sys/unix"
)

// foldsCase: the volume of dir takes a.rb and A.RB for one name, as macOS's
// usual ones do; Dir.glob then matches either, as MRI's.
func foldsCase(dir string) bool {
	const pcCaseSensitive = 11 // _PC_CASE_SENSITIVE
	v, err := unix.Pathconf(dir, pcCaseSensitive)
	return err == nil && v == 0
}

// nameOnDisk is the last component of path as the volume has it ("" when it is
// not there): MRI's replace_real_basename.
func nameOnDisk(path string) string {
	const (
		attrBitMapCount = 5
		attrCmnName     = 1
		optNofollow     = 1
	)
	p, err := unix.BytePtrFromString(path)
	if err != nil {
		return ""
	}
	attrs := struct {
		bitmapcount, reserved                            uint16
		commonattr, volattr, dirattr, fileattr, forkattr uint32
	}{bitmapcount: attrBitMapCount, commonattr: attrCmnName}
	// the length, then the name's offset (from its own place) and length
	var buf [12 + 3*255 + 4]byte
	if _, _, errno := unix.Syscall6(unix.SYS_GETATTRLIST, uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&attrs)),
		uintptr(unsafe.Pointer(&buf)), uintptr(len(buf)), optNofollow, 0); errno != 0 {
		return ""
	}
	start := 4 + int(int32(binary.NativeEndian.Uint32(buf[4:])))
	end := start + int(binary.NativeEndian.Uint32(buf[8:]))
	if start < 12 || end > len(buf) || end < start {
		return ""
	}
	name, _, _ := bytes.Cut(buf[start:end], []byte{0})
	return string(name)
}
