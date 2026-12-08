//go:build oruby_pure

package file_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby/pure"
)

func TestReadInternalEncodingPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("io/file"); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "euc-jp.txt")
	if err := os.WriteFile(filename, []byte("\xa4\xa2\xa4\xa4"), 0600); err != nil {
		t.Fatal(err)
	}
	file := mrb.ClassGet("File").Value()
	enc := mrb.EncodingClass().Value()
	binary := mrb.Call(enc, "find", "ASCII-8BIT")
	utf8 := mrb.Call(enc, "find", "UTF-8")
	for _, mode := range []string{"r:euc-jp:utf-8", "mode keyword", "set_encoding"} {
		t.Run(mode, func(t *testing.T) {
			var fd pure.Value
			var err error
			switch mode {
			case "mode keyword":
				opts := mrb.HashNew()
				mrb.HashSet(opts, mrb.SymbolValue(mrb.Intern("mode")), mrb.StrNew("r:euc-jp:utf-8"))
				fd, err = mrb.FuncallArgvKw(file, mrb.Intern("new"), []pure.Value{mrb.StrNew(filename)}, opts, nil)
			case "set_encoding":
				fd, err = mrb.Funcall(file, "new", mrb.StrNew(filename))
				if err == nil {
					_, err = mrb.Funcall(fd, "set_encoding", mrb.StrNew("EUC-JP"), utf8)
				}
			default:
				fd, err = mrb.Funcall(file, "new", mrb.StrNew(filename), mrb.StrNew(mode))
			}
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _, _ = mrb.Funcall(fd, "close") }()
			prefix, err := mrb.Funcall(fd, "read", pure.IntValue(2))
			if err != nil || prefix.String() != "\xa4\xa2" || mrb.Call(prefix, "encoding") != binary {
				t.Fatalf("read(2) = %q, %v", prefix.String(), err)
			}
			buf := mrb.StrNewBinaryOwned([]byte("replace me"))
			result, err := mrb.Funcall(fd, "read", pure.NilValue(), buf)
			if err != nil || result != buf || result.String() != "い" || mrb.Call(result, "encoding") != utf8 {
				t.Fatalf("read(nil, buf) = %q, %v", result.String(), err)
			}
			eof, err := mrb.Funcall(fd, "read")
			if err != nil || !eof.IsString() || eof.String() != "" || mrb.Call(eof, "encoding") != utf8 {
				t.Fatalf("read at EOF = %q, %v", eof.String(), err)
			}
		})
	}
}
