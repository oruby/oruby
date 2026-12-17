package core_ext

import "runtime"

// cLongSize is sizeof(long) of the C platform: 4 on 64-bit Windows (LLP64),
// the word size elsewhere (pack's l_/L_, Integer#size)
var cLongSize = func() int {
	if runtime.GOOS == "windows" {
		return 4
	}
	return 8
}()
