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
		var scratch [24]byte
		buf.Write(strconv.AppendInt(scratch[:0], v.Int(), 10))
	case pure.MrbTTFloat:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return fmt.Errorf("NaN or Infinity not allowed in JSON")
		}
		var scratch [32]byte
		buf.Write(strconv.AppendFloat(scratch[:0], f, 'g', -1, 64))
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
		entries := pure.RHashEntries(v)
		if len(entries) == 0 {
			buf.WriteString("{}")
			return nil
		}
		buf.WriteByte('{')
		for i, kv := range entries {
			if i > 0 {
				buf.WriteByte(',')
			}
			if pretty {
				buf.WriteByte('\n')
				writeIndent(buf, depth+1)
			}
			k := kv[0]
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
			if err := writeJSON(buf, mrb, kv[1], pretty, depth+1); err != nil {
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
	const hex = "0123456789abcdef"
	buf.WriteByte('"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' && c < 0x80 {
			continue
		}
		if c >= 0x80 {
			// Fast-forward valid UTF-8 sequences; only escape U+2028/U+2029 or invalid bytes?
			// Standard JSON allows raw UTF-8; fall back to json.Marshal only if invalid UTF-8.
			continue
		}
		if start < i {
			buf.WriteString(s[start:i])
		}
		switch c {
		case '"':
			buf.WriteString(`\"`)
		case '\\':
			buf.WriteString(`\\`)
		case '\b':
			buf.WriteString(`\b`)
		case '\f':
			buf.WriteString(`\f`)
		case '\n':
			buf.WriteString(`\n`)
		case '\r':
			buf.WriteString(`\r`)
		case '\t':
			buf.WriteString(`\t`)
		default:
			buf.WriteString(`\u00`)
			buf.WriteByte(hex[c>>4])
			buf.WriteByte(hex[c&0x0f])
		}
		start = i + 1
	}
	if start < len(s) {
		buf.WriteString(s[start:])
	}
	buf.WriteByte('"')
}
