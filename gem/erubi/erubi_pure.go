//go:build oruby_pure

package erubi

import (
	"github.com/oruby/oruby/pure"
	"github.com/oruby/oruby/rt"
)

func init() {
	pure.MarkFallbackGem("erubi")
}

func initEngine(mrb *rt.MrbState, engine rt.RClass) {
	rt.MrbSetInstanceTT(engine, rt.MrbTTCData)
	engine.DefineMethod("initialize", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		a := mrb.GetArgs()
		if a.Len() < 1 || !a.Item(0).IsString() {
			return mrb.Raise(mrb.ETypeError(), "input must be a String")
		}
		var opts map[string]interface{}
		if a.Len() >= 2 && a.Item(1).IsHash() {
			opts = make(map[string]interface{})
			for _, kv := range rt.RHashEntries(a.Item(1)) {
				var k string
				if kv[0].IsSymbol() {
					k = mrb.SymString(rt.MrbSymbol(kv[0]))
				} else {
					k = kv[0].String()
				}
				switch kv[1].Type() {
				case rt.MrbTTTrue:
					opts[k] = true
				case rt.MrbTTFalse:
					opts[k] = false
				case rt.MrbTTString:
					opts[k] = kv[1].String()
				case rt.MrbTTInteger:
					opts[k] = int(kv[1].Int())
				}
			}
		}
		eng, err := NewInit(a.Item(0).String(), opts)
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.DataSetInterface(self, eng)
		return self
	}, mrb.ArgsArg(1, 1))
	engine.DefineMethod("src", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		eng, ok := mrb.Data(self).(*Engine)
		if !ok || eng == nil {
			return mrb.NilValue()
		}
		return mrb.StrNew(eng.Src())
	}, mrb.ArgsNone())
}
