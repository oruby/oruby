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

// copy_stream from what is not a regular file writes chunk by chunk.
func TestCopyStreamToFilePure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	cls := mrb.DefineClass("ChunkSource", mrb.ObjectClass())
	left := []string{"cop", "ied"}
	mrb.DefineMethodV(cls, "read", func(m *pure.MrbState, _ pure.Value) pure.Value {
		if len(left) == 0 {
			return m.Value(nil)
		}
		buf := m.GetArgs()[1]
		if _, err := m.Funcall(buf, "replace", m.StrNew(left[0])); err != nil {
			return m.RaiseError(err)
		}
		left = left[1:]
		return buf
	}, pure.ArgsReq(2))
	src, err := mrb.Funcall(cls.Value(), "new")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out")
	n, err := mrb.Funcall(mrb.ClassGet("IO").Value(), "copy_stream", src, mrb.StrNew(path))
	if err != nil || n.Int() != 6 {
		t.Fatalf("copy_stream = %v, %v", n, err)
	}
	if b, _ := os.ReadFile(path); string(b) != "copied" {
		t.Fatalf("file holds %q", b)
	}
}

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
	if p := filepath.FromSlash(exp.String()); p != filepath.Join(tmp, "hello.txt") && p != filepath.Join(realTmp, "hello.txt") {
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

// IO#each_line and its alias IO#each, with a block, a separator, a limit and
// chomp:, and as an Enumerator. Results are MRI 4.1's.
func TestIOEachLinePure(t *testing.T) {
	compiler, _ := filepath.Abs("../../bin/orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	v, err := mrb.EvalString(`def pipe(s) = IO.pipe.tap { |r, w| w.write(s); w.close }.first
out = []
out << pipe("a\nb\nc").each_line.class
a = []
r = pipe("a\nbb\n\nc")
out << r.each_line(chomp: true) { |l| a << l }.equal?(r) << a
out << pipe("a,b,c").each(",").to_a.size
b = []; pipe("a,b,c").each(",") { |l| b << l }; out << b
c = []; pipe("abcdef\n").each_line(3) { |l| c << l }; out << c
out << pipe("x\ny\n").each_line.to_a
out.inspect
`, "io_each_line_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	want := `[Enumerator, true, ["a", "bb", "", "c"], 3, ["a,", "b,", "c"], ["abc", "def", "\n"], ["x\n", "y\n"]]`
	if err != nil || v.String() != want {
		t.Fatalf("got %v, %v", v.String(), err)
	}
}
