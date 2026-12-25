//go:build oruby_pure

package strscan_test

import (
	"runtime"
	"strings"
	"testing"

	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/strscan"
	"github.com/oruby/oruby/pure"
)

func TestStrscanPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("strscan"); err != nil {
		t.Fatalf("require strscan: %v", err)
	}
	reCls, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Regexp"))
	if err != nil {
		t.Fatalf("Regexp const: %v", err)
	}
	ssCls, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("StringScanner"))
	if err != nil {
		t.Fatalf("StringScanner const: %v", err)
	}

	sc, err := mrb.Funcall(ssCls, "new", mrb.StrNew("This is an example string"))
	if err != nil {
		t.Fatalf("StringScanner.new: %v", err)
	}

	reWord, _ := mrb.Funcall(reCls, "new", mrb.StrNew(`\w+`))
	reSpace, _ := mrb.Funcall(reCls, "new", mrb.StrNew(`\s+`))

	v, err := mrb.Funcall(sc, "scan", reWord)
	if err != nil || v.String() != "This" {
		t.Fatalf("scan = %v, %v; want This", v, err)
	}
	if _, err := mrb.Funcall(sc, "skip", reSpace); err != nil {
		t.Fatalf("skip: %v", err)
	}
	chk, err := mrb.Funcall(sc, "check", reWord)
	if err != nil || chk.String() != "is" {
		t.Fatalf("check = %v, %v; want is", chk, err)
	}
	pos, err := mrb.Funcall(sc, "pos")
	if err != nil || pos.Int() != 5 {
		t.Fatalf("pos = %v, %v; want 5", pos, err)
	}
	rest, err := mrb.Funcall(sc, "rest")
	if err != nil || rest.String() != "is an example string" {
		t.Fatalf("rest = %v, %v", rest, err)
	}
	eos, err := mrb.Funcall(sc, "eos?")
	if err != nil || eos.Bool() {
		t.Fatalf("eos? = %v, %v; want false", eos, err)
	}
}

// A scan does not copy the String: csv's parser took 10 s for 25,000 rows.
func TestStrscanDoesNotCopyPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("strscan"); err != nil {
		t.Fatal(err)
	}
	const size = 1 << 20
	sc, err := mrb.Funcall(mrb.ClassGet("StringScanner").Value(), "new", mrb.StrNew(strings.Repeat("ab ", size/3)))
	if err != nil {
		t.Fatal(err)
	}
	re, err := mrb.Funcall(mrb.ClassGet("Regexp").Value(), "new", mrb.StrNew(`\w+`))
	if err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range 100 {
		for name, arg := range map[string]pure.Value{"scan": re, "getch": pure.NilValue(), "check": mrb.StrNew("ab")} {
			args := []pure.Value{arg}
			if arg.IsNil() {
				args = nil
			}
			if _, err := mrb.Funcall(sc, name, args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	runtime.ReadMemStats(&after)
	if n := after.TotalAlloc - before.TotalAlloc; n > 2*size {
		t.Fatalf("300 calls allocated %d bytes", n)
	}
}
