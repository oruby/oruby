//go:build oruby_pure

package io_test

import (
	"os"
	"path/filepath"
	"testing"

	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/io/file"
	"github.com/oruby/oruby/pure"
)

func TestIOPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("stringio"); err != nil {
		t.Fatalf("require stringio: %v", err)
	}

	// StringIO
	sioCls := mrb.ClassGet("StringIO").Value()
	sio, err := mrb.Funcall(sioCls, "new", mrb.StrNew("line1\nline2\n"))
	if err != nil {
		t.Fatalf("StringIO.new: %v", err)
	}
	l1, err := mrb.Funcall(sio, "gets")
	if err != nil || l1.String() != "line1\n" {
		t.Fatalf("StringIO#gets: %q err=%v", l1.String(), err)
	}
	_, _ = mrb.Funcall(sio, "write", mrb.StrNew("tail"))
	_, _ = mrb.Funcall(sio, "rewind")
	all, err := mrb.Funcall(sio, "read")
	if err != nil || all.String() != "line1\ntail2\n" {
		t.Fatalf("StringIO#read: %q err=%v", all.String(), err)
	}

	// IO.pipe
	ioCls := mrb.ClassGet("IO").Value()
	pair, err := mrb.Funcall(ioCls, "pipe")
	if err != nil {
		t.Fatalf("IO.pipe: %v", err)
	}
	rw := pure.RArraySlice(pair)
	if len(rw) != 2 {
		t.Fatalf("IO.pipe len=%d", len(rw))
	}
	_, err = mrb.Funcall(rw[1], "write", mrb.StrNew("ping"))
	if err != nil {
		t.Fatalf("pipe write: %v", err)
	}
	_, _ = mrb.Funcall(rw[1], "close")
	ready, err := mrb.Funcall(mrb.KernelModule().Value(), "select", mrb.AryNewFromValues(rw[0]), mrb.NilValue(), mrb.NilValue(), pure.IntValue(0))
	if err != nil || !ready.IsArray() {
		t.Fatalf("Kernel.select on readable pipe: %v, %v", ready, err)
	}
	got, err := mrb.Funcall(rw[0], "read")
	if err != nil || got.String() != "ping" {
		t.Fatalf("pipe read: %q err=%v", got.String(), err)
	}
	_, _ = mrb.Funcall(rw[0], "close")

	// File.write / File.read / File.exist? / File.expand_path / Dir.entries
	tmp := t.TempDir()
	fpath := filepath.Join(tmp, "hello.txt")
	fileCls := mrb.ClassGet("File").Value()
	if _, err := mrb.Funcall(fileCls, "write", mrb.StrNew(fpath), mrb.StrNew("hello file")); err != nil {
		t.Fatalf("File.write: %v", err)
	}
	exists, err := mrb.Funcall(fileCls, "exist?", mrb.StrNew(fpath))
	if err != nil || !exists.Bool() {
		t.Fatalf("File.exist?: %v %v", exists.Bool(), err)
	}
	content, err := mrb.Funcall(fileCls, "read", mrb.StrNew(fpath))
	if err != nil || content.String() != "hello file" {
		t.Fatalf("File.read: %q err=%v", content.String(), err)
	}
	exp, err := mrb.Funcall(fileCls, "expand_path", mrb.StrNew("hello.txt"), mrb.StrNew(tmp))
	if err != nil {
		t.Fatalf("File.expand_path: %v", err)
	}
	realTmp, _ := filepath.EvalSymlinks(tmp)
	if exp.String() != filepath.Join(tmp, "hello.txt") && exp.String() != filepath.Join(realTmp, "hello.txt") {
		t.Fatalf("File.expand_path got %q", exp.String())
	}

	dirCls := mrb.ClassGet("Dir").Value()
	ents, err := mrb.Funcall(dirCls, "entries", mrb.StrNew(tmp))
	if err != nil {
		t.Fatalf("Dir.entries: %v", err)
	}
	found := false
	for _, e := range pure.RArraySlice(ents) {
		if e.String() == "hello.txt" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Dir.entries missing hello.txt: %v", ents)
	}
	display, err := mrb.Funcall(mrb.StrNew("display"), "display", sio)
	if err != nil || !display.IsNil() {
		t.Fatalf("Kernel#display: %v, %v", display, err)
	}
	_ = os.Remove(fpath)
}
