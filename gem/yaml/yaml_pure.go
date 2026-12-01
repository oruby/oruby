//go:build oruby_pure

package yaml

import (
	"strconv"
	"strings"
	"time"

	"github.com/oruby/oruby/pure"
)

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
		s := strings.TrimSpace(mrb.GetArgsFirst().String())
		if !strings.ContainsAny(s, " tT") {
			if _, err := mrb.Require("date"); err == nil {
				parts := strings.Split(s, "-")
				if len(parts) == 3 {
					y, _ := strconv.Atoi(parts[0])
					mo, _ := strconv.Atoi(parts[1])
					d, _ := strconv.Atoi(parts[2])
					if dateCls := mrb.ClassGet("Date"); !dateCls.IsNil() {
						if dv, err := mrb.Funcall(dateCls.Value(), "new", pure.IntValue(int64(y)), pure.IntValue(int64(mo)), pure.IntValue(int64(d))); err == nil {
							return dv
						}
					}
				}
			}
		}
		for _, layout := range []string{
			time.RFC3339Nano,
			time.RFC3339,
			"2006-01-02 15:04:05.999999999 Z07:00",
			"2006-01-02 15:04:05 Z07:00",
			"2006-01-02 15:04:05.999999999",
			"2006-01-02 15:04:05",
		} {
			if tm, err := time.Parse(layout, s); err == nil {
				if tCls := mrb.ClassGet("Time"); !tCls.IsNil() {
					return mrb.DataWrapInterface(tCls, tm).Value()
				}
			}
		}
		return mrb.StrNew(s)
	}, mrb.ArgsReq(1))

	return nil
}
