//go:build oruby_pure

package json

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/pure"
)

func init() {
	pure.LazyGem("json", func(mrb *pure.MrbState) interface{} {
		mod := mrb.DefineModule("JSON")
		jsonErr := mrb.DefineClassUnder(mod, "JSONError", mrb.EStandardError())
		mrb.DefineClassUnder(mod, "ParserError", jsonErr)
		mrb.DefineClassUnder(mod, "GeneratorError", jsonErr)

		mod.DefineClassMethod("parse", jsonParse, mrb.ArgsArg(1, 1)|mrb.ArgsKey(0, 1))
		mod.DefineClassMethod("parse!", jsonParse, mrb.ArgsArg(1, 1)|mrb.ArgsKey(0, 1))
		mod.DefineClassMethod("generate", jsonGenerate, mrb.ArgsArg(1, 1)|mrb.ArgsKey(0, 1))
		mod.DefineClassMethod("fast_generate", jsonGenerate, mrb.ArgsArg(1, 1)|mrb.ArgsKey(0, 1))
		mod.DefineClassMethod("dump", jsonDump, mrb.ArgsArg(1, 2))
		mod.DefineClassMethod("pretty_generate", jsonPrettyGenerate, mrb.ArgsArg(1, 1)|mrb.ArgsKey(0, 1))

		toJSON := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			var buf bytes.Buffer
			if err := writeJSON(&buf, mrb, self, false, 0); err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.StrNewBytes(buf.Bytes())
		}
		for _, cls := range []*pure.RClass{
			mrb.ObjectClass(),
			mrb.HashClass(),
			mrb.ArrayClass(),
			mrb.StringClass(),
		} {
			cls.DefineMethod("to_json", toJSON, mrb.ArgsAny())
		}
		for _, name := range []string{"Integer", "Float", "TrueClass", "FalseClass", "NilClass"} {
			if cv, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern(name)); err == nil {
				if c := cv.Class(); !c.IsNil() {
					c.DefineMethod("to_json", toJSON, mrb.ArgsAny())
				}
			}
		}
		return nil
	})
}

func jsonParse(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
	args := mrb.GetArgs()
	if len(args) == 0 {
		return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments")
	}
	src, err := rb.Bytes(mrb, args[0])
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	symbolize := false
	checkOpts := func(h pure.HashRef) {
		if h.KeyP(pure.SymbolValue(mrb.Intern("symbolize_names"))) {
			symbolize = h.Get(pure.SymbolValue(mrb.Intern("symbolize_names"))).Truthy()
		}
	}
	if kw := mrb.KeywordArgs(); !kw.EmptyP() {
		checkOpts(kw)
	} else if len(args) > 1 && args[1].Type() == pure.MrbTTHash {
		// positional options hash
		r, _ := mrb.Funcall(args[1], "[]", pure.SymbolValue(mrb.Intern("symbolize_names")))
		symbolize = r.Truthy()
	}

	dec := json.NewDecoder(bytes.NewReader(src))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil {
		return raiseParserError(mrb, err.Error())
	}
	// Ensure no trailing garbage
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return raiseParserError(mrb, "unexpected trailing token")
	}
	return toRubyValue(mrb, raw, symbolize)
}

func raiseParserError(mrb *pure.MrbState, msg string) pure.Value {
	modv, _ := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("JSON"))
	clsv, _ := mrb.ConstGet(modv.Class(), mrb.Intern("ParserError"))
	return mrb.Raise(clsv.Class(), msg)
}

func toRubyValue(mrb *pure.MrbState, v any, symbolize bool) pure.Value {
	switch x := v.(type) {
	case nil:
		return pure.NilValue()
	case bool:
		return pure.BoolValue(x)
	case string:
		return mrb.StrNew(x)
	case json.Number:
		s := x.String()
		if !strings.ContainsAny(s, ".eE") {
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				return pure.IntValue(i)
			}
		}
		if f, err := x.Float64(); err == nil {
			return pure.FloatValue(f)
		}
		return mrb.StrNew(s)
	case []any:
		out := make([]pure.Value, len(x))
		for i, elem := range x {
			out[i] = toRubyValue(mrb, elem, symbolize)
		}
		return mrb.AryNewFrom(out)
	case map[string]any:
		h := mrb.HashNew()
		for k, val := range x {
			var kv pure.Value
			if symbolize {
				kv = pure.SymbolValue(mrb.Intern(k))
			} else {
				kv = mrb.StrNew(k)
			}
			mrb.HashSet(h, kv, toRubyValue(mrb, val, symbolize))
		}
		return h
	}
	return pure.NilValue()
}

func jsonGenerate(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	var buf bytes.Buffer
	if err := writeJSON(&buf, mrb, mrb.GetArgsFirst(), false, 0); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.StrNewBytes(buf.Bytes())
}

func jsonPrettyGenerate(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	var buf bytes.Buffer
	if err := writeJSON(&buf, mrb, mrb.GetArgsFirst(), true, 0); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.StrNewBytes(buf.Bytes())
}

func jsonDump(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	var buf bytes.Buffer
	if err := writeJSON(&buf, mrb, mrb.GetArgsFirst(), false, 0); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.StrNewBytes(buf.Bytes())
}

func writeJSON(buf *bytes.Buffer, mrb *pure.MrbState, v pure.Value, pretty bool, depth int) error {
	switch v.Type() {
	case pure.MrbTTFalse:
		if v.IsNil() {
			buf.WriteString("null")
		} else {
			buf.WriteString("false")
		}
	case pure.MrbTTTrue:
		buf.WriteString("true")
	case pure.MrbTTInteger:
		buf.WriteString(strconv.FormatInt(v.Int(), 10))
	case pure.MrbTTFloat:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("NaN or Infinity not allowed in JSON")
		}
		buf.WriteString(strconv.FormatFloat(f, 'g', -1, 64))
	case pure.MrbTTString:
		writeJSONString(buf, v.String())
	case pure.MrbTTSymbol:
		writeJSONString(buf, mrb.Name(v.Sym()))
	case pure.MrbTTArray:
		a := v.Array()
		if len(a) == 0 {
			buf.WriteString("[]")
			return nil
		}
		buf.WriteByte('[')
		for i, elem := range a {
			if i > 0 {
				buf.WriteByte(',')
			}
			if pretty {
				buf.WriteByte('\n')
				writeIndent(buf, depth+1)
			}
			if err := writeJSON(buf, mrb, elem, pretty, depth+1); err != nil {
				return err
			}
		}
		if pretty {
			buf.WriteByte('\n')
			writeIndent(buf, depth)
		}
		buf.WriteByte(']')
	case pure.MrbTTHash:
		keys, err := mrb.Funcall(v, "keys")
		if err != nil {
			return err
		}
		ks := keys.Array()
		if len(ks) == 0 {
			buf.WriteString("{}")
			return nil
		}
		buf.WriteByte('{')
		for i, k := range ks {
			if i > 0 {
				buf.WriteByte(',')
			}
			if pretty {
				buf.WriteByte('\n')
				writeIndent(buf, depth+1)
			}
			var keyStr string
			switch k.Type() {
			case pure.MrbTTString:
				keyStr = k.String()
			case pure.MrbTTSymbol:
				keyStr = mrb.Name(k.Sym())
			default:
				keyStr = mrb.String(k)
			}
			writeJSONString(buf, keyStr)
			buf.WriteByte(':')
			if pretty {
				buf.WriteByte(' ')
			}
			val := mrb.HashGet(v, k)
			if err := writeJSON(buf, mrb, val, pretty, depth+1); err != nil {
				return err
			}
		}
		if pretty {
			buf.WriteByte('\n')
			writeIndent(buf, depth)
		}
		buf.WriteByte('}')
	default:
		s, err := mrb.Funcall(v, "to_s")
		if err != nil {
			return err
		}
		writeJSONString(buf, s.String())
	}
	return nil
}

func writeIndent(buf *bytes.Buffer, depth int) {
	for i := 0; i < depth; i++ {
		buf.WriteString("  ")
	}
}

func writeJSONString(buf *bytes.Buffer, s string) {
	b, _ := json.Marshal(s)
	buf.Write(b)
}
