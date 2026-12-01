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
	//consts.Const("BINARY", syscall.O_BINARY)
	consts.Const("SHARE_DELETE", 0x0004)
	//consts.Const("RSYNC", syscall.O_RSYNC)
	//consts.Const("NOATIME",  syscall.O_NOATIME)
	//consts.Const("DIRECT", syscall.O_DIRECT)
	//consts.Const("TMPFILE", syscall.O_TMPFILE)
}
