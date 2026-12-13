package time

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"time"

	"github.com/oruby/oruby/rt"
)

// exactSeconds splits a seconds value that is neither an Integer nor a
// Float (a Rational, or another Numeric) into whole seconds and
// nanoseconds, exactly by #to_r and truncated as MRI does
func exactSeconds(mrb *rt.MrbState, v rt.Value) (int, int64, error) {
	r, err := rt.Funcall(mrb, v, "to_r")
	if err != nil {
		return 0, 0, err
	}
	num, err := rt.Funcall(mrb, r, "numerator")
	if err != nil {
		return 0, 0, err
	}
	den, err := rt.Funcall(mrb, r, "denominator")
	if err != nil {
		return 0, 0, err
	}
	if num.Type() == rt.MrbTTFixnum && den.Type() == rt.MrbTTFixnum && den.Int64() > 0 {
		n, d := num.Int64(), den.Int64()
		s, rem := n/d, n%d
		if rem < 0 {
			s, rem = s-1, rem+d
		}
		ns := new(big.Int).Mul(big.NewInt(rem), big.NewInt(1_000_000_000))
		ns.Quo(ns, big.NewInt(d))
		return int(s), ns.Int64(), nil
	}
	fl, err := mrb.Float(v)
	if err != nil {
		return 0, 0, err
	}
	f := fl.Float64()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, 0, rt.EFloatDomainError("value out of range")
	}
	sec, ns := floatSecNsec(f)
	return int(sec), ns, nil
}

// floatSecNsec splits Float seconds f into whole seconds and nanoseconds,
// flooring f's exact value as MRI keeps it (Time.at(1.042).nsec is 42000000,
// t - 0.042 has nsec 957999999).
func floatSecNsec(f float64) (int64, int64) {
	exact := new(big.Float).SetPrec(256).SetFloat64(f)
	whole, _ := exact.Int(nil) // toward zero
	if exact.Sign() < 0 && new(big.Float).SetInt(whole).Cmp(exact) != 0 {
		whole.Sub(whole, big.NewInt(1))
	}
	frac := new(big.Float).SetPrec(256).Sub(exact, new(big.Float).SetPrec(256).SetInt(whole))
	frac.Mul(frac, big.NewFloat(1e9))
	ns, _ := frac.Int64() // 0 <= frac < 1e9: toward zero floors
	return whole.Int64(), ns
}

// floatDuration is Float seconds f as a Duration, floored to nanoseconds.
func floatDuration(f float64) time.Duration {
	sec, ns := floatSecNsec(f)
	return time.Duration(sec)*time.Second + time.Duration(ns)
}

// zoneLocation is the zone of Time.new's zone argument or in: keyword: an
// offset in seconds or a String zoneString reads
func zoneLocation(mrb *rt.MrbState, z rt.Value) (*time.Location, error) {
	if z.Type() == rt.MrbTTFixnum {
		off := z.Int64()
		if off <= -86400 || off >= 86400 {
			return nil, rt.EArgumentError("utc_offset out of range")
		}
		return time.FixedZone("", int(off)), nil
	}
	if z.IsString() {
		return zoneString(z.String())
	}
	desc := "object"
	if v, err := rt.Funcall(mrb, z, "inspect"); err == nil && v.IsString() {
		desc = v.String()
	}
	return nil, rt.EArgumentError(`"+HH:MM", "-HH:MM", "UTC" or "A".."I","K".."Z" expected for utc_offset: %s`, desc)
}

// zoneString reads "UTC", "Z", "-00:00" (UTC), a military letter, or
// [+-]HH[[:]MM[[:]SS]] (a fixed offset), as MRI's utc_offset_arg
func zoneString(s string) (*time.Location, error) {
	bad := rt.EArgumentError(`"+HH:MM", "-HH:MM", "UTC" or "A".."I","K".."Z" expected for utc_offset: %s`, s)
	switch s {
	case "UTC", "Z", "-00:00":
		return time.UTC, nil
	}
	if len(s) == 1 {
		c := s[0]
		switch {
		case c >= 'A' && c <= 'I':
			return time.FixedZone("", int(c-'A'+1)*3600), nil
		case c >= 'K' && c <= 'M':
			return time.FixedZone("", int(c-'K'+10)*3600), nil
		case c >= 'N' && c <= 'Y':
			return time.FixedZone("", -int(c-'N'+1)*3600), nil
		}
		return nil, bad
	}
	if len(s) < 3 || (s[0] != '+' && s[0] != '-') {
		return nil, bad
	}
	sign := 1
	if s[0] == '-' {
		sign = -1
	}
	rest := s[1:]
	var parts []string
	switch len(rest) {
	case 2:
		parts = []string{rest}
	case 4:
		parts = []string{rest[:2], rest[2:]}
	case 5:
		if rest[2] != ':' {
			return nil, bad
		}
		parts = []string{rest[:2], rest[3:]}
	case 6:
		parts = []string{rest[:2], rest[2:4], rest[4:]}
	case 8:
		if rest[2] != ':' || rest[5] != ':' {
			return nil, bad
		}
		parts = []string{rest[:2], rest[3:5], rest[6:]}
	default:
		return nil, bad
	}
	limits := []int{24, 60, 60}
	secs := 0
	for i, p := range parts {
		if len(p) != 2 || p[0] < '0' || p[0] > '9' || p[1] < '0' || p[1] > '9' {
			return nil, bad
		}
		n := int(p[0]-'0')*10 + int(p[1]-'0')
		if n >= limits[i] {
			return nil, rt.EArgumentError("utc_offset out of range")
		}
		secs += n * []int{3600, 60, 1}[i]
	}
	return time.FixedZone("", sign*secs), nil
}

var timeNewRe = regexp.MustCompile(`\A(\d{4,})-(\d\d)-(\d\d)(?:[ T](\d\d):(\d\d):(\d\d)(?:\.(\d+))?)?(?: *(\S+))?\z`)

// parseTimeNew is Time.new(string): MRI's time_init_parse, where a zone in
// the string wins over loc (the in: keyword's, or the local zone)
func parseTimeNew(s string, loc *time.Location) (time.Time, error) {
	m := timeNewRe.FindStringSubmatch(s)
	if m == nil {
		return time.Time{}, rt.EArgumentError("can't parse: %s", strconv.Quote(s))
	}
	if m[4] == "" {
		return time.Time{}, rt.EArgumentError("no time information")
	}
	if m[8] != "" {
		l, err := zoneString(m[8])
		if err != nil {
			return time.Time{}, err
		}
		loc = l
	}
	f := make([]int, 6)
	for i := range f {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return time.Time{}, rt.EArgumentError("argument out of range")
		}
		f[i] = n
	}
	if f[1] < 1 || f[1] > 12 || f[2] < 1 || f[2] > 31 || f[3] > 24 || f[4] > 59 || f[5] > 60 ||
		(f[3] == 24 && (f[4] != 0 || f[5] != 0)) {
		return time.Time{}, rt.EArgumentError("argument out of range")
	}
	ns := 0
	if frac := m[7]; frac != "" {
		frac = (frac + "000000000")[:9]
		ns, _ = strconv.Atoi(frac)
	}
	return time.Date(f[0], time.Month(f[1]), f[2], f[3], f[4], f[5], ns, loc), nil
}
