//go:build oruby_pure && unix

package etc

import "golang.org/x/sys/unix"

// platformUname is uname(2)'s fields.
func platformUname() [][2]string {
	var u unix.Utsname
	if unix.Uname(&u) != nil {
		return nil
	}
	return [][2]string{
		{"sysname", unix.ByteSliceToString(u.Sysname[:])},
		{"nodename", unix.ByteSliceToString(u.Nodename[:])},
		{"release", unix.ByteSliceToString(u.Release[:])},
		{"version", unix.ByteSliceToString(u.Version[:])},
		{"machine", unix.ByteSliceToString(u.Machine[:])},
	}
}
