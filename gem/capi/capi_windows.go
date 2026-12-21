package capi

/*
#include <stdlib.h>
int orb_capi_win_stub(const char *path, char *msg, size_t msglen);
*/
import "C"

import (
	"syscall"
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

// orb_capi_map_errno is MRI's rb_w32_map_errno: the errno for a Win32 or
// Winsock error code (openssl's SSL socket errors)
//
//export orb_capi_map_errno
func orb_capi_map_errno(code C.ulong) C.int {
	return C.int(oruby.RubyErrno(syscall.Errno(code)))
}
