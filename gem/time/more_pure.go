//go:build oruby_pure

package time

import (
	"math/big"
	"strings"
	"time"

	"github.com/oruby/oruby/gem/internal/strftime"
	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

// initMore defines Time#round, #floor, #ceil, #iso8601, #to_r, #subsec and
// #deconstruct_keys. Port of: time.c of MRI 4.1.
func initMore(mrb *rt.MrbState, t rt.RClass) {
	for _, name := range []string{"getlocal", "localtime"} {
		t.DefineMethodV(name, func(mrb *rt.MrbState, self rt.Value) rt.Value {
			tm := getTime(mrb, self)
			if args := mrb.GetArgs(); args.Len() == 0 || args.Item(0).IsNil() {
				tm = tm.Local()
			} else {
				loc, err := utcOffsetArg(mrb, args.Item(0))
				if err != nil {
					return mrb.RaiseError(err)
				}
				tm = tm.In(loc)
			}
			if name == "localtime" {
				setTime(mrb, self, tm)
				return self
			}
			return timeValueClass(mrb, mrb.ObjClass(self), self, tm)
		}, mrb.ArgsOpt(1))
	}
	t.DefineMethodV("eql?", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		o, err := getTimeCheck(mrb, mrb.GetArgsFirst())
		return rt.Bool(err == nil && getTime(mrb, self).Equal(o)).Value()
	}, mrb.ArgsReq(1))
	t.DefineMethodV("hash", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		tm := getTime(mrb, self)
		return rt.Integer(int((tm.Unix()*1000003 ^ int64(tm.Nanosecond())) & (1<<61 - 1)))
	}, mrb.ArgsNone())
	digits := func(mrb *rt.MrbState) (int, error) {
		args := mrb.GetArgs()
		if args.Len() == 0 {
			return 0, nil
		}
		n, err := rb.Int(mrb, args.Item(0))
		if err == nil && n < 0 {
			return 0, rt.EArgumentError("negative ndigits given")
		}
		return int(n), err
	}
	for _, name := range []string{"round", "floor", "ceil"} {
		t.DefineMethodV(name, func(mrb *rt.MrbState, self rt.Value) rt.Value {
			n, err := digits(mrb)
			if err != nil {
				return mrb.RaiseError(err)
			}
			tm := getTime(mrb, self)
			unit := time.Second
			for i := 0; i < n && unit > 1; i++ {
				unit /= 10
			}
			rest := time.Duration(tm.Nanosecond()) % unit
			tm = tm.Add(-rest)
			if name == "round" && rest*2 >= unit || name == "ceil" && rest > 0 {
				tm = tm.Add(unit)
			}
			return timeValueClass(mrb, mrb.ObjClass(self), self, tm)
		}, mrb.ArgsOpt(1))
	}
	for _, name := range []string{"iso8601", "xmlschema"} {
		t.DefineMethodV(name, func(mrb *rt.MrbState, self rt.Value) rt.Value {
			n, err := digits(mrb)
			if err != nil {
				return mrb.RaiseError(err)
			}
			tm := getTime(mrb, self)
			f := Fields(tm)
			s := strftime.Format("%Y-%m-%dT%H:%M:%S", f)
			if n > 0 {
				frac := strftime.Format("%9N", f)
				if n <= len(frac) {
					frac = frac[:n]
				} else {
					frac += strings.Repeat("0", n-len(frac))
				}
				s += "." + frac
			}
			if f.UTC {
				s += "Z"
			} else {
				s += strftime.Format("%:z", f)
			}
			return mrb.StrNew(s)
		}, mrb.ArgsOpt(1))
	}
	subsec := func(mrb *rt.MrbState, tm time.Time) (rt.Value, error) {
		ns := tm.Nanosecond()
		if ns == 0 {
			return rt.MrbFixnumValue(0), nil
		}
		return rt.Funcall(mrb, mrb.KernelModule().Value(), "Rational", rt.MrbFixnumValue(ns), rt.MrbFixnumValue(1_000_000_000))
	}
	t.DefineMethodV("subsec", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		v, err := subsec(mrb, getTime(mrb, self))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, mrb.ArgsNone())
	t.DefineMethodV("to_r", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		tm := getTime(mrb, self)
		n := new(big.Int).Mul(big.NewInt(tm.Unix()), big.NewInt(1_000_000_000))
		n.Add(n, big.NewInt(int64(tm.Nanosecond())))
		v, err := rt.Funcall(mrb, mrb.KernelModule().Value(), "Rational", mrb.Value(n), rt.MrbFixnumValue(1_000_000_000))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, mrb.ArgsNone())
	t.DefineMethodV("deconstruct_keys", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		tm, want := getTime(mrb, self), mrb.GetArgsFirst()
		if !want.IsNil() && !want.IsArray() {
			return mrb.RaiseError(rt.ETypeError("wrong argument type %s (expected Array or nil)", mrb.ClassOf(want).Name()))
		}
		sub, err := subsec(mrb, tm)
		if err != nil {
			return mrb.RaiseError(err)
		}
		h := mrb.HashNew()
		for _, f := range []struct {
			name string
			v    rt.Value
		}{
			{"year", rt.MrbFixnumValue(tm.Year())}, {"month", rt.MrbFixnumValue(int(tm.Month()))},
			{"day", rt.MrbFixnumValue(tm.Day())}, {"yday", rt.MrbFixnumValue(tm.YearDay())},
			{"wday", rt.MrbFixnumValue(int(tm.Weekday()))}, {"hour", rt.MrbFixnumValue(tm.Hour())},
			{"min", rt.MrbFixnumValue(tm.Minute())}, {"sec", rt.MrbFixnumValue(tm.Second())},
			{"subsec", sub}, {"dst", mrb.BoolValue(isDST(tm))}, {"zone", timeZone(mrb, self)},
		} {
			mrb.HashSet(h, mrb.SymbolValue(mrb.Intern(f.name)), f.v)
		}
		if want.IsNil() {
			return h
		}
		out := mrb.HashNew()
		for _, k := range want.Array() {
			if !mrb.HashKeyP(h, k) {
				break
			}
			mrb.HashSet(out, k, mrb.HashGet(h, k))
		}
		return out
	}, mrb.ArgsReq(1))
}

// utcOffsetArg is a utc_offset argument: "+HH:MM", "UTC", "A".."Z", seconds.
func utcOffsetArg(mrb *rt.MrbState, v rt.Value) (*time.Location, error) {
	const want = `"+HH:MM", "-HH:MM", "UTC" or "A".."I","K".."Z" expected for utc_offset: `
	if !v.IsString() {
		n, err := rb.Int(mrb, v)
		if err != nil {
			return nil, err
		}
		if n <= -86400 || n >= 86400 {
			return nil, rt.EArgumentError("utc_offset out of range")
		}
		return time.FixedZone("", int(n)), nil
	}
	s := v.String()
	if s == "UTC" || s == "Z" || s == "-00:00" {
		return time.UTC, nil
	}
	if len(s) == 1 && s[0] >= 'A' && s[0] <= 'Y' && s[0] != 'J' {
		h := int(s[0]-'A') + 1
		switch {
		case s[0] > 'M':
			h = -int(s[0]-'N') - 1
		case s[0] > 'J':
			h--
		}
		return time.FixedZone("", h*3600), nil
	}
	if len(s) < 3 || s[0] != '+' && s[0] != '-' {
		return nil, rt.EArgumentError("%s", want+s)
	}
	digits := strings.ReplaceAll(s[1:], ":", "")
	// "+HH", "+HHMM", "+HH:MM", "+HHMMSS", "+HH:MM:SS"
	if n := len(digits); n != 2 && n != 4 && n != 6 || len(s)-1 != n && len(s)-1 != n+n/2-1 {
		return nil, rt.EArgumentError("%s", want+s)
	}
	off := 0
	for i := 0; i < len(digits); i += 2 {
		if digits[i] < '0' || digits[i] > '9' || digits[i+1] < '0' || digits[i+1] > '9' {
			return nil, rt.EArgumentError("%s", want+s)
		}
		n := int(digits[i]-'0')*10 + int(digits[i+1]-'0')
		if i > 0 && n > 59 || i == 0 && n > 23 {
			return nil, rt.EArgumentError("utc_offset out of range")
		}
		off += n * []int{3600, 60, 1}[i/2]
	}
	if s[0] == '-' {
		off = -off
	}
	return time.FixedZone("", off), nil
}
