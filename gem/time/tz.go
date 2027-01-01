package time

import (
	"math/big"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/oruby/oruby/rt"
)

var (
	tzMu    sync.Mutex
	tzCache = map[string]*time.Location{}
)

// localLocation is the zone of ENV["TZ"] now: MRI rereads TZ on each
// conversion, Go's time.Local is fixed when the process starts
func localLocation() *time.Location {
	tz, ok := os.LookupEnv("TZ")
	if !ok {
		return time.Local
	}
	tzMu.Lock()
	defer tzMu.Unlock()
	if l, ok := tzCache[tz]; ok {
		return l
	}
	l, err := time.LoadLocation(tz)
	if err != nil {
		l = posixZone(tz)
	}
	if l == nil || tz == "" {
		l = time.UTC
	}
	tzCache[tz] = l
	return l
}

// posixZone reads a POSIX TZ value of the plain form NAME[+-]hh[:mm[:ss]]
// (no daylight saving rule), which the zoneinfo files Go loads do not
// cover: "AST-3" is UTC+3, the sign being backwards
func posixZone(tz string) *time.Location {
	i := 0
	for i < len(tz) && (tz[i] >= 'A' && tz[i] <= 'Z' || tz[i] >= 'a' && tz[i] <= 'z') {
		i++
	}
	name, rest := tz[:i], tz[i:]
	if len(name) < 3 || rest == "" {
		return nil
	}
	sign := 1
	switch rest[0] {
	case '+':
		rest = rest[1:]
	case '-':
		sign, rest = -1, rest[1:]
	}
	parts := strings.Split(rest, ":")
	if len(parts) > 3 {
		return nil
	}
	secs := 0
	for k, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil
		}
		secs += n * []int{3600, 60, 1}[k]
	}
	return time.FixedZone(name, -sign*secs)
}

// zone for mode 0: UTC, 1: local, 2: fixed offset off
func zoneFor(mode, off int) *time.Location {
	switch mode {
	case 0:
		return time.UTC
	case 2:
		return time.FixedZone("", off)
	}
	return localLocation()
}

// civilFixnums reads n civil fields (year, mon, day, hour, min, sec, usec)
// from a, starting at from: Fixnums, or nil after the year for the default.
// It is false when one is anything else or out of MRI's ranges.
func civilFixnums(a rt.RArgs, from, n, mode int) (time.Time, bool) {
	f := [7]int64{0, 1, 1, 0, 0, 0, 0}
	for i := 0; i < n && from+i < a.Len(); i++ {
		v := a.Item(from + i)
		switch {
		case v.Type() == rt.MrbTTFixnum:
			f[i] = v.Int64()
		case i > 0 && v.IsNil():
		default:
			return time.Time{}, false
		}
	}
	y, mon, d, h, mi, s, us := f[0], f[1], f[2], f[3], f[4], f[5], f[6]
	if y < -1_000_000_000 || y > 1_000_000_000 || mon < 1 || mon > 12 || d < 1 || d > 31 ||
		h < 0 || h > 24 || mi < 0 || mi > 59 || s < 0 || s > 60 || (h == 24 && (mi != 0 || s != 0)) ||
		us < 0 || us >= 1_000_000 {
		return time.Time{}, false
	}
	loc := time.UTC
	if mode == 1 {
		loc = localLocation()
	}
	return time.Date(int(y), time.Month(mon), int(d), int(h), int(mi), int(s), int(us)*1000, loc), true
}

// digits2 is the number in s[i:i+2], -1 when those are not two digits.
func digits2(s string, i int) int {
	if i+2 > len(s) || s[i] < '0' || s[i] > '9' || s[i+1] < '0' || s[i+1] > '9' {
		return -1
	}
	return int(s[i]-'0')*10 + int(s[i+1]-'0')
}

// parseZone is the location of a zone written "UTC", "Z" or "+HH:MM"; false
// for the other forms, and for "-00:00" (UTC in MRI).
func parseZone(z string) (*time.Location, bool) {
	if z == "UTC" || z == "Z" {
		return time.UTC, true
	}
	if len(z) != 6 || z[0] != '+' && z[0] != '-' || z[3] != ':' || z == "-00:00" {
		return nil, false
	}
	h, m := digits2(z, 1), digits2(z, 4)
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return nil, false
	}
	off := h*3600 + m*60
	if z[0] == '-' {
		off = -off
	}
	return time.FixedZone("", off), true
}

// parseCivil reads "YYYY-MM-DD HH:MM:SS[.frac][ zone]" (or with a T), a
// fraction of up to 9 digits, in the zone it names, else in zone when given,
// else in the local one. It is false for anything else, which MRI may take
// (a longer year or fraction) or refuse with its own message.
func parseCivil(s, zone string, given bool) (time.Time, bool) {
	if len(s) < 19 || s[4] != '-' || s[7] != '-' || s[10] != ' ' && s[10] != 'T' || s[13] != ':' || s[16] != ':' {
		return time.Time{}, false
	}
	y1, y2, mon, d := digits2(s, 0), digits2(s, 2), digits2(s, 5), digits2(s, 8)
	h, mi, sec := digits2(s, 11), digits2(s, 14), digits2(s, 17)
	if y1 < 0 || y2 < 0 || mon < 1 || mon > 12 || d < 1 || d > 31 || h < 0 || h > 24 || mi < 0 || mi > 59 ||
		sec < 0 || sec > 60 || h == 24 && (mi != 0 || sec != 0) {
		return time.Time{}, false
	}
	rest, ns := s[19:], 0
	if rest != "" && rest[0] == '.' {
		n := 1
		for ; n < len(rest) && rest[n] >= '0' && rest[n] <= '9'; n++ {
			if n > 9 {
				return time.Time{}, false
			}
			ns = ns*10 + int(rest[n]-'0')
		}
		if n == 1 {
			return time.Time{}, false
		}
		for i := n; i < 10; i++ {
			ns *= 10
		}
		rest = rest[n:]
	}
	if z := strings.TrimLeft(rest, " "); z != "" {
		zone, given = z, true
	} else if rest != "" {
		return time.Time{}, false
	}
	loc := (*time.Location)(nil)
	if given {
		ok := false
		if loc, ok = parseZone(zone); !ok {
			return time.Time{}, false
		}
	} else {
		loc = localLocation()
	}
	return time.Date(y1*100+y2, time.Month(mon), d, h, mi, sec, ns, loc), true
}

// timeKind returns 0 for UTC, 1 for local and 2 for a fixed offset
func timeKind(t time.Time) int {
	switch l := t.Location(); {
	case l == time.UTC:
		return 0
	case l.String() == "":
		return 2
	}
	return 1
}

func initTZ(mrb *rt.MrbState, t rt.RClass) {
	// Time.__make(sec, nsec, mode, off): the instant in a zone
	t.DefineClassMethodV("__make", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		a := mrb.GetArgs()
		tm := time.Unix(a.Item(0).Int64(), a.Item(1).Int64()).In(zoneFor(rt.MrbFixnum(a.Item(2)), rt.MrbFixnum(a.Item(3))))
		return mrb.DataWrapInterface(mrb.ClassGet("Time"), tm).Value()
	}, mrb.ArgsReq(4))
	// Fast paths for 26_time.rb, on the Go value alone: a timezone object,
	// a Rational offset or a sub-nanosecond fraction (ivars) is its own.

	// time.__sec_i, __ns, __kind: whole seconds, nanoseconds, zone kind
	t.DefineMethodV("__sec_i", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		return rt.Int64(getTime(mrb, self).Unix())
	}, mrb.ArgsNone())
	t.DefineMethodV("__ns", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		return rt.Int64(int64(getTime(mrb, self).Nanosecond()))
	}, mrb.ArgsNone())
	t.DefineMethodV("__kind", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		return rt.MrbFixnumValue(timeKind(getTime(mrb, self)))
	}, mrb.ArgsNone())
	// time.__add_i(n): a Time n (a Fixnum) seconds later in self's zone, or
	// nil for a huge n
	t.DefineMethodV("__add_i", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		v := mrb.GetArgsFirst()
		if v.Type() != rt.MrbTTFixnum {
			return mrb.NilValue()
		}
		n := v.Int64()
		if n <= -(1<<53) || n >= 1<<53 {
			return mrb.NilValue()
		}
		tm := getTime(mrb, self)
		return mrb.DataWrapInterface(mrb.ClassGet("Time"), time.Unix(tm.Unix()+n, int64(tm.Nanosecond())).In(tm.Location())).Value()
	}, mrb.ArgsReq(1))
	// time.__diff(other): self - other in seconds, the exact difference
	// rounded once (MRI's)
	t.DefineMethodV("__diff", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		a := getTime(mrb, self)
		b, err := getTimeCheck(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.NilValue()
		}
		ds, dn := a.Unix()-b.Unix(), int64(a.Nanosecond()-b.Nanosecond())
		if ds > -(1<<33) && ds < 1<<33 {
			d := ds*1_000_000_000 + dn
			if d > -(1<<53) && d < 1<<53 {
				return mrb.FloatValue(float64(d) / 1e9) // exact operands: one rounding
			}
			f, _ := new(big.Rat).SetFrac64(d, 1_000_000_000).Float64()
			return mrb.FloatValue(f)
		}
		num := new(big.Int).Sub(big.NewInt(a.Unix()), big.NewInt(b.Unix()))
		num.Mul(num, big.NewInt(1_000_000_000)).Add(num, big.NewInt(dn))
		f, _ := new(big.Rat).SetFrac(num, big.NewInt(1_000_000_000)).Float64()
		return mrb.FloatValue(f)
	}, mrb.ArgsReq(1))
	// time.__cmp(other): -1, 0 or 1 by seconds and nanoseconds
	t.DefineMethodV("__cmp", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		a := getTime(mrb, self)
		b, err := getTimeCheck(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.NilValue()
		}
		as, bs := a.Unix(), b.Unix()
		an, bn := a.Nanosecond(), b.Nanosecond()
		switch {
		case as < bs || (as == bs && an < bn):
			return rt.MrbFixnumValue(-1)
		case as > bs || an > bn:
			return rt.MrbFixnumValue(1)
		}
		return rt.MrbFixnumValue(0)
	}, mrb.ArgsReq(1))
	// time.__hash: of seconds and nanoseconds (eql? Times have both equal)
	t.DefineMethodV("__hash", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		tm := getTime(mrb, self)
		h := uint64(tm.Unix())*0x9E3779B97F4A7C15 ^ uint64(tm.Nanosecond())*0xC2B2AE3D27D4EB4F
		return rt.Int64(int64(h >> 2))
	}, mrb.ArgsNone())
	// time.__getutc: a new Time of self's instant in UTC
	t.DefineMethodV("__getutc", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		return mrb.DataWrapInterface(mrb.ClassGet("Time"), getTime(mrb, self).UTC()).Value()
	}, mrb.ArgsNone())
	// time.__utc!: self in UTC
	t.DefineMethodV("__utc!", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		setTime(mrb, self, getTime(mrb, self).UTC())
		return self
	}, mrb.ArgsNone())
	// Time.__at_i(sec): Time.at(a Fixnum) in the local zone
	t.DefineClassMethodV("__at_i", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		v := mrb.GetArgsFirst()
		if v.Type() != rt.MrbTTFixnum {
			return mrb.NilValue()
		}
		return mrb.DataWrapInterface(mrb.ClassGet("Time"), time.Unix(v.Int64(), 0).In(localLocation())).Value()
	}, mrb.ArgsReq(1))
	// Time.__civil_i(mode, y[, mon, d, h, mi, s, usec]): Time.utc (mode 0)
	// or Time.local (1) of Fixnum (or nil) fields; nil for anything else,
	// out of range ones too, which 26_time.rb converts or raises on
	t.DefineClassMethodV("__civil_i", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		a := mrb.GetArgs()
		if a.Len() < 2 || a.Len() > 8 {
			return mrb.NilValue()
		}
		tm, ok := civilFixnums(a, 1, 7, rt.MrbFixnum(a.Item(0)))
		if !ok {
			return mrb.NilValue()
		}
		return mrb.DataWrapInterface(mrb.ClassGet("Time"), tm).Value()
	}, mrb.ArgsAny())
	// time.__civil_set(y[, mon, d, h, mi, s]): Time.new's local fields in
	// self, as __civil_i; nil when not all Fixnums in range
	t.DefineMethodV("__civil_set", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		a := mrb.GetArgs()
		if a.Len() < 1 || a.Len() > 6 {
			return mrb.NilValue()
		}
		tm, ok := civilFixnums(a, 0, 6, 1)
		if !ok {
			return mrb.NilValue()
		}
		setTime(mrb, self, tm)
		return self
	}, mrb.ArgsAny())

	// time.__parse_set(str, zone): Time.new("2000-12-31 23:59:59.5 +09:00",
	// in: zone) in self; nil for what parseCivil leaves to 26_time.rb
	t.DefineMethodV("__parse_set", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		a := mrb.GetArgs()
		zone, given := "", !a.Item(1).IsNil()
		if given {
			zone = a.Item(1).String()
		}
		tm, ok := parseCivil(a.Item(0).String(), zone, given)
		if !ok {
			return mrb.NilValue()
		}
		setTime(mrb, self, tm)
		return self
	}, mrb.ArgsReq(2))

	// Time.__now: Time.now in the local zone, as __make(sec, nsec, 1, 0)
	// builds it (Round(0) drops the monotonic reading __make's times lack)
	t.DefineClassMethodV("__now", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		return mrb.DataWrapInterface(mrb.ClassGet("Time"), time.Now().Round(0).In(localLocation())).Value()
	}, mrb.ArgsNone())
	// time.__fmt(kind, digits): to_s (0), inspect (1) or xmlschema(digits)
	// (2), US-ASCII, for a year in 0..9999 and a whole-minute offset; nil
	// for the others, which 26_time.rb formats (as it does a timezone
	// object's or a Rational offset's Time)
	t.DefineMethodV("__fmt", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		a := mrb.GetArgs()
		kind, digits := a.Item(0).Int(), a.Item(1).Int()
		tm := getTime(mrb, self)
		_, off := tm.Zone()
		if y := tm.Year(); y < 0 || y > 9999 || off%60 != 0 || digits < 0 || digits > 9 {
			return mrb.NilValue()
		}
		b := make([]byte, 0, 48)
		if kind == 2 {
			b = tm.AppendFormat(b, "2006-01-02T15:04:05")
		} else {
			b = tm.AppendFormat(b, "2006-01-02 15:04:05")
		}
		ns := tm.Nanosecond()
		frac := strconv.AppendInt(make([]byte, 0, 10), int64(ns)+1e9, 10)[1:] // 9 digits
		switch {
		case kind == 1 && ns != 0:
			n := len(frac)
			for frac[n-1] == '0' {
				n--
			}
			b = append(append(b, '.'), frac[:n]...)
		case kind == 2 && digits > 0:
			b = append(append(b, '.'), frac[:digits]...)
		}
		switch {
		case timeKind(tm) == 0 && kind == 2:
			b = append(b, 'Z')
		case timeKind(tm) == 0:
			b = append(b, " UTC"...)
		default:
			if kind != 2 {
				b = append(b, ' ')
			}
			sign := byte('+')
			if off < 0 {
				sign, off = '-', -off
			}
			h, m := off/3600, off/60%60
			b = append(b, sign, byte('0'+h/10), byte('0'+h%10))
			if kind == 2 {
				b = append(b, ':')
			}
			b = append(b, byte('0'+m/10), byte('0'+m%10))
		}
		return mrb.StrNewUSASCII(string(b))
	}, mrb.ArgsReq(2))
	// Time.__civil(y, mon, d, h, mi, s, nsec, mode, off[, isdst]): wall time in a zone
	t.DefineClassMethodV("__civil", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		a := mrb.GetArgs()
		y, mon, d := rt.MrbFixnum(a.Item(0)), time.Month(rt.MrbFixnum(a.Item(1))), rt.MrbFixnum(a.Item(2))
		h, mi, s, nsec := rt.MrbFixnum(a.Item(3)), rt.MrbFixnum(a.Item(4)), rt.MrbFixnum(a.Item(5)), rt.MrbFixnum(a.Item(6))
		mode, off := rt.MrbFixnum(a.Item(7)), rt.MrbFixnum(a.Item(8))
		loc := zoneFor(mode, off)
		tm := time.Date(y, mon, d, h, mi, s, nsec, loc)
		if a.Len() >= 10 && !a.Item(9).IsNil() && mode == 1 {
			wantDST := a.Item(9).Bool()
			if tm.IsDST() != wantDST {
				shift := time.Hour
				if wantDST {
					shift = -time.Hour
				}
				alt := tm.Add(shift)
				if alt.Year() == y && alt.Month() == mon && alt.Day() == d && alt.Hour() == h && alt.Minute() == mi && alt.IsDST() == wantDST {
					tm = alt
				}
			}
		}
		return mrb.DataWrapInterface(mrb.ClassGet("Time"), tm).Value()
	}, mrb.ArgsArg(9, 1))
	// time.__parts => [sec, nsec, kind, utc_offset, zone abbreviation]
	t.DefineMethod("__parts", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		tm := getTime(mrb, self)
		name, off := tm.Zone()
		ary := mrb.AryNew()
		mrb.AryPush(ary, rt.Int64(tm.Unix()))
		mrb.AryPush(ary, rt.MrbFixnumValue(tm.Nanosecond()))
		mrb.AryPush(ary, rt.MrbFixnumValue(timeKind(tm)))
		mrb.AryPush(ary, rt.MrbFixnumValue(off))
		mrb.AryPush(ary, mrb.StrNew(name))
		return ary
	}, mrb.ArgsNone())
	// time.__at(sec, nsec): a Time at that instant in self's own zone
	t.DefineMethodV("__at", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		a := mrb.GetArgs()
		loc := getTime(mrb, self).Location()
		return mrb.DataWrapInterface(mrb.ClassGet("Time"), time.Unix(a.Item(0).Int64(), a.Item(1).Int64()).In(loc)).Value()
	}, mrb.ArgsReq(2))
	// time.__set(other): replace self's instant and zone
	t.DefineMethodV("__set", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		setTime(mrb, self, getTime(mrb, mrb.GetArgsFirst()))
		return self
	}, mrb.ArgsReq(1))
}
