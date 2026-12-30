package oserr

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestDescribe(t *testing.T) {
	path := func(op, p string) error { return &os.PathError{Op: op, Path: p, Err: syscall.ENOENT} }
	for _, c := range []struct {
		err             error
		mid, fn, detail string
	}{
		{path("open", "/x"), "read", "rb_sysopen", "/x"},
		{path("stat", "/x"), "stat", "rb_file_s_stat", "/x"},
		{path("stat", "/x"), "mtime", "rb_file_s_mtime", "/x"},
		{path("read", "/"), "read", "io_fread", "/"},
		{path("read", "/"), "gets", "", ""},
		{path("open", "|0"), "read", "", ""},
		{&os.LinkError{Op: "link", Old: "a", New: "b", Err: syscall.ENOENT}, "link", "rb_file_s_link", "(a, b)"},
		{errors.New("x"), "read", "", ""},
		{syscall.ENOENT, "read", "", ""},
	} {
		fn, detail, ok := Describe(c.err, c.mid)
		if fn != c.fn || ok != (c.fn != "") || ok && detail != c.detail {
			t.Errorf("Describe(%v, %q) = %q, %q, %v", c.err, c.mid, fn, detail, ok)
		}
	}
}
