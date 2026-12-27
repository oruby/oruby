package time

import (
	_ "embed"
	"math"
	"time"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

// Ruby 4.1's lib/time.rb (Time.parse, strptime, rfc3339, #rfc2822, #httpdate)
//
//go:embed time.rb
var timeRb []byte

func init() {
	// require "time" is MRI's time.rb over the core Time ("time/core", which
	// core_ext loads at startup)
	rt.LazyGem("time", func(mrb *rt.MrbState) interface{} {
		mrb.Require("time/core")
		rb.LoadRuby(mrb, "time.rb", timeRb)
		return nil
	})
	rt.Gem("time/core", func(mrb *rt.MrbState) interface{} {
		t := mrb.DefineClass("Time", mrb.ObjectClass())
		t.RegisterGoClass(&time.Time{})
		t.AttachType(time.Time{})
		t.Include(mrb.ModuleGet("Comparable"))
		initTZ(mrb, t)
		initMarshal(mrb, t)
		initParse(mrb, t)

		t.DefineClassMethodV("at", timeAt, mrb.ArgsArg(1, 2))
		t.DefineClassMethodV("gm", timeNewUTC, mrb.ArgsArg(1, 9))
		t.DefineClassMethodV("local", timeNewLocal, mrb.ArgsArg(1, 9))
		t.DefineClassMethodV("mktime", timeNewLocal, mrb.ArgsArg(1, 9))
		t.DefineClassMethodV("now", timeNow, mrb.ArgsNone())
		t.DefineClassMethodV("utc", timeNewUTC, mrb.ArgsArg(1, 9))

		t.DefineMethodV("initialize", timeInit, mrb.ArgsArg(0, 7))
		t.DefineMethodV("initialize_copy", timeInitCopy, mrb.ArgsReq(1))
		t.DefineMethodV("==", timeEq, mrb.ArgsReq(1))
		t.DefineMethod("<=>", timeCmp, mrb.ArgsReq(1))
		t.DefineMethodV("+", timePlus, mrb.ArgsReq(1))
		t.DefineMethodV("-", timeMinus, mrb.ArgsReq(1))
		t.DefineMethod("to_s", timeToS, mrb.ArgsNone())
		t.DefineMethod("inspect", timeInspectSubsec, mrb.ArgsNone())
		t.DefineMethodV("asctime", timeAsctime, mrb.ArgsNone())
		t.DefineMethodV("ctime", timeAsctime, mrb.ArgsNone())
		t.DefineMethodV("day", timeDay, mrb.ArgsNone())
		t.DefineMethodV("dst?", timeIsDst, mrb.ArgsNone())
		t.DefineMethodV("isdst", timeIsDst, mrb.ArgsNone()) // MRI's alias of dst?
		t.DefineMethodV("getgm", timeGetutc, mrb.ArgsNone())
		t.DefineMethodV("getlocal", timeGetlocal, mrb.ArgsOpt(1))
		t.DefineMethodV("getutc", timeGetutc, mrb.ArgsNone())
		t.DefineMethodV("gmt?", timeIsUtc, mrb.ArgsNone())
		t.DefineMethodV("gmtime", timeUtc, mrb.ArgsNone())
		t.DefineMethodV("hour", timeHour, mrb.ArgsNone())
		t.DefineMethodV("localtime", timeLocaltime, mrb.ArgsOpt(1))
		t.DefineMethodV("mday", timeDay, mrb.ArgsNone())
		t.DefineMethodV("min", timeMin, mrb.ArgsNone())

		t.DefineMethodV("mon", timeMon, mrb.ArgsNone())
		t.DefineMethodV("month", timeMon, mrb.ArgsNone())

		t.DefineMethodV("sec", timeSec, mrb.ArgsNone())
		t.DefineMethodV("to_i", timeToI, mrb.ArgsNone())
		t.DefineMethodV("to_f", timeToF, mrb.ArgsNone())
		t.DefineMethodV("usec", timeUsec, mrb.ArgsNone())
		t.DefineMethodV("nsec", timeNsec, mrb.ArgsNone())
		// MRI's aliases (time.c): tv_sec is to_i, tv_usec usec, tv_nsec nsec
		t.DefineMethodV("tv_sec", timeToI, mrb.ArgsNone())
		t.DefineMethodV("tv_usec", timeUsec, mrb.ArgsNone())
		t.DefineMethodV("tv_nsec", timeNsec, mrb.ArgsNone())
		t.DefineMethodV("subsec", func(mrb *rt.MrbState, self rt.Value) rt.Value {
			ns := getTime(mrb, self).Nanosecond()
			if ns == 0 {
				return rt.Integer(0).Value()
			}
			return mrb.FloatValue(float64(ns) / 1e9).Value()
		}, mrb.ArgsNone())
		t.DefineMethodV("utc", timeUtc, mrb.ArgsNone())
		t.DefineMethodV("utc?", timeIsUtc, mrb.ArgsNone())
		t.DefineMethodV("wday", timeWday, mrb.ArgsNone())
		t.DefineMethodV("yday", timeYday, mrb.ArgsNone())
		t.DefineMethodV("year", timeYear, mrb.ArgsNone())
		t.DefineMethodV("zone", timeZone, mrb.ArgsNone())

		t.DefineMethodV("sunday?", timeIsSunday, mrb.ArgsNone())
		t.DefineMethodV("monday?", timeIsMonday, mrb.ArgsNone())
		t.DefineMethodV("tuesday?", timeIsTuesday, mrb.ArgsNone())
		t.DefineMethodV("wednesday?", timeIsWednesday, mrb.ArgsNone())
		t.DefineMethodV("thursday?", timeIsThursday, mrb.ArgsNone())
		t.DefineMethodV("friday?", timeIsFriday, mrb.ArgsNone())
		t.DefineMethodV("saturday?", timeIsSaturday, mrb.ArgsNone())

		t.DefineMethod("to_a", timeToA, mrb.ArgsNone())
		t.DefineMethod("strftime", timeStrftime, mrb.ArgsReq(1))
		t.DefineMethodV("utc_offset", timeUTCOffset, mrb.ArgsNone())
		initMore(mrb, t)
		t.DefineAlias("gmt_offset", "utc_offset")
		t.DefineAlias("gmtoff", "utc_offset")

		return nil
	})
}

func timeNow(mrb *rt.MrbState, self rt.Value) rt.Value {
	return timeValue(mrb, self, time.Now())
}

func timeAt(mrb *rt.MrbState, self rt.Value) rt.Value {
	args := mrb.GetArgs()
	arg1 := args.ItemDef(0, rt.MrbFixnumValue(0))
	arg2 := args.ItemDef(1, rt.MrbFixnumValue(0))
	unit := ""
	if args.Len() >= 3 && !args.Item(2).IsNil() {
		unit = mrb.String(args.Item(2))
	}
	subsecNsec := func(v rt.Value) int64 {
		f := v.Float64()
		switch unit {
		case "nanosecond", "nsec":
			return int64(f)
		case "millisecond", "msec":
			return int64(f * 1e6)
		default:
			return int64(f * 1e3)
		}
	}

	switch arg1.Type() {
	case rt.MrbTTFixnum:
		if arg2.IsFloat() && (math.IsNaN(arg2.Float64()) || math.IsInf(arg2.Float64(), 0)) {
			return mrb.Raise(mrb.EFloatDomainError(), "value out of range")
		}

		t := time.Unix(arg1.Int64(), subsecNsec(arg2))
		return timeValue(mrb, self, t)

	case rt.MrbTTFloat:
		f := arg1.Float64()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return mrb.Raise(mrb.EFloatDomainError(), "value out of range")
		}
		sec, ns := floatSecNsec(f)
		return timeValue(mrb, self, time.Unix(sec, ns))

	case rt.MrbTTCData:
		switch t := mrb.Data(arg1).(type) {
		case *time.Time:
			return timeValue(mrb, self, *t)
		case time.Time:
			return timeValue(mrb, self, t)
		}
	}
	return mrb.ETypeError().Raisef("can't convert %v into an exact number", mrb.TypeName(arg1))
}

// argSlice copies the arguments of a Go method (rt.RArgs differs between
// the runtimes) so a trailing zone or keyword Hash can be cut off
func argSlice(a rt.RArgs) []rt.Value {
	s := make([]rt.Value, a.Len())
	for i := range s {
		s[i] = a.Item(i)
	}
	return s
}

// timeCreate builds Time.utc/local/new's time from the civil fields in a:
// year, mon, day, hour, min, sec, usec, or the 10 of Time#to_a
func timeCreate(mrb *rt.MrbState, a []rt.Value, loc *time.Location) (time.Time, error) {
	if len(a) == 0 {
		return time.Now().UTC(), nil
	}

	if a[0].IsNil() {
		return time.Time{}, rt.ETypeError("no implicit conversion of nil into Integer")
	}

	at := func(i int, def rt.Value) rt.Value {
		if i < len(a) && !a[i].IsNil() {
			return a[i]
		}
		return def
	}
	intAt := func(i, def int) int {
		if i < len(a) && !a[i].IsNil() {
			return int(a[i].Int())
		}
		return def
	}

	var y, m, d, hh, mm, ss int
	var ns int64
	var mV, ssV, msV rt.Value

	if len(a) == 10 {
		ssV = a[0]
		mm = intAt(1, 0)
		hh = intAt(2, 0)
		d = intAt(3, 1)
		mV = at(4, rt.MrbFixnumValue(0))
		y = intAt(5, 0)

		ss = rt.MrbFixnum(ssV)
		ns = 0
	} else {
		y = intAt(0, 0)
		mV = at(1, rt.MrbFixnumValue(0))
		d = intAt(2, 1)
		hh = intAt(3, 0)
		mm = intAt(4, 0)
		ssV = at(5, rt.MrbFixnumValue(0))
		msV = at(6, rt.MrbFixnumValue(0))

		switch {
		case ssV.IsInteger():
			ss = rt.MrbFixnum(ssV)
			// usec, which may carry a fraction of a microsecond
			if msV.IsInteger() {
				ns = msV.Int64() * 1000
			} else {
				ms := 0.0
				if msV.IsFloat() {
					ms = msV.Float64()
				} else if fl, err := mrb.Float(msV); err == nil {
					ms = fl.Float64()
				}
				if math.IsNaN(ms) || math.IsInf(ms, 0) {
					return time.Time{}, rt.EFloatDomainError("value out of range")
				}
				ns = int64(ms * 1000)
			}
		case ssV.IsFloat():
			f := ssV.Float64()
			if math.IsNaN(f) || math.IsInf(f, 0) {
				return time.Time{}, rt.EFloatDomainError("value out of range")
			}
			// the Float's exact fraction, truncated to nanoseconds (MRI)
			sec, n := floatSecNsec(f)
			ss, ns = int(sec), n
		default:
			// a Rational (the pg decoders pass sec + Rational(frac)) or
			// another Numeric: exact, by #to_r
			s, n, err := exactSeconds(mrb, ssV)
			if err != nil {
				return time.Time{}, err
			}
			ss, ns = s, n
		}
	}

	// Month
	if mV.IsString() {
		switch mV.String() {
		case "jan":
			m = 1
		case "feb":
			m = 2
		case "mar":
			m = 3
		case "apr":
			m = 4
		case "may":
			m = 5
		case "jun":
			m = 6
		case "jul":
			m = 7
		case "aug":
			m = 8
		case "sep":
			m = 9
		case "oct":
			m = 10
		case "nov":
			m = 11
		case "dec":
			m = 12
		default:
			return time.Time{}, rt.ETypeError("mon out of range")
		}
	} else {
		m = rt.MrbFixnum(mV)
		if m == 0 {
			m = 1
		} else if m < 0 || m > 12 {
			return time.Time{}, rt.EArgumentError(monthRange)
		}
	}

	return time.Date(y, time.Month(m), d, hh, mm, ss, int(ns), loc), nil
}

// timeArgs are Time.utc/local's arguments: year, mon, day, hour, min, sec,
// usec (and an ignored eighth), or MRI's ten of Time#to_a (sec, min, hour, day, mon, year, wday,
// yday, isdst, zone), of which wday, yday, isdst and zone are ignored
// (ActiveSupport's Time#change passes them).
func timeArgs(mrb *rt.MrbState) ([]rt.Value, error) {
	a := argSlice(mrb.GetArgs())
	switch len(a) {
	case 10:
		return []rt.Value{a[5], a[4], a[3], a[2], a[1], a[0]}, nil
	case 8:
		return a[:7], nil // MRI ignores the eighth
	case 9:
		return nil, rt.EArgumentError("wrong number of arguments (given 9, expected 1..8)")
	}
	return a, nil
}

func timeNewUTC(mrb *rt.MrbState, self rt.Value) rt.Value {
	a, err := timeArgs(mrb)
	if err != nil {
		return mrb.RaiseError(err)
	}
	t, err := timeCreate(mrb, a, time.UTC)
	if err != nil {
		return mrb.RaiseError(err)
	}

	return timeValue(mrb, self, t)
}

func timeNewLocal(mrb *rt.MrbState, self rt.Value) rt.Value {
	a, err := timeArgs(mrb)
	if err != nil {
		return mrb.RaiseError(err)
	}
	t, err := timeCreate(mrb, a, time.Local)
	if err != nil {
		return mrb.RaiseError(err)
	}

	return timeValue(mrb, self, t)
}

// timeInit is Time.new(year, mon, day, hour, min, sec, zone, in: zone)
// and Time.new("yyyy-mm-dd hh:mm:ss[.frac][ zone]", in: zone)
func timeInit(mrb *rt.MrbState, self rt.Value) rt.Value {
	a := argSlice(mrb.GetArgs())
	var zone rt.Value
	hasZone := false
	// the keyword Hash (pure passes it as the last argument)
	if n := len(a); n > 0 && a[n-1].Type() == rt.MrbTTHash {
		in, err := rt.Funcall(mrb, a[n-1], "[]", mrb.SymbolValue(mrb.Intern("in")))
		if err != nil {
			return mrb.RaiseError(err)
		}
		a = a[:n-1]
		if !in.IsNil() {
			zone, hasZone = in, true
		}
	}
	if len(a) == 7 {
		if !a[6].IsNil() {
			zone, hasZone = a[6], true
		}
		a = a[:6]
	}
	loc := localLocation()
	if hasZone {
		l, err := zoneLocation(mrb, zone)
		if err != nil {
			return mrb.RaiseError(err)
		}
		loc = l
	}
	if len(a) == 0 {
		setTime(mrb, self, time.Now().In(loc))
		return self
	}
	if len(a) == 1 && a[0].IsString() {
		t, err := parseTimeNew(a[0].String(), loc)
		if err != nil {
			return mrb.RaiseError(err)
		}
		setTime(mrb, self, t)
		return self
	}
	t, err := timeCreate(mrb, a, loc)
	if err != nil {
		return mrb.RaiseError(err)
	}
	setTime(mrb, self, t)
	return self
}

func timeInitCopy(mrb *rt.MrbState, self rt.Value) rt.Value {
	arg := mrb.GetArgsFirst()

	switch t := mrb.Data(arg).(type) {
	case time.Time:
		setTime(mrb, self, t)
	case *time.Time:
		setTime(mrb, self, *t)
	default:
		return mrb.EArgumentError().Raise("invalid argument")
	}

	return self
}
