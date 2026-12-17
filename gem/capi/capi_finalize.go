package capi

// #include <stddef.h>
import "C"

import (
	"sync/atomic"

	"github.com/oruby/oruby"
)

// boundState is the state the C API is bound to (Bind)
var boundState atomic.Pointer[oruby.MrbState]

// orb_capi_finalize is MRI's ruby_finalize for an extension that ends the
// process itself (win32ole's event error path): the at_exit handlers run
// and the IO buffers are written out
//
//export orb_capi_finalize
func orb_capi_finalize() {
	if mrb := boundState.Load(); mrb != nil {
		mrb.RunAtExitHandlers()
		mrb.FlushIO()
	}
}
