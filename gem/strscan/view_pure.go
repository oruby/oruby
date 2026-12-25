//go:build oruby_pure

package strscan

import (
	"unsafe"

	"github.com/oruby/oruby/rt"
)

// view is the text of the String v without a copy, for use within one call:
// v's bytes may change after it.
func view(mrb *rt.MrbState, v rt.Value) string {
	b, _ := mrb.AotStringBytes(v)
	return unsafe.String(unsafe.SliceData(b), len(b))
}
