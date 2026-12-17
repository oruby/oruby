package capi

/*
#include <stdlib.h>
int orb_capi_win_stub(const char *path, char *msg, size_t msglen);
*/
import "C"

import (
	"unsafe"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/capi/winstub"
)

// loadStub loads oruby-capi-1.dll, which extension DLLs import the C API
// from (gem/capi/winstub), before the first of them
func loadStub() error {
	path, err := winstub.Ensure()
	if err != nil {
		return oruby.EError("LoadError", "%s: %v", winstub.Name, err)
	}
	cpath := C.CString(path)
	defer C.free(unsafe.Pointer(cpath))
	var msg [512]C.char
	if C.orb_capi_win_stub(cpath, &msg[0], C.size_t(len(msg))) == 0 {
		return oruby.EError("LoadError", "%s", C.GoString(&msg[0]))
	}
	return nil
}
