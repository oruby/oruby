//go:build oruby_pure

package time

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	gotime "time"

	_ "github.com/oruby/oruby/gem/date"
	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/regexp/full"
	"github.com/oruby/oruby/pure"
)

func TestTimePure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("time"); err != nil {
		t.Fatalf("require time: %v", err)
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

	parsed, err := mrb.Funcall(timeCls, "parse", mrb.StrNew("2026-12-01T15:30:45Z"))
	if err != nil {
		t.Fatalf("Time.parse: %v", err)
	}
	cmpP, err := mrb.Funcall(parsed, "<=>", utc)
	if err != nil || cmpP.Int() != 0 {
		t.Fatalf("parsed <=> utc = %v, %v; want 0", cmpP, err)
	}
}

func TestTimeSubclassPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("time"); err != nil {
		t.Fatalf("require time: %v", err)
	}

	timeCls := mrb.ClassGet("Time")
	subCls := mrb.DefineClass("MyTime", timeCls)
	subCls.DefineMethod("tag", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		return mrb.SymbolValue(mrb.Intern("ok"))
	}, pure.ArgsNone())
	subVal := subCls.Value()

	checkClass := func(label string, v pure.Value, want *pure.RClass) {
		t.Helper()
		got, err := mrb.Funcall(v, "class")
		if err != nil {
			t.Fatalf("%s.class: %v", label, err)
		}
		if got.Class() != want {
			t.Fatalf("%s.class = %s, want %s", label, mrb.ClassName(got.Class()), mrb.ClassName(want))
		}
	}

	atInt, err := mrb.Funcall(subVal, "at", pure.IntValue(1000))
	if err != nil {
		t.Fatalf("MyTime.at(1000): %v", err)
	}
	checkClass("MyTime.at(1000)", atInt, subCls)
	tag, err := mrb.Funcall(atInt, "tag")
	if err != nil || tag != mrb.SymbolValue(mrb.Intern("ok")) {
		t.Fatalf("MyTime.at(1000).tag = %v, %v; want :ok", tag, err)
	}

	atFloat, err := mrb.Funcall(subVal, "at", mrb.FloatValue(1000.5))
	if err != nil {
		t.Fatalf("MyTime.at(1000.5): %v", err)
	}
	checkClass("MyTime.at(1000.5)", atFloat, subCls)

	plainAt, err := mrb.Funcall(timeCls.Value(), "at", pure.IntValue(1000))
	if err != nil {
		t.Fatalf("Time.at(1000): %v", err)
	}
	atTime, err := mrb.Funcall(subVal, "at", plainAt)
	if err != nil {
		t.Fatalf("MyTime.at(Time): %v", err)
	}
	checkClass("MyTime.at(Time)", atTime, subCls)

	now, err := mrb.Funcall(subVal, "now")
	if err != nil {
		t.Fatalf("MyTime.now: %v", err)
	}
	checkClass("MyTime.now", now, subCls)

	utc, err := mrb.Funcall(subVal, "utc", pure.IntValue(2020), pure.IntValue(1), pure.IntValue(1))
	if err != nil {
		t.Fatalf("MyTime.utc: %v", err)
	}
	checkClass("MyTime.utc", utc, subCls)

	local, err := mrb.Funcall(subVal, "local", pure.IntValue(2020), pure.IntValue(1), pure.IntValue(1))
	if err != nil {
		t.Fatalf("MyTime.local: %v", err)
	}
	checkClass("MyTime.local", local, subCls)

	getutc, err := mrb.Funcall(atInt, "getutc")
	if err != nil {
		t.Fatalf("getutc: %v", err)
	}
	checkClass("MyTime#getutc", getutc, subCls)

	getlocal, err := mrb.Funcall(atInt, "getlocal")
	if err != nil {
		t.Fatalf("getlocal: %v", err)
	}
	checkClass("MyTime#getlocal", getlocal, subCls)

	plus, err := mrb.Funcall(atInt, "+", pure.IntValue(10))
	if err != nil {
		t.Fatalf("MyTime#+: %v", err)
	}
	checkClass("MyTime#+", plus, timeCls)

	minus, err := mrb.Funcall(atInt, "-", pure.IntValue(10))
	if err != nil {
		t.Fatalf("MyTime#-: %v", err)
	}
	checkClass("MyTime#-", minus, timeCls)
}

// The civil forms the pg decoders and ActiveRecord use: Rational seconds,
// a utc_offset argument, in: and Time.new(string). A Rails timestamp lost
// its seconds and was read as local time before.
func TestTimeCivilPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("time"); err != nil {
		t.Fatalf("require time: %v", err)
	}
	local := gotime.Date(2026, 12, 7, 14, 7, 51, 0, gotime.Local)
	timeCls, _ := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("Time"))
	call := func(name string, args ...pure.Value) pure.Value {
		t.Helper()
		v, err := mrb.Funcall(timeCls, name, args...)
		if err != nil {
			t.Fatalf("Time.%s: %v", name, err)
		}
		return v
	}
	str := func(v pure.Value, meth string) string {
		t.Helper()
		s, err := mrb.Funcall(v, meth)
		if err != nil {
			t.Fatalf("%s: %v", meth, err)
		}
		return s.String()
	}
	iso := func(v pure.Value) string {
		t.Helper()
		s, err := mrb.Funcall(v, "iso8601", pure.IntValue(6))
		if err != nil {
			t.Fatalf("iso8601: %v", err)
		}
		return s.String()
	}
	i := pure.IntValue
	sec, err := mrb.Funcall(mrb.KernelModule().Value(), "Rational", i(51191234), i(1000000))
	if err != nil {
		t.Fatalf("Rational: %v", err)
	}
	inUTC := mrb.HashNew()
	mrb.HashSet(inUTC, mrb.SymbolValue(mrb.Intern("in")), mrb.StrNew("UTC"))

	for _, c := range []struct {
		name string
		got  string
		want string
	}{
		{"utc Rational sec", iso(call("utc", i(2026), i(12), i(7), i(14), i(7), sec)), "2026-12-07T14:07:51.191234Z"},
		{"utc Float sec", iso(call("utc", i(2026), i(12), i(7), i(14), i(7), mrb.FloatValue(51.5))), "2026-12-07T14:07:51.500000Z"},
		{"new Rational sec", iso(call("new", i(2026), i(12), i(7), i(14), i(7), sec)), local.Format("2006-01-02T15:04:05") + ".191234" + local.Format("-07:00")},
		{"new +00:00", str(call("new", i(2026), i(12), i(7), i(14), i(7), i(51), mrb.StrNew("+00:00")), "inspect"), "2026-12-07 14:07:51 +0000"},
		{"new UTC", str(call("new", i(2026), i(12), i(7), i(14), i(7), i(51), mrb.StrNew("UTC")), "inspect"), "2026-12-07 14:07:51 UTC"},
		{"new -05:30", str(call("new", i(2026), i(12), i(7), i(14), i(7), i(51), mrb.StrNew("-05:30")), "inspect"), "2026-12-07 14:07:51 -0530"},
		{"new offset Integer", str(call("new", i(2026), i(12), i(7), i(14), i(7), i(51), i(3600)), "inspect"), "2026-12-07 14:07:51 +0100"},
		{"new string in: UTC", str(call("new", mrb.StrNew("2026-12-07 14:07:51.191234"), inUTC), "inspect"), "2026-12-07 14:07:51.191234 UTC"},
		{"new string local", str(call("new", mrb.StrNew("2026-12-07 14:07:51.191234")), "inspect"), local.Format("2006-01-02 15:04:05") + ".191234 " + local.Format("-0700")},
		{"new string zone", str(call("new", mrb.StrNew("2026-12-07T14:07:51+02:00")), "inspect"), "2026-12-07 14:07:51 +0200"},
	} {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}

	if _, err := mrb.Funcall(timeCls, "new", mrb.StrNew("2026-12-07")); err == nil || !strings.Contains(err.Error(), "no time information") {
		t.Errorf(`Time.new("2026-12-07") error = %v, want no time information`, err)
	}
}

// TestTimeFloatSecondsPure: Float seconds are the Float's exact value,
// floored to nanoseconds, in Time#+, Time#-, Time.at and Time.utc (MRI 4.1's
// output). Time + 0.5 once added 5 seconds.
func TestTimeFloatSecondsPure(t *testing.T) {
	compiler, _ := filepath.Abs("../../bin/orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	v, err := mrb.EvalString(`t = Time.utc(2026, 9, 22, 11, 43, 5)
[(t + 0.042).nsec, (t + 0.042).strftime("%H%M%S%3N"), (t + 0.5).nsec, (t + 0.5).sec, (t + 1.25).usec, (t + 1.25).sec,
 (t - 0.042).nsec, (t - 0.042).sec, (t - 2.5).sec, Time.at(1.042).nsec, Time.at(-1.5).to_i, Time.at(-1.5).nsec,
 Time.at(1.5).usec, Time.utc(2026, 1, 1, 0, 0, 5.25).nsec, (t + 1e-9).nsec, (t + 86400.5).day].inspect
`, "time_float_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil || v.String() != `[42000000, "114305042", 500000000, 5, 250000, 6, 957999999, 4, 2, 42000000, -2, 500000000, 500000, 250000000, 1, 23]` {
		t.Fatalf("got %v, %v", v.String(), err)
	}
}

// Time#tv_sec, #tv_usec and #tv_nsec are MRI's aliases of to_i, usec and
// nsec (the mail gem's random_tag calls tv_usec). MRI 4.1's output.
func TestTimeTvAliasesPure(t *testing.T) {
	compiler, _ := filepath.Abs("../../bin/orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	// isdst is MRI's alias of dst?; Time.utc/local take Time#to_a's ten
	// arguments (ActiveSupport's Time#change uses both)
	v, err := mrb.EvalString(`t = Time.at(1700000000, 123456789, :nsec); [t.tv_sec, t.tv_usec, t.tv_nsec, t.utc.isdst, t.isdst == t.dst?,
  Time.utc(5, 4, 3, 2, 1, 2020, 9, 9, true, "X").to_s, Time.utc(2020, 1, 2, 3, 4, 5, 6, 7).to_s,
  Time.local(5, 4, 3, 2, 1, 2020, nil, nil, false, nil).day, (Time.utc(1, 2, 3, 4, 5, 6, 7, 8, 9) rescue $!.message)].inspect`,
		"time_tv_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil || v.String() != `[1700000000, 123456, 123456789, false, true, "2020-01-02 03:04:05 UTC", "2020-01-02 03:04:05 UTC", 2, "wrong number of arguments (given 9, expected 1..8)"]` {
		t.Fatalf("got %v, %v", v.String(), err)
	}
}
