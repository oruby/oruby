//go:build oruby_pure

package marshal

import rt "github.com/oruby/oruby/rt"

func loadedString(mrb *rt.MrbState, data []byte) rt.Value {
	return mrb.StrNewOwned(data)
}

func initMarshalRuby(mrb *rt.MrbState, mod rt.RClass) {
	loadFn := func(mrb *rt.MrbState, self rt.Value) rt.Value {
		args := mrb.GetArgs().Slice()
		if len(args) == 0 || len(args) > 3 {
			return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1..3)", len(args))
		}
		src := args[0]
		proc := rt.Nil
		freeze := false
		for i := 1; i < len(args); i++ {
			if args[i].Type() == rt.MrbTTHash {
				fv := mrb.HashGet(args[i], mrb.SymbolValue(mrb.Intern("freeze")))
				freeze = fv.Bool()
			} else if i == 1 {
				proc = args[i]
			}
		}
		return mrb.Call(self, "__oruby_load", src, proc, freeze)
	}
	mod.DefineClassMethodV("load", loadFn, mrb.ArgsAny())
	mod.DefineClassMethodV("restore", loadFn, mrb.ArgsAny())

	mod.DefineClassMethodV("__oruby_init_struct", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		args := mrb.GetArgs().Slice()
		if len(args) < 2 {
			return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
		}
		obj := args[0]
		values := rt.RArraySlice(args[1])
		_, _ = mrb.FuncallArgv(obj, mrb.Intern("initialize"), values, nil)
		return obj
	}, mrb.ArgsReq(2))

	mod.DefineClassMethodV("__oruby_new_regexp", func(mrb *rt.MrbState, self rt.Value) rt.Value {
		args := mrb.GetArgs().Slice()
		if len(args) < 3 {
			return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
		}
		klass, source, options := args[0], args[1], args[2]
		return mrb.Call(klass, "new", source, options)
	}, mrb.ArgsReq(3))
}
