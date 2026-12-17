//go:build unix

package file

import (
	rt "github.com/oruby/oruby/rt"
	"syscall"
)

func initPlatformConsts(consts rt.RClass) {
	consts.Const("ALT_SEPARATOR", nil)

	consts.Const("NONBLOCK", syscall.O_NONBLOCK)
	consts.Const("NOCTTY", syscall.O_NOCTTY)
	consts.Const("DSYNC", syscall.O_DSYNC)
	consts.Const("NOFOLLOW", syscall.O_NOFOLLOW)
	// as MRI on Unix, where these Windows open/match flags do nothing: 0
	consts.Const("BINARY", 0)
	consts.Const("SHARE_DELETE", 0)
	consts.Const("FNM_SHORTNAME", 0)
	//consts.Const("RSYNC", syscall.O_RSYNC)
	//consts.Const("NOATIME",  syscall.O_NOATIME)
	//consts.Const("DIRECT", syscall.O_DIRECT)
	//consts.Const("TMPFILE", syscall.O_TMPFILE)
}
