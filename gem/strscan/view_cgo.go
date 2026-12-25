//go:build !oruby_pure

package strscan

import "github.com/oruby/oruby/rt"

// view is the text of the String v: a copy, as mruby may move or free the
// bytes when the GVL is released.
func view(_ *rt.MrbState, v rt.Value) string { return v.String() }
