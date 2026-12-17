//go:build oruby_pure

package io

import rt "github.com/oruby/oruby/rt"

// StringIOSource, when set (gem/stdlib sets it to its stringio.rb, the
// StringIO the cgo build has), is the StringIO that require "stringio" loads;
// otherwise it is the small Go one of this package.
var StringIOSource func(mrb *rt.MrbState)

func init() {
	rt.LazyGem("stringio", func(mrb *rt.MrbState) interface{} {
		if StringIOSource != nil {
			StringIOSource(mrb)
			return nil
		}
		initStringIO(mrb, mrb.ClassGet("IO"))
		return nil
	})
}
