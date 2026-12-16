package pg

import (
	"testing"

	"github.com/oruby/oruby/gem/rb"
	_ "github.com/oruby/oruby/gem/time"
	rt "github.com/oruby/oruby/rt"
)

func TestPGTimestampFastDecoderParity(t *testing.T) {
	mrb := rt.MrbOpen()
	defer mrb.Close()
	if _, err := rt.Funcall(mrb, mrb.TopSelf(), "require", "pg"); err != nil {
		t.Fatal(err)
	}

	newDec := func(name string) rt.Value {
		cls := rb.ClassPath(mrb, "PG::TextDecoder::"+name)
		if cls.IsNil() {
			t.Fatalf("missing PG::TextDecoder::%s", name)
		}
		v, err := rt.Funcall(mrb, cls.Value(), "new")
		if err != nil {
			t.Fatal(err)
		}
		return v
	}

	samples := []string{
		"2026-12-07 14:07:51.191234",
		"2026-12-07 14:07:51",
		"2026-12-07T14:07:51.5+02:00",
		"2026-12-07 14:07:51.123456-05",
		"2026-12-07 14:07:51Z",
	}
	modes := []struct {
		mode uint8
		dec  rt.Value
	}{
		{pgDecTimestampUtc, newDec("TimestampUtc")},
		{pgDecTimestampLocal, newDec("TimestampWithoutTimeZone")},
		{pgDecTimestampWithTZ, newDec("TimestampWithTimeZone")},
		{pgDecTimestampUtcToLocal, newDec("TimestampUtcToLocal")},
	}
	timeCls := mrb.ClassGet("Time")
	for _, tc := range modes {
		for _, s := range samples {
			rbVal, err := rt.Funcall(mrb, tc.dec, "decode", s)
			if err != nil {
				t.Fatalf("ruby decode(%q): %v", s, err)
			}
			goT, ok := parsePGTimestamp([]byte(s), tc.mode)
			if !ok {
				t.Fatalf("parsePGTimestamp(%q, %d) returned false", s, tc.mode)
			}
			goVal := mrb.DataWrapInterface(timeCls, goT).Value()
			eq := mrb.Call(goVal, "==", rbVal)
			if !eq.Bool() {
				t.Fatalf("mismatch for %q mode=%d: go=%s ruby=%s", s, tc.mode, mrb.Call(goVal, "inspect"), mrb.Call(rbVal, "inspect"))
			}
			goOff := mrb.Call(goVal, "utc_offset")
			rbOff := mrb.Call(rbVal, "utc_offset")
			if goOff.Int() != rbOff.Int() {
				t.Fatalf("offset mismatch for %q mode=%d: go=%d ruby=%d", s, tc.mode, goOff.Int(), rbOff.Int())
			}
			goUtc := mrb.Call(goVal, "utc?")
			rbUtc := mrb.Call(rbVal, "utc?")
			if goUtc.Bool() != rbUtc.Bool() {
				t.Fatalf("utc? mismatch for %q mode=%d: go=%v ruby=%v", s, tc.mode, goUtc.Bool(), rbUtc.Bool())
			}
		}
	}
}
