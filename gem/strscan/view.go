package strscan

import (
	"unsafe"

	"github.com/oruby/oruby/rt"
)

// view is the text of the String v without a copy. It is good until Ruby runs
// again: that may change v, and on cgo free the bytes. Take it after any
// Funcall, not before.
func view(mrb *rt.MrbState, v rt.Value) string {
	b, _ := mrb.AotStringBytes(v)
	return unsafe.String(unsafe.SliceData(b), len(b))
}
