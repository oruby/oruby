//go:build oruby_pure

package time

import (
	"testing"

	_ "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/pure"
)

func TestTimePure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("time/core"); err != nil {
		t.Fatalf("require time/core: %v", err)
	}

	timeCls, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Time"))
	if err != nil {
		t.Fatalf("Time const: %v", err)
	}

	now, err := mrb.Funcall(timeCls, "now")
	if err != nil || now.IsNil() {
		t.Fatalf("Time.now: %v, %v", now, err)
	}

	utc, err := mrb.Funcall(timeCls, "utc", pure.IntValue(2026), pure.IntValue(12), pure.IntValue(1), pure.IntValue(15), pure.IntValue(30), pure.IntValue(45))
	if err != nil {
		t.Fatalf("Time.utc: %v", err)
	}

	sf, err := mrb.Funcall(utc, "strftime", mrb.StrNew("%Y-%m-%d %H:%M:%S %Z"))
	if err != nil || sf.String() != "2026-12-01 15:30:45 UTC" {
		t.Fatalf("strftime = %v, %v", sf, err)
	}

	toi, err := mrb.Funcall(utc, "to_i")
	if err != nil || toi.Int() <= 0 {
		t.Fatalf("to_i = %v, %v", toi, err)
	}
	tof, err := mrb.Funcall(utc, "to_f")
	if err != nil || tof.Float64() <= 0 {
		t.Fatalf("to_f = %v, %v", tof, err)
	}

	at, err := mrb.Funcall(timeCls, "at", toi)
	if err != nil {
		t.Fatalf("Time.at: %v", err)
	}
	cmp, err := mrb.Funcall(utc, "<=>", at)
	if err != nil || cmp.Int() != 0 {
		t.Fatalf("utc <=> at = %v, %v; want 0", cmp, err)
	}

	later, err := mrb.Funcall(utc, "+", pure.IntValue(90))
	if err != nil {
		t.Fatalf("utc + 90: %v", err)
	}
	diff, err := mrb.Funcall(later, "-", utc)
	if err != nil || diff.Float64() != 90.0 {
		t.Fatalf("later - utc = %v, %v; want 90.0", diff, err)
	}
}
