package erubi

import (
	_ "embed"
	"regexp"
	"strings"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

//go:embed erb.rb
var erbRuby []byte

func init() {
	rt.LazyGem("erb", func(mrb *rt.MrbState) interface{} {
		erb := mrb.DefineClass("ERB", mrb.ObjectClass())
		erb.DefineClassMethod("version", erbVersion, mrb.ArgsNone())
		erb.DefineMethod("initialize", erbInit, mrb.ArgsArg(1, 3))
		erb.DefineMethod("src", erbSrc, mrb.ArgsNone())
		erb.DefineMethod("result", erbResult, mrb.ArgsOpt(1))
		erb.DefineMethod("run", erbRun, mrb.ArgsOpt(1))
		erb.DefineMethod("def_class", erbDefClass, mrb.ArgsOpt(2))
		erb.DefineMethod("def_method", erbDefMethod, mrb.ArgsArg(2, 1))
		erb.DefineMethod("def_module", erbDefModule, mrb.ArgsOpt(1))
		erb.DefineMethod("filename", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			return mrb.GetIV(self, "@filename")
		}, mrb.ArgsNone())
		erb.DefineMethod("filename=", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			v := mrb.GetArgsFirst()
			mrb.SetIV(self, "@filename", v)
			return v
		}, mrb.ArgsReq(1))
		erb.DefineMethod("lineno", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			return mrb.GetIV(self, "@lineno")
		}, mrb.ArgsNone())
		erb.DefineMethod("lineno=", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			v := mrb.GetArgsFirst()
			mrb.SetIV(self, "@lineno", v)
			return v
		}, mrb.ArgsReq(1))
		erb.DefineMethod("location=", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			pair := mrb.GetArgsFirst()
			if pair.IsArray() {
				mrb.SetIV(self, "@filename", mrb.AryEntry(pair, 0))
				mrb.SetIV(self, "@lineno", mrb.AryEntry(pair, 1))
			}
			return pair
		}, mrb.ArgsReq(1))
		//erubi.DefineMethod("location", erbLocation, mrb.Args);
		//erubi.DefineMethod("make_compiler", erbMakeCompiler, mrb.Args);
		//erubi.DefineMethod("result", erbResult, mrb.Args);
		//erubi.DefineMethod("result_with_hash", erbResultWithHash, mrb.Args);
		//erubi.DefineMethod("run", erbRun, mrb.Args);
		//erubi.DefineMethod("set_eoutvar", erbsetEoutvar, mrb.Args);
		escMod := mrb.DefineModuleUnder(erb, "Escape")
		escMod.DefineModuleFunction("html_escape", erbHTMLEscape, mrb.ArgsReq(1))
		escMod.DefineModuleFunction("__url_encode", erbURLEncode, mrb.ArgsReq(1))
		rb.LoadRuby(mrb, "erb.rb", erbRuby)
		return nil
	})
	rt.GemAlias("erb/escape", "erb")
	rt.GemAlias("erb/util", "erb")
}

func erbURLEncode(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	arg := mrb.GetArgsFirst()
	var s string
	if arg.IsString() {
		s = arg.String()
	} else {
		sv, err := rt.Funcall(mrb, arg, "to_s")
		if err != nil {
			return mrb.RaiseError(err)
		}
		s = sv.String()
	}
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(s) + 16)
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '.' || c == '_' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&0x0F])
		}
	}
	return mrb.StrNew(b.String())
}

func erbHTMLEscape(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	arg := mrb.GetArgsFirst()
	var s string
	if arg.IsString() {
		s = arg.String()
	} else {
		sv, err := rt.Funcall(mrb, arg, "to_s")
		if err != nil {
			return mrb.RaiseError(err)
		}
		s = sv.String()
	}
	if !strings.ContainsAny(s, `&<>"'`) {
		return mrb.StrNew(s)
	}
	var b strings.Builder
	b.Grow(len(s) + 16)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#39;")
		default:
			b.WriteByte(s[i])
		}
	}
	return mrb.StrNew(b.String())
}

func erbVersion(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.StringValue("erubi.rb [2.2.0 2018-11-12]")
}

func erbInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	erb := self
	args := mrb.GetArgs()
	input := args.Item(0)
	if !input.IsString() {
		return mrb.Raise(mrb.ETypeError(), "ERB template must be a String")
	}
	if args.Len() > 1 {
		return mrb.Raise(mrb.EArgumentError(), "ERB positional options are not supported")
	}
	kwargs := mrb.KeywordArgs()
	trimKey := mrb.SymbolValue(mrb.Intern("trim_mode"))
	outvarKey := mrb.SymbolValue(mrb.Intern("eoutvar"))
	known := 0
	if kwargs.KeyP(trimKey) {
		known++
		if !kwargs.Get(trimKey).IsNil() {
			return mrb.Raise(mrb.ENotImplementedError(), "ERB trim_mode is not supported")
		}
	}
	options := map[string]interface{}{"trim": false, "outvar": "_erbout"}
	if kwargs.KeyP(outvarKey) {
		known++
		outvar := kwargs.Get(outvarKey)
		if !outvar.IsString() {
			return mrb.Raise(mrb.ETypeError(), "ERB eoutvar must be a String")
		}
		name := mrb.String(outvar)
		if !regexp.MustCompile(`^[@$]?[a-z_][a-zA-Z0-9_]*$`).MatchString(name) {
			return mrb.Raise(mrb.EArgumentError(), "invalid ERB eoutvar")
		}
		options["outvar"] = name
	}
	if kwargs.Size(kwargs.Value()) != known {
		return mrb.Raise(mrb.EArgumentError(), "unknown ERB keyword")
	}
	engine, err := NewInit(mrb.String(input), options)
	if err != nil {
		return mrb.Raise(mrb.EArgumentError(), err.Error())
	}
	mrb.SetIV(erb, "@src", mrb.StrNew(engine.Src()))
	mrb.SetIV(erb, "@safe_level", rt.MrbFixnumValue(0)) //safeLevel
	mrb.SetIV(erb, "@filename", mrb.NilValue())
	mrb.SetIV(erb, "@lineno", rt.MrbFixnumValue(0))
	return erb
}

func erbSrc(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.IVGet(self, mrb.Intern("@src"))
}

func erbResult(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	source := mrb.IVGet(self, mrb.Intern("@src"))
	binding := mrb.GetArgs().Item(0)
	filename := mrb.IVGet(self, mrb.Intern("@filename"))
	if filename.IsNil() {
		filename = mrb.StringValue("(erb)").Value()
	}
	lineno := mrb.IVGet(self, mrb.Intern("@lineno"))
	return mrb.Call(mrb.KernelModule(), "eval", source, binding, filename, lineno)
}

func erbRun(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	result := erbResult(mrb, self)
	if mrb.HasExc() {
		return mrb.Exc().Value()
	}
	mrb.Call(mrb.GetGV("$stdout"), "write", result)
	if mrb.HasExc() {
		return mrb.Exc().Value()
	}
	return mrb.NilValue()
}

func erbDefClass(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.Raise(mrb.ENotImplementedError(), "ERB#def_class is not supported")
}

func erbDefMethod(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.Raise(mrb.ENotImplementedError(), "ERB#def_method is not supported")
}

func erbDefModule(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.Raise(mrb.ENotImplementedError(), "ERB#def_module is not supported")
}
