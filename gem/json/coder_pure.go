//go:build oruby_pure

package json

import (
	"slices"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/pure"
)

// Port of: json's json/coder.rb and ext/parser.rb, as in Ruby 4.1. A Coder is
// new in json 2.10, so it takes and refuses what json 3 does, also where
// JSON.parse and JSON.generate still allow what json 2 did.

var (
	coderParserOptions = []string{"max_nesting", "allow_nan", "allow_trailing_comma", "allow_comments",
		"allow_control_characters", "allow_invalid_escape", "symbolize_names", "freeze", "allow_duplicate_key", "decimal_class"}
	coderGeneratorOptions = []string{"indent", "space", "space_before", "object_nl", "array_nl", "max_nesting", "allow_nan",
		"ascii_only", "script_safe", "escape_slash", "depth", "as_json", "buffer_initial_length", "sort_keys", "allow_duplicate_key"}
)

// asJSONProc checks an as_json option: what #to_proc makes a Proc of.
func asJSONProc(mrb *pure.MrbState, v pure.Value) (pure.Value, error) {
	if !v.Truthy() || v.Type() == pure.MrbTTProc {
		return v, nil
	}
	if mrb.RespondTo(v, mrb.Intern("to_proc")) {
		return mrb.Funcall(v, "to_proc")
	}
	return v, pure.ETypeError("as_json must be a Proc")
}

// coderInit is JSON::Coder.new(object_class: nil, array_class: nil,
// on_load: nil, strict: true, **options) { |object, is_key| as_json }.
func coderInit(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
	kw := mrb.KeywordArgs()
	args := mrb.GetArgs()
	n := len(args)
	if n > 0 && !kw.IsNil() && args[n-1] == kw.Value() {
		n--
	}
	if n > 0 {
		return mrb.EArgumentError().Raisef("wrong number of arguments (given %d, expected 0)", n)
	}
	sym := func(name string) pure.Value { return pure.SymbolValue(mrb.Intern(name)) }
	gen, parse := mrb.HashNew(), mrb.HashNew()
	// json 3's defaults, which JSON.parse and JSON.generate do not follow
	mrb.HashSet(gen, sym("allow_duplicate_key"), pure.FalseValue())
	mrb.HashSet(parse, sym("allow_duplicate_key"), pure.FalseValue())
	mrb.HashSet(parse, sym("allow_comments"), pure.FalseValue())
	if !kw.IsNil() {
		for _, kv := range pure.RHashEntries(kw.Value()) {
			name := ""
			if kv[0].Type() == pure.MrbTTSymbol {
				name = mrb.Name(kv[0].Sym())
			}
			v := kv[1]
			switch name {
			case "strict":
				if !v.Truthy() {
					return mrb.Raise(mrb.EArgumentError(), "JSON::Coder requires strict mode")
				}
				continue
			case "object_class", "array_class", "on_load":
				mrb.HashSet(parse, kv[0], v)
				continue
			case "indent", "space", "space_before", "object_nl", "array_nl":
				if !v.IsString() {
					return mrb.Raise(mrb.ETypeError(), "wrong argument type "+mrb.ClassName(mrb.ObjClass(v))+" (expected String)")
				}
			case "as_json":
				p, err := asJSONProc(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				v = p
			}
			inParse, inGen := slices.Contains(coderParserOptions, name), slices.Contains(coderGeneratorOptions, name)
			if !inParse && !inGen {
				return mrb.Raise(mrb.EArgumentError(), "unknown keyword: "+mrb.String(kv[0]))
			}
			if inParse {
				mrb.HashSet(parse, kv[0], v)
			}
			if inGen {
				mrb.HashSet(gen, kv[0], v)
			}
		}
	}
	mrb.HashSet(gen, sym("strict"), pure.TrueValue())
	if blk := mrb.GetArgsBlock(); !blk.IsNil() {
		mrb.HashSet(gen, sym("as_json"), blk)
	}
	state, err := mrb.ObjNew(jsonClass(mrb, "State"), gen)
	if err != nil {
		return mrb.RaiseError(err)
	}
	mrb.SetIV(self, "@state", state)
	mrb.SetIV(self, "@parser_config", parse)
	return self
}

func coderParse(mrb *pure.MrbState, self, src pure.Value) pure.MrbValue {
	o := newParseOpts()
	o.set(mrb, mrb.GetIV(self, "@parser_config"))
	return parseWith(mrb, src, o)
}

func defineCoder(mrb *pure.MrbState, mod *pure.RClass) {
	c := mrb.DefineClassUnder(mod, "Coder", mrb.ObjectClass())
	c.DefineMethod("initialize", coderInit, mrb.ArgsAny())
	for _, name := range []string{"dump", "generate"} {
		c.DefineMethod(name, func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			a := mrb.GetArgs()
			return generateWith(mrb, a[0], mrb.GetIV(self, "@state"), a.Item(1))
		}, mrb.ArgsArg(1, 1))
	}
	for _, name := range []string{"load", "parse"} {
		c.DefineMethod(name, func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			return coderParse(mrb, self, mrb.GetArgsFirst())
		}, mrb.ArgsReq(1))
	}
	c.DefineMethod("load_file", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		src, err := mrb.Funcall(mrb.ClassGet("File").Value(), "read", mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.GCProtect(src)
		return coderParse(mrb, self, src)
	}, mrb.ArgsReq(1))

	// Fragment = Struct.new(:json): JSON text that goes in as it is
	base, err := mrb.Funcall(mrb.ClassGet("Struct").Value(), "new", pure.SymbolValue(mrb.Intern("json")))
	if err != nil {
		panic(err)
	}
	f := base.Class()
	mrb.ConstSet(mod, mrb.Intern("Fragment"), base)
	f.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		b, err := rb.Bytes(mrb, mrb.GetArgsFirst())
		if err != nil {
			return rb.TypeError(mrb, err)
		}
		v := mrb.GetArgsFirst()
		if !v.IsString() {
			v = mrb.StrNewBytes(b)
		}
		if _, err := mrb.Funcall(self, "json=", v); err != nil {
			return mrb.RaiseError(err)
		}
		return self
	}, mrb.ArgsReq(1))
	f.DefineMethod("to_json", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		v, err := mrb.Funcall(self, "json")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, mrb.ArgsAny())

	// JSON::Parser.new(source, opts).parse, JSON::Parser.parse(source, opts)
	ext := jsonClass(mrb, "Ext")
	p := mrb.DefineClassUnder(ext, "Parser", mrb.ObjectClass())
	mrb.ConstSet(mod, mrb.Intern("Parser"), p.Value())
	p.DefineClassMethod("parse", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		return parseCall(mrb, newParseOpts())
	}, mrb.ArgsReq(2))
	p.DefineMethod("initialize", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		a := mrb.GetArgs()
		mrb.SetIV(self, "@source", a[0])
		mrb.SetIV(self, "@config", a.Item(1))
		return self
	}, mrb.ArgsArg(1, 1))
	p.DefineMethod("source", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		v, err := mrb.Funcall(mrb.GetIV(self, "@source"), "dup")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, mrb.ArgsNone())
	p.DefineMethod("parse", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		o := newParseOpts()
		o.set(mrb, mrb.GetIV(self, "@config"))
		return parseWith(mrb, mrb.GetIV(self, "@source"), o)
	}, mrb.ArgsNone())
	for name, v := range map[string]pure.Value{"parser": p.Value(), "generator": ext.ConstGet("Generator")} {
		mod.DefineClassMethod(name, func(*pure.MrbState, pure.Value) pure.MrbValue { return v }, mrb.ArgsNone())
	}
}
