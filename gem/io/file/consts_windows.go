package file

import (
	"syscall"

	rt "github.com/oruby/oruby/rt"
)

// MRI on Windows: FNM_SYSCASE is FNM_CASEFOLD
const fnmSyscase = 0x08

func initPlatformConsts(consts rt.RClass) {
	consts.Const("ALT_SEPARATOR", "\\")

	// the open flags are Go's (syscall.Open reads them); BINARY and
	// SHARE_DELETE, bits it does not use, have MRI's values
	consts.Const("NONBLOCK", syscall.O_NONBLOCK)
	consts.Const("BINARY", 0x8000)
	consts.Const("SHARE_DELETE", 0x20000000)
	consts.Const("FNM_SHORTNAME", fnmShortname)
}
