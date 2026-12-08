//go:build oruby_pure

package json

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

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
			buf := make([]byte, 0, 128)
			var err error
			if buf, err = appendJSON(buf, mrb, self, false, 0); err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.StrNewOwned(buf)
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
	if kw := mrb.KeywordArgs(); !kw.EmptyP() {
		if kw.KeyP(pure.SymbolValue(mrb.Intern("symbolize_names"))) {
			symbolize = kw.Get(pure.SymbolValue(mrb.Intern("symbolize_names"))).Truthy()
		}
	} else if len(args) > 1 && args[1].Type() == pure.MrbTTHash {
		r, _ := mrb.Funcall(args[1], "[]", pure.SymbolValue(mrb.Intern("symbolize_names")))
		symbolize = r.Truthy()
	}

	p := jsonParser{src: src, mrb: mrb, symbolize: symbolize}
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
	err       string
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
		s, err := mrb.Funcall(v, "to_s")
		if err != nil {
			return nil, err
		}
		return appendJSONString(buf, s.String()), nil
	}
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
