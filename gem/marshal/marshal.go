package marshal

import (
	"bytes"

	rt "github.com/oruby/oruby/rt"
)

func init() {
	rt.Gem("marshal", initMarshal)
}

func initMarshal(mrb *rt.MrbState) interface{} {
	mod := mrb.DefineModule("Marshal")
	mod.DefineClassMethodV("dump", marshalDump, mrb.ArgsArg(1, 2))
	mod.DefineClassMethodV("__oruby_load", marshalLoad, mrb.ArgsArg(1, 2))
	initMarshalRuby(mrb, mod)
	mod.Const("MAJOR_VERSION", 4)
	mod.Const("MINOR_VERSION", 8)
	return nil
}

// Marshal.dump(obj[, io][, limit]): a negative limit (the default) is none
func marshalDump(mrb *rt.MrbState, self rt.Value) rt.Value {
	args := mrb.GetArgs().Slice()
	var output rt.Value
	limit := -1
	switch len(args) {
	case 2:
		if args[1].Type() == rt.MrbTTInteger {
			limit = int(args[1].Int())
		} else {
			output = args[1]
		}
	case 3:
		output = args[1]
		limit = int(args[2].Int())
	}
	if !output.IsNil() {
		if !mrb.RespondTo(output, mrb.Intern("write")) {
			return mrb.Raise(mrb.ETypeError(), "instance of IO needed")
		}
		if mrb.RespondTo(output, mrb.Intern("binmode")) {
			if _, err := rt.Funcall(mrb, output, "binmode"); err != nil {
				return mrb.RaiseError(err)
			}
		}
	}
	data, err := dumpValue(mrb, args[0], limit)
	if err != nil {
		return mrb.RaiseError(err)
	}
	value := mrb.BytesValue(data)
	if mrb.RespondTo(value, mrb.Intern("force_encoding")) {
		value = mrb.Call(value, "force_encoding", "ASCII-8BIT")
	}
	if output.IsNil() {
		return value
	}
	if _, err := rt.Funcall(mrb, output, "write", value); err != nil {
		return mrb.RaiseError(err)
	}
	return output
}

// Marshal.__oruby_load(source, proc, freeze): a String (or #to_str), or an
// IO that has getbyte and read
func marshalLoad(mrb *rt.MrbState, self rt.Value) rt.Value {
	args := mrb.GetArgs().Slice()
	src, proc, freeze := args[0], rt.Nil, false
	if len(args) > 1 {
		proc = args[1]
	}
	if len(args) > 2 {
		freeze = args[2].Bool()
	}
	if src.Type() != rt.MrbTTString && mrb.RespondTo(src, mrb.Intern("to_str")) {
		s, err := rt.Funcall(mrb, src, "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		src = s
	}
	var source byteSource
	fromIO := false
	switch {
	case src.Type() == rt.MrbTTString:
		if rubyByteLen(src) > maxInputBytes {
			return mrb.Raise(mrb.ERangeError(), "Marshal input exceeds size limit")
		}
		source = bytes.NewReader(rubyBytes(src))
	case mrb.RespondTo(src, mrb.Intern("getbyte")) && mrb.RespondTo(src, mrb.Intern("read")):
		if mrb.RespondTo(src, mrb.Intern("binmode")) {
			if _, err := rt.Funcall(mrb, src, "binmode"); err != nil {
				return mrb.RaiseError(err)
			}
		}
		source, fromIO = &rubyReader{mrb: mrb, object: src}, true
	default:
		return mrb.Raise(mrb.ETypeError(), "instance of IO needed")
	}
	value, err := loadValueWith(mrb, source, proc, freeze, fromIO)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return value
}
