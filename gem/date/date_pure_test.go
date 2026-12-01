//go:build oruby_pure

package date_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/date"
	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/time"
	"github.com/oruby/oruby/pure"
)

func TestDatePure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("date"); err != nil {
		t.Fatalf("require date: %v", err)
	}

	dateCls, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Date"))
	if err != nil {
		t.Fatalf("Date const: %v", err)
	}

	d, err := mrb.Funcall(dateCls, "new", pure.IntValue(2026), pure.IntValue(12), pure.IntValue(1))
	if err != nil {
		t.Fatalf("Date.new: %v", err)
	}
	sf, err := mrb.Funcall(d, "strftime", mrb.StrNew("%Y-%m-%d"))
	if err != nil || sf.String() != "2026-12-01" {
		t.Fatalf("Date#strftime = %v, %v", sf, err)
	}

	today, err := mrb.Funcall(dateCls, "today")
	if err != nil || today.IsNil() {
		t.Fatalf("Date.today = %v, %v", today, err)
	}

	parsed, err := mrb.Funcall(dateCls, "parse", mrb.StrNew("2026-12-01"))
	if err != nil {
		t.Fatalf("Date.parse: %v", err)
	}
	cmp, err := mrb.Funcall(d, "<=>", parsed)
	if err != nil || cmp.Int() != 0 {
		t.Fatalf("d <=> parsed = %v, %v", cmp, err)
	}

	next, err := mrb.Funcall(d, "+", pure.IntValue(1))
	if err != nil {
		t.Fatalf("d + 1: %v", err)
	}
	ns, err := mrb.Funcall(next, "strftime", mrb.StrNew("%Y-%m-%d"))
	if err != nil || ns.String() != "2026-12-02" {
		t.Fatalf("(d+1).strftime = %v, %v", ns, err)
	}

	dtCls, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("DateTime"))
	if err != nil {
		t.Fatalf("DateTime const: %v", err)
	}
	dt, err := mrb.Funcall(dtCls, "parse", mrb.StrNew("2026-12-01T15:30:45Z"))
	if err != nil {
		t.Fatalf("DateTime.parse: %v", err)
	}
	dts, err := mrb.Funcall(dt, "strftime", mrb.StrNew("%Y-%m-%d %H:%M:%S"))
	if err != nil || dts.String() != "2026-12-01 15:30:45" {
		t.Fatalf("DateTime#strftime = %v, %v", dts, err)
	}
}
