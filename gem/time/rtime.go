package time

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/oruby/oruby/rt"
)

func getTime(mrb *rt.MrbState, self rt.Value) time.Time {
	switch t := mrb.Data(self).(type) {
	case time.Time:
		return t
	case *time.Time:
		return *t
	}

	panic(fmt.Sprintf("unexpected value %v, for Time value", mrb.Data(self)))
}

func getTimeCheck(mrb *rt.MrbState, self rt.Value) (time.Time, error) {
	switch t := mrb.Data(self).(type) {
	case time.Time:
		return t, nil
	case *time.Time:
		return *t, nil
	}

	return time.Time{}, rt.EArgumentError("invalud value")
}

func setTime(mrb *rt.MrbState, v rt.Value, t time.Time) {
	switch d := mrb.Data(v).(type) {
	case time.Time:
		mrb.DataSetInterface(v, t)
	case *time.Time:
		*d = t
	case nil:
		mrb.DataSetInterface(v, t)
	}
}

func timeValueClass(mrb *rt.MrbState, cls rt.RClass, self rt.Value, t time.Time) rt.Value {
	switch mrb.Data(self).(type) {
	case time.Time:
		return mrb.DataWrapInterface(cls, t).Value()
	case *time.Time:
		return mrb.DataWrapInterface(cls, &t).Value()
	}

	return mrb.DataWrapInterface(cls, t).Value()
}

func timeValue(mrb *rt.MrbState, self rt.Value, t time.Time) rt.Value {
	var cls rt.RClass
	if self.Type() == rt.MrbTTClass {
		cls = mrb.ClassPtr(self)
		return mrb.DataWrapInterface(cls, t).Value()
	}
	cls = mrb.ClassGet("Time")
	return timeValueClass(mrb, cls, self, t)
}

func timeEq(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	t2, err := getTimeCheck(mrb, mrb.GetArgsFirst())
	if err != nil {
		return mrb.Raisef(mrb.EArgumentError(), "invalid argument %v", t2)
	}

	return rt.Bool(!t2.IsZero() && t.Equal(t2)).Value()
}

func timeCmp(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	t := getTime(mrb, self)
	v := mrb.GetArgsFirst()
	if v.IsNil() || t.IsZero() {
		return v
	}
	t2, err := getTimeCheck(mrb, v)
	if err != nil || t2.IsZero() {
		return nil
	}

	if t.UnixNano() > t2.UnixNano() {
		return rt.Integer(1)
	} else if t.UnixNano() < t2.UnixNano() {
		return rt.Integer(-1)
	}

	return rt.Integer(0)
}

func timePlus(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	v := mrb.GetArgsFirst()

	if v.IsNil() {
		return mrb.Raise(mrb.ETypeError(), "can't convert nil into an exact number")
	} else if v.IsInteger() {
		return timeValue(mrb, self, t.Add(time.Duration(v.Int())*time.Second))
	} else if v.IsFloat() {
		f := v.Float64()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return mrb.Raise(mrb.EFloatDomainError(), "value out of range")
		}

		return timeValue(mrb, self, t.Add(floatDuration(f)))
	}

	switch t2 := mrb.Data(v).(type) {
	case *time.Time:
		ret := time.Unix(t.Unix()+t2.Unix(), t.UnixNano()+t2.UnixNano())
		return timeValue(mrb, self, ret)
	case time.Time:
		ret := time.Unix(t.Unix()+t2.Unix(), t.UnixNano()+t2.UnixNano())
		return timeValue(mrb, self, ret)
	case time.Duration:
		return timeValue(mrb, self, t.Add(t2))
	case *time.Duration:
		return timeValue(mrb, self, t.Add(*t2))
	}

	return mrb.Raisef(mrb.EArgumentError(), "invalid argument %v", mrb.Data(v))
}

func timeMinus(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	v := mrb.GetArgsFirst()

	if v.IsNil() {
		return mrb.Raise(mrb.ETypeError(), "can't convert nil into an exact number")
	} else if v.IsInteger() {
		return timeValue(mrb, self, t.Add(time.Duration(-v.Int())*time.Second))
	} else if v.IsFloat() {
		f := v.Float64()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return mrb.Raise(mrb.EFloatDomainError(), "value out of range")
		}

		return timeValue(mrb, self, t.Add(floatDuration(-f)))
	}

	switch t2 := mrb.Data(v).(type) {
	case *time.Time:
		return mrb.FloatValue(t.Sub(*t2).Seconds())
	case time.Time:
		return mrb.FloatValue(t.Sub(t2).Seconds())
	case time.Duration:
		return timeValue(mrb, self, t.Add(-t2))
	case *time.Duration:
		return timeValue(mrb, self, t.Add(-*t2))
	}

	return mrb.Raisef(mrb.EArgumentError(), "invalid argument %v", mrb.Data(v))
}

func timeInspect(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	t := getTime(mrb, self)

	if t.Location() == time.Local {
		return mrb.StrNew(t.Format("2006-01-02 15:04:05 -0700"))
	}
	return mrb.StrNew(t.Format("2006-01-02 15:04:05 MST"))
}

func timeToS(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return timeInspect(mrb, self)
}

// timeInspectSubsec is Time#inspect: to_s with the fraction of a second,
// when there is one, as MRI ("2026-12-07 14:07:51.191234 UTC")
func timeInspectSubsec(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	t := getTime(mrb, self)
	ns := t.Nanosecond()
	if ns == 0 {
		return timeInspect(mrb, self)
	}
	frac := strings.TrimRight(fmt.Sprintf("%09d", ns), "0")
	zone := "MST"
	if t.Location() == time.Local {
		zone = "-0700"
	}
	return mrb.StrNew(t.Format("2006-01-02 15:04:05") + "." + frac + " " + t.Format(zone))
}

func timeAsctime(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return mrb.StrNew(t.Format("Mon Jan _2 15:04:05 2006"))
}

func timeDay(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.MrbFixnumValue(t.Day())
}

func localOrOffset(mrb *rt.MrbState, t time.Time) time.Time {
	a := mrb.GetArgs()
	if a.Len() == 0 || a.Item(0).IsNil() {
		return t.Local()
	}
	arg := a.Item(0)
	if arg.IsInteger() {
		off := rt.MrbFixnum(arg)
		return t.In(time.FixedZone("", off))
	}
	return t.Local()
}

func timeGetlocal(mrb *rt.MrbState, self rt.Value) rt.Value {
	return timeValueClass(mrb, mrb.ClassReal(mrb.ClassOf(self)), self, localOrOffset(mrb, getTime(mrb, self)))
}

func timeGetutc(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return timeValueClass(mrb, mrb.ClassReal(mrb.ClassOf(self)), self, t.UTC())
}

func timeHour(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Integer(t.Hour())
}

func timeLocaltime(mrb *rt.MrbState, self rt.Value) rt.Value {
	setTime(mrb, self, localOrOffset(mrb, getTime(mrb, self)))
	return self
}

func timeMin(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Integer(t.Minute())
}

func timeMon(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Integer(int(t.Month()))
}

func timeSec(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Integer(t.Second())
}

func timeToI(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Int64(t.Unix())
}

// seconds plus the fraction, as MRI's to_f (and without UnixNano, which
// overflows after 2262)
func timeToF(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return mrb.FloatValue(float64(t.Unix()) + float64(t.Nanosecond())/1e9)
}

func timeUsec(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Int64(int64(t.Nanosecond() / 1000))
}

func timeNsec(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Int64(int64(t.Nanosecond()))
}

func timeUtc(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	setTime(mrb, self, t.UTC())
	return self
}

func timeIsUtc(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Bool(t.Location() == time.UTC)
}

func timeWday(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Integer(int(t.Weekday()))
}

func timeYday(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Integer(t.YearDay())
}

func timeYear(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Integer(t.Year())
}

func timeIsSunday(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Bool(t.Weekday() == time.Sunday)
}

func timeIsMonday(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Bool(t.Weekday() == time.Monday)
}

func timeIsTuesday(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Bool(t.Weekday() == time.Tuesday)
}

func timeIsWednesday(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Bool(t.Weekday() == time.Wednesday)
}

func timeIsThursday(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Bool(t.Weekday() == time.Thursday)
}

func timeIsFriday(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Bool(t.Weekday() == time.Friday)
}

func timeIsSaturday(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Bool(t.Weekday() == time.Saturday)
}

func timeZone(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	zone, _ := t.Zone()
	if zone == "" && rt.Pure { // a fixed offset has no name
		return mrb.NilValue()
	}
	return mrb.StrNew(zone)
}

// isTimeDST returns true if time t occurs within daylight saving time
// for its time zone. (via https://stackoverflow.com/a/53052382)
func isDST(t time.Time) bool {
	// If the most recent (within the last year) clock change
	// was forward then assume the change was from std to dst.
	hh, mm, _ := t.UTC().Clock()
	tClock := hh*60 + mm
	for m := -1; m > -12; m-- {
		// assume dst lasts for least one month
		hh, mm, _ := t.AddDate(0, m, 0).UTC().Clock()
		clock := hh*60 + mm
		if clock != tClock {
			if clock > tClock {
				// std to dst
				return true
			}
			// dst to std
			return false
		}
	}
	// assume no dst
	return false
}

func timeIsDst(mrb *rt.MrbState, self rt.Value) rt.Value {
	t := getTime(mrb, self)
	return rt.Bool(isDST(t))
}

func timeToA(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	t := getTime(mrb, self)
	zone, _ := t.Zone()

	return mrb.AryNewFromValues(
		rt.Integer(t.Second()),
		rt.Integer(t.Minute()),
		rt.Integer(t.Hour()),
		rt.Integer(t.Day()),
		rt.Integer(int(t.Month())),
		rt.Integer(t.Year()),
		rt.Integer(int(t.Weekday())),
		rt.Integer(t.YearDay()),
		rt.Bool(isDST(t)),
		mrb.StrNew(zone),
	)
}
