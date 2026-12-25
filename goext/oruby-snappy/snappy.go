// Package orubysnappy implements the Ruby snappy gem backed by
// github.com/klauspost/compress/s2 (Snappy-compatible pure Go),
// registered as "oruby-snappy" and aliased to "snappy".
package orubysnappy

import (
	"bytes"
	"io"

	_ "embed"
	"github.com/klauspost/compress/s2"
	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/goext/internal/glue"
)

//go:generate ../../mruby/build/host/bin/mrbc -o snappy_ruby.mrb snappy_ruby.rb

//go:embed snappy_ruby.rb
var rubySrc []byte

//go:embed snappy_ruby.mrb
var rubyMrb []byte

func init() {
	oruby.LazyGem("oruby-snappy", initSnappy)
	oruby.GemAlias("snappy", "oruby-snappy")
}

func initSnappy(mrb *oruby.MrbState) any {
	mod := mrb.DefineModule("Snappy")
	errCls := mrb.DefineClassUnder(mod, "Error", mrb.ClassGet("StandardError"))
	mrb.ConstSet(mod, mrb.Intern("VERSION"), mrb.StrNew("0.4.0"))

	deflateFn := func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		src, err := rb.Bytes(mrb, mrb.GetArgsFirst())
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		out := s2.EncodeSnappy(nil, src)
		return mrb.Call(mrb.BytesValue(out), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}
	mod.DefineClassMethod("deflate", deflateFn, mrb.ArgsReq(1))
	mod.DefineClassMethod("compress", deflateFn, mrb.ArgsReq(1))

	inflateFn := func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		src, err := rb.Bytes(mrb, mrb.GetArgsFirst())
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		out, err := s2.Decode(nil, src)
		if err != nil {
			return mrb.Raise(errCls, err.Error())
		}
		return mrb.Call(mrb.BytesValue(out), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}
	mod.DefineClassMethod("inflate", inflateFn, mrb.ArgsReq(1))
	mod.DefineClassMethod("uncompress", inflateFn, mrb.ArgsReq(1))

	mod.DefineClassMethod("__frame_encode", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		src, err := rb.Bytes(mrb, mrb.GetArgsFirst())
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		var buf bytes.Buffer
		w := s2.NewWriter(&buf, s2.WriterSnappyCompat())
		if _, err := w.Write(src); err != nil {
			return mrb.Raise(errCls, err.Error())
		}
		if err := w.Close(); err != nil {
			return mrb.Raise(errCls, err.Error())
		}
		return mrb.Call(mrb.BytesValue(buf.Bytes()), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsReq(1))

	mod.DefineClassMethod("__frame_decode", func(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
		src, err := rb.Bytes(mrb, mrb.GetArgsFirst())
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		r := s2.NewReader(bytes.NewReader(src))
		out, err := io.ReadAll(r)
		if err != nil {
			return mrb.Raise(errCls, err.Error())
		}
		return mrb.Call(mrb.BytesValue(out), "force_encoding", mrb.StrNew("ASCII-8BIT"))
	}, mrb.ArgsReq(1))

	glue.Load(mrb, "<internal:oruby-snappy>", rubySrc, rubyMrb)
	return nil
}
