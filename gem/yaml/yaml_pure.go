//go:build oruby_pure

package yaml

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/oruby/oruby/pure"
)

var timestampRe = regexp.MustCompile(`^(-?\d{4})-(\d{1,2})-(\d{1,2})(?:[Tt]|\s+)(\d{1,2}):(\d\d):(\d\d)(?:\.(\d*))?\s*(Z|([-+])(\d{1,2}):?(\d\d)?)?$`)

func timestampDate(mrb *pure.MrbState, s string) pure.Value {
	if _, err := mrb.Require("date"); err != nil {
		return mrb.RaiseError(err)
	}
	parts := strings.Split(s, "-")
	if len(parts) != 3 {
		return mrb.Raise(mrb.EArgumentError(), "invalid date")
	}
	cls := mrb.ClassGet("Date")
	args := make([]any, 0, 4)
	for _, p := range parts {
		n, _ := strconv.Atoi(p)
		args = append(args, n)
	}
	if gregorian, err := mrb.ConstGet(cls, mrb.Intern("GREGORIAN")); err == nil {
		args = append(args, gregorian)
	}
	return mrb.Call(cls, "new", args...)
}

func initPsychRuby(mrb *pure.MrbState, psych *pure.RClass) error {
	pv := psych.Value()
	mrb.SetIV(pv, "@load_tags", mrb.HashNew())
	mrb.SetIV(pv, "@dump_tags", mrb.HashNew())
	mrb.SetIV(pv, "@domain_types", mrb.HashNew())

	for _, iv := range []string{"load_tags", "dump_tags", "domain_types"} {
		ivar := "@" + iv
		psych.DefineClassMethod(iv, func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return mrb.GetIV(self, ivar)
		}, mrb.ArgsNone())
		psych.DefineClassMethod(iv+"=", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v := mrb.GetArgsFirst()
			_ = mrb.SetIV(self, ivar, v)
			return v
		}, mrb.ArgsReq(1))
	}

	psych.DefineClassMethod("libyaml_version", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		return mrb.AryNewFromValues(pure.IntValue(0), pure.IntValue(2), pure.IntValue(5))
	}, mrb.ArgsNone())

	psych.DefineClassMethod("add_builtin_type", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		tag := mrb.GetArgsFirst().String()
		blk := mrb.GetArgsBlock()
		key := "yaml.org,2002:" + tag
		dt := mrb.GetIV(self, "@domain_types")
		val := mrb.AryNewFromValues(mrb.StrNew(key), blk)
		mrb.HashSet(dt, mrb.StrNew(key), val)
		return val
	}, mrb.ArgsReq(1)|mrb.ArgsBlock())

	psych.DefineClassMethod("add_domain_type", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		dom, tag := mrb.GetArgs2()
		blk := mrb.GetArgsBlock()
		key := dom.String() + ":" + tag.String()
		dt := mrb.GetIV(self, "@domain_types")
		val := mrb.AryNewFromValues(mrb.StrNew(key), blk)
		mrb.HashSet(dt, mrb.StrNew(key), val)
		return val
	}, mrb.ArgsReq(2)|mrb.ArgsBlock())

	psych.DefineClassMethod("remove_type", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		dt := mrb.GetIV(self, "@domain_types")
		return mrb.HashDeleteKey(dt, mrb.GetArgsFirst())
	}, mrb.ArgsReq(1))

	psych.DefineClassMethod("__oruby_timestamp", func(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
		s := mrb.GetArgsFirst().String()
		if !strings.ContainsAny(s, " \t\r\v\fTt") {
			return timestampDate(mrb, s)
		}
		m := timestampRe.FindStringSubmatch(s)
		if m == nil {
			return mrb.Raise(mrb.EArgumentError(), "invalid timestamp: "+s)
		}
		n := func(i int) int { v, _ := strconv.Atoi(m[i]); return v }
		nsec, _ := strconv.Atoi((m[7] + "000000000")[:9])
		month, day, hour, min, sec := n(2), n(3), n(4), n(5), n(6)
		if month < 1 || month > 12 || day < 1 || day > 31 || hour > 24 || min > 59 || sec > 60 ||
			hour == 24 && (min > 0 || sec > 0) {
			return mrb.Raise(mrb.EArgumentError(), "argument out of range")
		}
		loc := time.UTC
		if zone := m[8]; zone != "" && zone != "Z" {
			h, _ := strconv.Atoi(m[10])
			mi, _ := strconv.Atoi(m[11])
			off := h*3600 + mi*60
			if m[9] == "-" {
				off = -off
			}
			loc = time.FixedZone("", off)
		}
		tm := time.Date(n(1), time.Month(month), day, hour, min, sec, nsec, loc)
		if m[8] == "" { // UTC, shown in the local zone
			tm = tm.Local()
		}
		return mrb.DataWrapInterface(mrb.ClassGet("Time"), tm).Value()
	}, mrb.ArgsReq(1))

	return nil
}
