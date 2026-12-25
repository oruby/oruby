//go:build oruby_pure

package io

import (
	"errors"
	"io"

	rt "github.com/oruby/oruby/rt"
)

// ioEachLine is IO#each_line(sep = $/, limit = nil, chomp: false) { |line| }:
// gets until the end, each line yielded. Without a block, an Enumerator of
// the same call (Kernel.__oruby_io_each_enum, io_methods.rb). cgo's comes
// from mruby-io's io.rb, which pure does not load.
func ioEachLine(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	block := mrb.GetArgsBlock()
	a := mrb.GetArgs()
	if block.IsNil() {
		kw := mrb.GetArgsKw()
		if kw.IsNil() {
			kw = mrb.HashNew()
		}
		v, err := rt.Funcall(mrb, mrb.ModuleGet("Kernel").Value(), "__oruby_io_each_enum",
			self, mrb.SymbolValue(mrb.Intern("each_line")), mrb.AryNewFromValues(a...), kw)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	kwargs := mrb.KeywordArgs()
	for {
		line, err := readLine(mrb, self, a, kwargs, 0)
		if err != nil {
			if errors.Is(err, io.EOF) {
				return self
			}
			return mrb.RaiseError(err)
		}
		mrb.Yield(block, readStr(mrb, self, string(line)))
		if rt.HasExc(mrb) {
			return mrb.RaiseError(mrb.Err())
		}
	}
}
