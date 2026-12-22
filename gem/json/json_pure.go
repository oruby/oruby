//go:build oruby_pure

package json

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/pure"
)

func init() {
	pure.LazyGem("json", func(mrb *pure.MrbState) interface{} {
		mod := mrb.DefineModule("JSON")
		mrb.ConstSet(mod, mrb.Intern("VERSION"), mrb.StrNew("2.10.2")) // as json.go
		jsonErr := mrb.DefineClassUnder(mod, "JSONError", mrb.EStandardError())
		mrb.DefineClassUnder(mod, "ParserError", jsonErr)
		mrb.DefineClassUnder(mod, "GeneratorError", jsonErr)

		mod.DefineClassMethod("parse", jsonParse, mrb.ArgsArg(1, 1)|mrb.ArgsKey(0, 1))
		mod.DefineClassMethod("parse!", jsonParse, mrb.ArgsArg(1, 1)|mrb.ArgsKey(0, 1))
		// generate(obj, opts = nil), as json's: no keyword parameters, so
		// JSON.generate(a: 1) passes its keywords as the object
		mod.DefineClassMethod("generate", jsonGenerate, mrb.ArgsArg(1, 1))
		mod.DefineClassMethod("fast_generate", jsonGenerate, mrb.ArgsArg(1, 1))
		mod.DefineClassMethod("dump", jsonDump, mrb.ArgsArg(1, 2))
		mod.DefineClassMethod("load", jsonLoad, mrb.ArgsArg(1, 2))
		mod.DefineClassMethod("pretty_generate", jsonPrettyGenerate, mrb.ArgsArg(1, 1))

		toJSON := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			buf := make([]byte, 0, 128)
			var err error
			if !jsonNative(self) {
				// any other object is its to_s, as json's generic to_json
				s, err := mrb.Funcall(self, "to_s")
				if err != nil {
					return mrb.RaiseError(err)
				}
				return mrb.StrNewOwned(appendJSONString(buf, s.String()))
			}
			if buf, err = appendJSON(buf, mrb, self, false, 0); err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.StrNewOwned(buf)
		}
		defineJSONState(mrb, mod)
		// One JSON::GeneratorMethods#to_json, included into Object, as json
		// 3.0 of MRI 4.1: a module a class includes later (ActiveSupport's
		// ToJsonWithActiveSupportEncoder) comes before it.
		gm := mrb.DefineModuleUnder(mod, "GeneratorMethods")
		gm.DefineMethod("to_json", toJSON, mrb.ArgsAny())
		mrb.IncludeModule(mrb.ObjectClass(), gm)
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
	symbolize, allowNaN := false, false
	if kw := mrb.KeywordArgs(); !kw.EmptyP() {
		symbolize = kw.Get(pure.SymbolValue(mrb.Intern("symbolize_names"))).Truthy()
		allowNaN = kw.Get(pure.SymbolValue(mrb.Intern("allow_nan"))).Truthy()
	} else if len(args) > 1 && args[1].Type() == pure.MrbTTHash {
		r, _ := mrb.Funcall(args[1], "[]", pure.SymbolValue(mrb.Intern("symbolize_names")))
		symbolize = r.Truthy()
		r, _ = mrb.Funcall(args[1], "[]", pure.SymbolValue(mrb.Intern("allow_nan")))
		allowNaN = r.Truthy()
	}
	return jsonParseBytes(mrb, src, symbolize, allowNaN)
}

func jsonParseBytes(mrb *pure.MrbState, src []byte, symbolize, allowNaN bool) pure.MrbValue {
	p := jsonParser{src: src, mrb: mrb, symbolize: symbolize, allowNaN: allowNaN}
	v, ok := p.parseValue()
	if !ok {
		return raiseParserError(mrb, p.err)
	}
	p.skipWS()
	if p.pos < len(p.src) {
		return raiseParserError(mrb, "unexpected trailing token")
	}
	return v
}

func raiseParserError(mrb *pure.MrbState, msg string) pure.Value {
	modv, _ := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("JSON"))
	clsv, _ := mrb.ConstGet(modv.Class(), mrb.Intern("ParserError"))
	return mrb.Raise(clsv.Class(), msg)
}

type jsonParser struct {
	src       []byte
	pos       int
	mrb       *pure.MrbState
	symbolize bool
	// allowNaN takes NaN, Infinity and -Infinity (allow_nan: true)
	allowNaN bool
	err      string
	depth     int
}

func (p *jsonParser) fail(msg string) (pure.Value, bool) {
	if p.err == "" {
		p.err = msg
	}
	return pure.NilValue(), false
}

func (p *jsonParser) skipWS() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		default:
			return
		}
	}
}

func (p *jsonParser) parseValue() (pure.Value, bool) {
	p.skipWS()
	if p.pos >= len(p.src) {
		return p.fail("unexpected end of JSON input")
	}
	if p.allowNaN {
		for _, lit := range []struct {
			s string
			f float64
		}{{"NaN", math.NaN()}, {"Infinity", math.Inf(1)}, {"-Infinity", math.Inf(-1)}} {
			if bytes.HasPrefix(p.src[p.pos:], []byte(lit.s)) {
				p.pos += len(lit.s)
				return p.mrb.FloatValue(lit.f).Value(), true
			}
		}
	}
	switch p.src[p.pos] {
	case '{':
		return p.parseObject()
	case '[':
		return p.parseArray()
	case '"':
		s, ok := p.parseStringBytes()
		if !ok {
			return pure.NilValue(), false
		}
		return p.mrb.StrNewOwned(s), true
	case 't':
		if bytes.HasPrefix(p.src[p.pos:], []byte("true")) {
			p.pos += 4
			return pure.TrueValue(), true
		}
		return p.fail("invalid literal")
	case 'f':
		if bytes.HasPrefix(p.src[p.pos:], []byte("false")) {
			p.pos += 5
			return pure.FalseValue(), true
		}
		return p.fail("invalid literal")
	case 'n':
		if bytes.HasPrefix(p.src[p.pos:], []byte("null")) {
			p.pos += 4
			return pure.NilValue(), true
		}
		return p.fail("invalid literal")
	default:
		if p.src[p.pos] == '-' || (p.src[p.pos] >= '0' && p.src[p.pos] <= '9') {
			return p.parseNumber()
		}
		return p.fail("unexpected character")
	}
}

func (p *jsonParser) parseObject() (pure.Value, bool) {
	p.depth++
	if p.depth > 512 {
		return p.fail("nesting too deep")
	}
	defer func() { p.depth-- }()

	p.pos++ // '{'
	p.skipWS()
	h := p.mrb.HashNew()
	if p.pos < len(p.src) && p.src[p.pos] == '}' {
		p.pos++
		return h, true
	}
	for {
		p.skipWS()
		if p.pos >= len(p.src) || p.src[p.pos] != '"' {
			return p.fail("expected object key string")
		}
		kb, ok := p.parseStringBytes()
		if !ok {
			return pure.NilValue(), false
		}
		p.skipWS()
		if p.pos >= len(p.src) || p.src[p.pos] != ':' {
			return p.fail("expected ':'")
		}
		p.pos++
		val, ok := p.parseValue()
		if !ok {
			return pure.NilValue(), false
		}
		var key pure.Value
		if p.symbolize {
			key = pure.SymbolValue(p.mrb.Intern(string(kb)))
		} else {
			key = p.mrb.StrNewOwned(kb)
		}
		p.mrb.HashSet(h, key, val)
		p.skipWS()
		if p.pos >= len(p.src) {
			return p.fail("unexpected end of object")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
		case '}':
			p.pos++
			return h, true
		default:
			return p.fail("expected ',' or '}'")
		}
	}
}

func (p *jsonParser) parseArray() (pure.Value, bool) {
	p.depth++
	if p.depth > 512 {
		return p.fail("nesting too deep")
	}
	defer func() { p.depth-- }()

	p.pos++ // '['
	p.skipWS()
	if p.pos < len(p.src) && p.src[p.pos] == ']' {
		p.pos++
		return p.mrb.AryNew(), true
	}
	var elems []pure.Value
	for {
		val, ok := p.parseValue()
		if !ok {
			return pure.NilValue(), false
		}
		elems = append(elems, val)
		p.skipWS()
		if p.pos >= len(p.src) {
			return p.fail("unexpected end of array")
		}
		switch p.src[p.pos] {
		case ',':
			p.pos++
		case ']':
			p.pos++
			return p.mrb.AryNewFrom(elems), true
		default:
			return p.fail("expected ',' or ']'")
		}
	}
}

func (p *jsonParser) parseStringBytes() ([]byte, bool) {
	p.pos++ // '"'
	start := p.pos
	hasEsc := false
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '"' {
			raw := p.src[start:p.pos]
			p.pos++
			if !hasEsc {
				out := make([]byte, len(raw))
				copy(out, raw)
				return out, true
			}
			return p.unescapeString(raw)
		}
		if c == '\\' {
			hasEsc = true
			p.pos += 2
			continue
		}
		if c < 0x20 {
			p.fail("unescaped control character in string")
			return nil, false
		}
		p.pos++
	}
	p.fail("unterminated string")
	return nil, false
}

func (p *jsonParser) unescapeString(raw []byte) ([]byte, bool) {
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c != '\\' {
			out = append(out, c)
			continue
		}
		i++
		if i >= len(raw) {
			p.fail("incomplete escape")
			return nil, false
		}
		switch raw[i] {
		case '"', '\\', '/':
			out = append(out, raw[i])
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'u':
			if i+4 >= len(raw) {
				p.fail("invalid unicode escape")
				return nil, false
			}
			r1, ok := parseHex4(raw[i+1 : i+5])
			if !ok {
				p.fail("invalid unicode escape")
				return nil, false
			}
			i += 4
			if utf16.IsSurrogate(r1) && i+6 < len(raw) && raw[i+1] == '\\' && raw[i+2] == 'u' {
				if r2, ok2 := parseHex4(raw[i+3 : i+7]); ok2 {
					r1 = utf16.DecodeRune(r1, r2)
					i += 6
				}
			}
			out = utf8.AppendRune(out, r1)
		default:
			p.fail("invalid escape sequence")
			return nil, false
		}
	}
	return out, true
}

func parseHex4(b []byte) (rune, bool) {
	var r rune
	for _, c := range b {
		r <<= 4
		switch {
		case c >= '0' && c <= '9':
			r |= rune(c - '0')
		case c >= 'a' && c <= 'f':
			r |= rune(c - 'a' + 10)
		case c >= 'A' && c <= 'F':
			r |= rune(c - 'A' + 10)
		default:
			return 0, false
		}
	}
	return r, true
}

func (p *jsonParser) parseNumber() (pure.Value, bool) {
	start := p.pos
	isFloat := false
	if p.src[p.pos] == '-' {
		p.pos++
	}
	if p.pos >= len(p.src) {
		return p.fail("invalid number")
	}
	if p.src[p.pos] == '0' {
		p.pos++
	} else if p.src[p.pos] >= '1' && p.src[p.pos] <= '9' {
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
	} else {
		return p.fail("invalid number")
	}
	if p.pos < len(p.src) && p.src[p.pos] == '.' {
		isFloat = true
		p.pos++
		if p.pos >= len(p.src) || p.src[p.pos] < '0' || p.src[p.pos] > '9' {
			return p.fail("invalid fraction")
		}
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
	}
	if p.pos < len(p.src) && (p.src[p.pos] == 'e' || p.src[p.pos] == 'E') {
		isFloat = true
		p.pos++
		if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
			p.pos++
		}
		if p.pos >= len(p.src) || p.src[p.pos] < '0' || p.src[p.pos] > '9' {
			return p.fail("invalid exponent")
		}
		for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			p.pos++
		}
	}
	numStr := string(p.src[start:p.pos])
	if !isFloat {
		if n, err := strconv.ParseInt(numStr, 10, 64); err == nil {
			return pure.IntValue(n), true
		}
	}
	f, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return p.fail("invalid number")
	}
	return pure.FloatValue(f), true
}

func jsonGenerate(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	buf := make([]byte, 0, 256)
	var err error
	if buf, err = appendJSON(buf, mrb, mrb.GetArgsFirst(), false, 0); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.StrNewOwned(buf)
}

func jsonPrettyGenerate(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	buf := make([]byte, 0, 256)
	var err error
	if buf, err = appendJSON(buf, mrb, mrb.GetArgsFirst(), true, 0); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.StrNewOwned(buf)
}

func jsonDump(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	buf := make([]byte, 0, 256)
	var err error
	if buf, err = appendJSON(buf, mrb, mrb.GetArgsFirst(), false, 0); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.StrNewOwned(buf)
}

func appendJSON(buf []byte, mrb *pure.MrbState, v pure.Value, pretty bool, depth int) ([]byte, error) {
	switch v.Type() {
	case pure.MrbTTFalse:
		if v.IsNil() {
			return append(buf, "null"...), nil
		}
		return append(buf, "false"...), nil
	case pure.MrbTTTrue:
		return append(buf, "true"...), nil
	case pure.MrbTTInteger:
		return strconv.AppendInt(buf, v.Int(), 10), nil
	case pure.MrbTTFloat:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, fmt.Errorf("NaN or Infinity not allowed in JSON")
		}
		// MRI uses fixed notation in this range. Appending directly avoids
		// allocating a temporary scientific representation for ordinary values.
		if magnitude := math.Abs(f); magnitude >= 1e-9 && magnitude < 1e15 {
			buf = strconv.AppendFloat(buf, f, 'f', -1, 64)
			if f == math.Trunc(f) {
				buf = append(buf, '.', '0')
			}
			return buf, nil
		}
		return appendRubyFloat(buf, f), nil
	case pure.MrbTTString:
		return appendJSONString(buf, v.String()), nil
	case pure.MrbTTSymbol:
		return appendJSONString(buf, mrb.Name(v.Sym())), nil
	case pure.MrbTTArray:
		a := v.Array()
		if len(a) == 0 {
			return append(buf, "[]"...), nil
		}
		buf = append(buf, '[')
		var err error
		for i, elem := range a {
			if i > 0 {
				buf = append(buf, ',')
			}
			if pretty {
				buf = append(buf, '\n')
				buf = appendIndent(buf, depth+1)
			}
			if buf, err = appendJSON(buf, mrb, elem, pretty, depth+1); err != nil {
				return nil, err
			}
		}
		if pretty {
			buf = append(buf, '\n')
			buf = appendIndent(buf, depth)
		}
		return append(buf, ']'), nil
	case pure.MrbTTHash:
		entries := pure.RHashEntries(v)
		if len(entries) == 0 {
			return append(buf, "{}"...), nil
		}
		buf = append(buf, '{')
		var err error
		for i, kv := range entries {
			if i > 0 {
				buf = append(buf, ',')
			}
			if pretty {
				buf = append(buf, '\n')
				buf = appendIndent(buf, depth+1)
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
			buf = appendJSONString(buf, keyStr)
			buf = append(buf, ':')
			if pretty {
				buf = append(buf, ' ')
			}
			if buf, err = appendJSON(buf, mrb, kv[1], pretty, depth+1); err != nil {
				return nil, err
			}
		}
		if pretty {
			buf = append(buf, '\n')
			buf = appendIndent(buf, depth)
		}
		return append(buf, '}'), nil
	default:
		// obj.to_json(state), as json's generator: a class's own to_json,
		// ActiveSupport's, else GeneratorMethods' (to_s)
		state, err := jsonStateValue(mrb)
		if err != nil {
			return nil, err
		}
		s, err := mrb.Funcall(v, "to_json", state)
		if err != nil {
			return nil, err
		}
		if !s.IsString() {
			return nil, fmt.Errorf("%s#to_json returned a %s, not a String", mrb.ClassName(mrb.ObjClass(v)), mrb.ClassName(mrb.ObjClass(s)))
		}
		return append(buf, s.Bytes()...), nil
	}
}

// jsonNative: a value the generator writes itself
func jsonNative(v pure.Value) bool {
	switch v.Type() {
	case pure.MrbTTFalse, pure.MrbTTTrue, pure.MrbTTInteger, pure.MrbTTFloat,
		pure.MrbTTString, pure.MrbTTSymbol, pure.MrbTTArray, pure.MrbTTHash:
		return true
	}
	return v.IsNil()
}

// jsonStateValue is a new JSON::State, the argument the generator passes to
// an object's to_json
func jsonStateValue(mrb *pure.MrbState) (pure.Value, error) {
	mod, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("JSON"))
	if err != nil {
		return pure.NilValue(), err
	}
	c, err := mrb.ConstGet(mod.Class(), mrb.Intern("State"))
	if err != nil {
		return pure.NilValue(), err
	}
	return mrb.ObjNew(c.Class())
}

// defineJSONState defines JSON::Ext::Generator::State (JSON::State): the
// generator's options, which ActiveSupport's to_json tells apart from its
// own options Hash. Port of: json's ext/json/generator (State), the part
// callers use.
func defineJSONState(mrb *pure.MrbState, mod *pure.RClass) {
	ext := mrb.DefineModuleUnder(mod, "Ext")
	gen := mrb.DefineModuleUnder(ext, "Generator")
	st := mrb.DefineClassUnder(gen, "State", mrb.ObjectClass())
	mrb.ConstSet(mod, mrb.Intern("State"), st.Value())
	optsOf := func(mrb *pure.MrbState, self pure.Value) pure.Value {
		h := mrb.GetIV(self, "opts")
		if h.Type() != pure.MrbTTHash {
			h = mrb.HashNew()
			mrb.SetIV(self, "opts", h)
		}
		return h
	}
	configure := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		h := optsOf(mrb, self)
		if a := mrb.GetArgs(); len(a) > 0 && !a[0].IsNil() {
			o := a[0]
			if o.Type() != pure.MrbTTHash {
				v, err := mrb.Funcall(o, "to_h")
				if err != nil {
					return mrb.RaiseError(err)
				}
				o = v
			}
			if _, err := mrb.Funcall(h, "merge!", o); err != nil {
				return mrb.RaiseError(err)
			}
			if _, err := mrb.Funcall(h, "transform_keys!", pure.SymbolValue(mrb.Intern("to_sym"))); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}
	st.DefineMethod("initialize", configure, mrb.ArgsOpt(1))
	st.DefineMethod("configure", configure, mrb.ArgsReq(1))
	st.DefineMethod("merge", configure, mrb.ArgsReq(1))
	toH := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		v, err := mrb.Funcall(optsOf(mrb, self), "dup")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	st.DefineMethod("to_h", toH, mrb.ArgsNone())
	st.DefineMethod("to_hash", toH, mrb.ArgsNone())
	st.DefineMethod("generate", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		buf, err := appendJSON(nil, mrb, mrb.GetArgsFirst(), false, 0)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.StrNewOwned(buf)
	}, mrb.ArgsArg(1, 1))
	opt := func(name string, def func(*pure.MrbState) pure.Value) {
		key := pure.SymbolValue(mrb.Intern(strings.TrimSuffix(name, "?")))
		st.DefineMethod(name, func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v, err := mrb.Funcall(optsOf(mrb, self), "fetch", key, def(mrb))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}, mrb.ArgsNone())
	}
	empty := func(mrb *pure.MrbState) pure.Value { return mrb.StrNew("") }
	for _, n := range []string{"indent", "space", "space_before", "object_nl", "array_nl"} {
		opt(n, empty)
	}
	no := func(*pure.MrbState) pure.Value { return pure.FalseValue() }
	for _, n := range []string{"allow_nan?", "ascii_only?", "script_safe?", "strict?"} {
		opt(n, no)
	}
	opt("max_nesting", func(*pure.MrbState) pure.Value { return pure.IntValue(100) })
	opt("depth", func(*pure.MrbState) pure.Value { return pure.IntValue(0) })
	st.DefineClassMethod("from_state", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		a := mrb.GetArgsFirst()
		if a.Type() == pure.MrbTTObject && mrb.ObjIsKindOf(a, st) {
			return a
		}
		args := []pure.Value{}
		if a.Type() == pure.MrbTTHash {
			args = append(args, a)
		}
		v, err := mrb.ObjNew(st, args...)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, mrb.ArgsReq(1))
	mod.DefineClassMethod("state", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue { return st.Value() }, mrb.ArgsNone())
}

func appendIndent(buf []byte, depth int) []byte {
	for i := 0; i < depth; i++ {
		buf = append(buf, "  "...)
	}
	return buf
}

func appendJSONString(buf []byte, s string) []byte {
	const hex = "0123456789abcdef"
	buf = append(buf, '"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != '"' && c != '\\' {
			continue
		}
		if start < i {
			buf = append(buf, s[start:i]...)
		}
		switch c {
		case '"':
			buf = append(buf, `\"`...)
		case '\\':
			buf = append(buf, `\\`...)
		case '\b':
			buf = append(buf, `\b`...)
		case '\f':
			buf = append(buf, `\f`...)
		case '\n':
			buf = append(buf, `\n`...)
		case '\r':
			buf = append(buf, `\r`...)
		case '\t':
			buf = append(buf, `\t`...)
		default:
			buf = append(buf, `\u00`...)
			buf = append(buf, hex[c>>4], hex[c&0x0f])
		}
		start = i + 1
	}
	if start < len(s) {
		buf = append(buf, s[start:]...)
	}
	return append(buf, '"')
}

// jsonLoad is JSON.load(source, proc = nil, options = nil), as json's: a
// String (#to_str), or what #read or #to_io.read gives; nil or "" is nil;
// NaN and Infinity are allowed. proc, when given, replaces each value
// (keys too) with what it returns, depth first, a container after its
// contents. Port of: json/common.rb (load) of json 2.x (MRI 4.1).
func jsonLoad(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
	args := mrb.GetArgs()
	src := args[0]
	var err error
	switch {
	case src.IsNil():
	case mrb.RespondTo(src, mrb.Intern("to_str")):
		src, err = mrb.Funcall(src, "to_str")
	case mrb.RespondTo(src, mrb.Intern("read")):
		src, err = mrb.Funcall(src, "read")
	case mrb.RespondTo(src, mrb.Intern("to_io")):
		if src, err = mrb.Funcall(src, "to_io"); err == nil {
			src, err = mrb.Funcall(src, "read")
		}
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	if src.IsNil() || src.IsString() && len(src.Bytes()) == 0 {
		return pure.NilValue()
	}
	symbolize := false
	if len(args) > 2 && args[2].Type() == pure.MrbTTHash {
		r, _ := mrb.Funcall(args[2], "[]", pure.SymbolValue(mrb.Intern("symbolize_names")))
		symbolize = r.Truthy()
	}
	b, err := rb.Bytes(mrb, src)
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	v := jsonParseBytes(mrb, b, symbolize, true).Value()
	if rt := mrb.Err(); rt != nil || len(args) < 2 || args[1].IsNil() {
		return v
	}
	fn := args[1]
	var walk func(v pure.Value) (pure.Value, error)
	walk = func(v pure.Value) (pure.Value, error) {
		switch v.Type() {
		case pure.MrbTTArray:
			items := v.Array()
			for i, x := range items {
				y, err := walk(x)
				if err != nil {
					return v, err
				}
				if _, err := mrb.Funcall(v, "[]=", pure.IntValue(int64(i)), y); err != nil {
					return v, err
				}
			}
		case pure.MrbTTHash:
			pairs, err := mrb.Funcall(v, "to_a")
			if err != nil {
				return v, err
			}
			out := mrb.HashNew()
			for _, pair := range pairs.Array() {
				kv := pair.Array()
				k, err := walk(kv[0])
				if err != nil {
					return v, err
				}
				x, err := walk(kv[1])
				if err != nil {
					return v, err
				}
				if _, err := mrb.Funcall(out, "[]=", k, x); err != nil {
					return v, err
				}
			}
			v = out
		}
		return mrb.Funcall(fn, "call", v)
	}
	r, err := walk(v)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return r
}
