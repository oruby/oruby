package compiler

import (
	"strings"
	"testing"
)

// Each function takes its own inline caches at entry, numbered from 0; what
// has none is left alone.
func TestLocalizeFnICs(t *testing.T) {
	src := "package g\n\nvar x = 1\n\nfunc A() {\n" + pkgTablesPrologue + "\tf(&_ic_7)\n\tg(&_ic_9, &_ic_7)\n}\n" +
		"\nfunc B() {\n" + pkgTablesPrologue + "\t_ = _t.Syms[1]\n}\n" +
		"\nfunc C() {\n" + pkgTablesPrologue + "\tfunc() { f(&_ic_10) }()\n}\n"
	fns := 4
	got := localizeFnICs(src, &fns)
	want := "package g\n\nvar x = 1\n\nfunc A() {\n" + pkgTablesPrologue +
		"\t_ics := (*[2]oruby.AotIC)(_t.FnICs(4, 2))\n\tf(&_ics[0])\n\tg(&_ics[1], &_ics[0])\n}\n" +
		"\nfunc B() {\n" + pkgTablesPrologue + "\t_ = _t.Syms[1]\n}\n" +
		"\nfunc C() {\n" + pkgTablesPrologue +
		"\t_ics := (*[1]oruby.AotIC)(_t.FnICs(5, 1))\n\tfunc() { f(&_ics[0]) }()\n}\n"
	if got != want || fns != 6 {
		t.Fatalf("fns %d, got:\n%s", fns, strings.ReplaceAll(got, "\t", "  "))
	}
}
