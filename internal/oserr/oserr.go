// Package oserr words an OS error of Go's as MRI does: the C function of
// MRI's that raises it and the paths ("rb_sysopen", "/x"), for the message
// "No such file or directory @ rb_sysopen - /x". Both runtimes use it.
package oserr

import (
	"errors"
	"os"
	"strings"
	"syscall"
)

// ofMethod: MRI's function where it depends on the Ruby method, by the
// method's name (the operation of Go's is the same stat, lstat or read)
var ofMethod = map[string]map[string]string{
	"stat": {
		"size": "rb_file_s_size", "mtime": "rb_file_s_mtime", "atime": "rb_file_s_atime",
		"ctime": "rb_file_s_ctime", "birthtime": "rb_file_s_birthtime",
		"initialize": "rb_stat_init", "new": "rb_stat_init", "test": "rb_f_test",
		"ftype": "rb_file_s_ftype", "realpath": "rb_check_realpath_internal",
		"realdirpath": "realpath_rec",
	},
	"lstat": {
		"ftype": "rb_file_s_ftype", "realpath": "rb_check_realpath_internal",
		"realdirpath": "realpath_rec",
	},
	"read": {
		"read": "io_fread", "_read": "io_fread", "binread": "io_fread", "_binread": "io_fread", "readpartial": "io_getpartial",
		"sysread": "rb_io_sysread",
	},
}

var ofOp = map[string]string{
	"open": "rb_sysopen", "openat": "rb_sysopen", "opendir": "dir_initialize",
	"stat": "rb_file_s_stat", "lstat": "rb_file_s_lstat", "readlink": "rb_readlink",
	"chmod": "apply2files", "lchmod": "apply2files", "chown": "apply2files",
	"lchown": "apply2files", "chtimes": "apply2files", "remove": "apply2files",
	"unlink": "apply2files", "truncate": "rb_file_s_truncate", "chdir": "chdir_path",
	"mkdir": "dir_s_mkdir", "rmdir": "dir_s_rmdir", "mkfifo": "rb_file_s_mkfifo",
	"symlink": "rb_file_s_symlink", "link": "rb_file_s_link", "rename": "rb_file_s_rename",
	"chroot": "dir_s_chroot",
}

// Describe is MRI's function and detail for err, raised in the Ruby method
// mid. ok is false for an error MRI gives no function for: its message is the
// system's text alone, or err's own.
func Describe(err error, mid string) (fn, detail string, ok bool) {
	op := ""
	switch e := err.(type) {
	case *os.PathError:
		op, detail = e.Op, e.Path
		if strings.HasPrefix(detail, "|") { // Go's name of a pipe
			return "", "", false
		}
	case *os.LinkError:
		op, detail = e.Op, "("+e.Old+", "+e.New+")"
	default:
		return "", "", false
	}
	var en syscall.Errno
	if !errors.As(err, &en) || en == 0 {
		return "", "", false
	}
	if fn = ofMethod[op][mid]; fn != "" {
		return fn, detail, true
	}
	fn = ofOp[op]
	return fn, detail, fn != ""
}
