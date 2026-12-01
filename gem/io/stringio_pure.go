//go:build oruby_pure

package io

import rt "github.com/oruby/oruby/rt"

func init() {
	rt.LazyGem("stringio", func(mrb *rt.MrbState) interface{} {
		initStringIO(mrb, mrb.ClassGet("IO"))
		return nil
	})
}
