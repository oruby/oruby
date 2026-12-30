//go:build oruby_pure

package json

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/oruby/oruby/pure"
)

func init() {
	pure.LazyGem("json", func(mrb *pure.MrbState) interface{} {
		mod := mrb.DefineModule("JSON")
		mrb.ConstSet(mod, mrb.Intern("VERSION"), mrb.StrNew("3.3.2")) // as json.go
		mrb.ConstSet(mod, mrb.Intern("NaN"), pure.FloatValue(math.NaN()))
		mrb.ConstSet(mod, mrb.Intern("Infinity"), pure.FloatValue(math.Inf(1)))
		mrb.ConstSet(mod, mrb.Intern("MinusInfinity"), pure.FloatValue(math.Inf(-1)))
		jsonErr := mrb.DefineClassUnder(mod, "JSONError", mrb.EStandardError())
		parseErr := mrb.DefineClassUnder(mod, "ParserError", jsonErr)
		mrb.DefineClassUnder(mod, "NestingError", parseErr)
		genErr := mrb.DefineClassUnder(mod, "GeneratorError", jsonErr)
		reader := func(c *pure.RClass, name string) {
			c.DefineMethod(name, func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
				return mrb.GetIV(self, "@"+name)
			}, mrb.ArgsNone())
		}
		reader(parseErr, "line")
		reader(parseErr, "column")
		reader(genErr, "invalid_object")

		parseArgs := mrb.ArgsArg(1, 1) | mrb.ArgsKey(0, 1)
		mod.DefineClassMethod("parse", jsonParse, parseArgs)
		mod.DefineClassMethod("parse!", jsonParseBang, parseArgs)
		mod.DefineClassMethod("load_file", jsonLoadFile(false), parseArgs)
		mod.DefineClassMethod("load_file!", jsonLoadFile(true), parseArgs)
		mod.DefineClassMethod("load", jsonLoad, mrb.ArgsArg(1, 2))
		mod.DefineClassMethod("unsafe_load", jsonLoad, mrb.ArgsArg(1, 2))
		// generate(obj, opts = nil), as json's: no keyword parameters, so
		// JSON.generate(a: 1) passes its keywords as the object
		mod.DefineClassMethod("generate", jsonGenerate, mrb.ArgsArg(1, 1))
		mod.DefineClassMethod("fast_generate", jsonGenerate, mrb.ArgsArg(1, 1))
		mod.DefineClassMethod("dump", jsonDump, mrb.ArgsArg(1, 3))
		mod.DefineClassMethod("pretty_generate", jsonPrettyGenerate, mrb.ArgsArg(1, 1))
		// JSON[obj, opts]: parse a String, generate anything else
		mod.DefineClassMethod("[]", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			if a := mrb.GetArgsFirst(); a.IsString() || mrb.RespondTo(a, mrb.Intern("to_str")) {
				return jsonParse(mrb, self)
			}
			return jsonGenerate(mrb, self)
		}, mrb.ArgsArg(1, 1))

		toJSON := func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v := self
			if !jsonNative(self) {
				// any other object is its to_s, as json's generic to_json
				s, err := mrb.Funcall(self, "to_s")
				if err != nil {
					return mrb.RaiseError(err)
				}
				mrb.GCProtect(s)
				v = s
			}
			return generateTop(mrb, v, mrb.GetArgs().Item(0), pure.NilValue(), true)
		}
		defineJSONState(mrb, mod)
		defineCoder(mrb, mod)
		// One JSON::GeneratorMethods#to_json, included into Object, as json
		// 3.0 of MRI 4.1: a module a class includes later (ActiveSupport's
		// ToJsonWithActiveSupportEncoder) comes before it.
		gm := mrb.DefineModuleUnder(mod, "GeneratorMethods")
		gm.DefineMethod("to_json", toJSON, mrb.ArgsAny())
		mrb.IncludeModule(mrb.ObjectClass(), gm)
		return nil
	})
}

// jsonClass is JSON::name.
func jsonClass(mrb *pure.MrbState, name string) *pure.RClass {
	modv, _ := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("JSON"))
	clsv, _ := mrb.ConstGet(modv.Class(), mrb.Intern(name))
	return clsv.Class()
}

// excError is exc as the error that RaiseError raises.
func excError(mrb *pure.MrbState, exc pure.Value) error {
	mrb.RaiseValue(exc)
	err := mrb.Err()
	mrb.ClearExc()
	return err
}

// generatorError is a JSON::GeneratorError about v.
func generatorError(mrb *pure.MrbState, v pure.Value, format string, args ...any) error {
	exc := mrb.ExcNew(jsonClass(mrb, "GeneratorError"), fmt.Sprintf(format, args...))
	mrb.SetIV(exc, "@invalid_object", v)
	return excError(mrb, exc)
}

// jsonGen writes JSON. Port of: json's ext/json/ext/generator/generator.c.
type jsonGen struct {
	mrb                                             *pure.MrbState
	indent, space, spaceBefore, objectNL, arrayNL   string
	allowNaN, asciiOnly, scriptSafe, strict, pretty bool
	maxNesting, depth                               int
	noDuplicates                                    bool
	sortKeys                                        pure.Value
	// asJSON is what a strict generator (JSON::Coder) turns a value JSON
	// does not have into one with
	asJSON pure.Value
	// state is the JSON::State the objects' to_json get, made when first
	// needed, with opts
	state, opts pure.Value
}

func newGen(mrb *pure.MrbState) jsonGen {
	return jsonGen{mrb: mrb, maxNesting: 100, sortKeys: pure.NilValue(), asJSON: pure.NilValue(), state: pure.NilValue(), opts: pure.NilValue()}
}

func (g *jsonGen) set(h pure.Value) {
	str := func(v pure.Value) string {
		if v.IsString() {
			return v.String()
		}
		return ""
	}
	optsEach(g.mrb, h, func(name string, v pure.Value) {
		switch name {
		case "indent":
			g.indent = str(v)
			if v.Type() == pure.MrbTTInteger {
				g.indent = strings.Repeat(" ", max(0, int(v.Int())))
			}
		case "space":
			g.space = str(v)
		case "space_before":
			g.spaceBefore = str(v)
		case "object_nl":
			g.objectNL = str(v)
		case "array_nl":
			g.arrayNL = str(v)
		case "allow_nan":
			g.allowNaN = v.Truthy()
		case "ascii_only":
			g.asciiOnly = v.Truthy()
		case "script_safe", "escape_slash":
			g.scriptSafe = v.Truthy()
		case "strict":
			g.strict = v.Truthy()
		case "sort_keys":
			g.sortKeys = v
		case "as_json":
			g.asJSON = v
		case "allow_duplicate_key":
			g.noDuplicates = !v.Truthy()
		case "max_nesting":
			g.maxNesting = nestingOf(v)
		case "depth":
			g.depth = nestingOf(v)
		}
	})
	g.pretty = g.indent != "" || g.space != "" || g.spaceBefore != "" || g.objectNL != "" || g.arrayNL != ""
}

// generateTop is v as JSON with opts (nil, a Hash or a JSON::State), written
// to out unless that is nil.
func generateTop(mrb *pure.MrbState, v, opts, out pure.Value, native bool) pure.MrbValue {
	g := newGen(mrb)
	switch {
	case opts.Type() == pure.MrbTTHash:
		g.opts = opts
		g.set(opts)
		if g.casts() {
			p, err := asJSONProc(mrb, g.asJSON)
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.GCProtect(p)
			g.asJSON = p
		}
	case opts.Type() == pure.MrbTTObject && mrb.ObjIsKindOf(opts, jsonClass(mrb, "State")):
		g.state = opts
		g.set(mrb.GetIV(opts, "opts"))
	}
	return g.finish(v, out, native)
}

func generateWith(mrb *pure.MrbState, v, opts, out pure.Value) pure.MrbValue {
	return generateTop(mrb, v, opts, out, false)
}

func (g *jsonGen) finish(v, out pure.Value, native bool) pure.MrbValue {
	mrb := g.mrb
	buf, err := g.value(make([]byte, 0, 256), v, native)
	if err != nil {
		return mrb.RaiseError(err)
	}
	s := mrb.StrNewOwned(buf)
	if out.IsNil() {
		return s
	}
	if _, err := mrb.Funcall(out, "write", s); err != nil {
		return mrb.RaiseError(err)
	}
	return out
}

func jsonGenerate(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	return generateWith(mrb, mrb.GetArgsFirst(), mrb.GetArgs().Item(1), pure.NilValue())
}

func jsonPrettyGenerate(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	opts := mrb.GetArgs().Item(1)
	if !opts.IsNil() && opts.Type() != pure.MrbTTHash {
		return generateWith(mrb, mrb.GetArgsFirst(), opts, pure.NilValue())
	}
	all := mrb.HashNew()
	for _, kv := range [][2]string{{"indent", "  "}, {"space", " "}, {"object_nl", "\n"}, {"array_nl", "\n"}} {
		mrb.HashSet(all, pure.SymbolValue(mrb.Intern(kv[0])), mrb.StrNew(kv[1]))
	}
	if !opts.IsNil() {
		for _, kv := range pure.RHashEntries(opts) {
			mrb.HashSet(all, kv[0], kv[1])
		}
	}
	return generateWith(mrb, mrb.GetArgsFirst(), all, pure.NilValue())
}

// JSON.dump(obj, io = nil, limit = nil, opts = nil): NaN is allowed, and as
// in json 2 there is no nesting limit unless one is given
func jsonDump(mrb *pure.MrbState, _ pure.Value) pure.MrbValue {
	args := mrb.GetArgs()
	out, limit, opts := args.Item(1), args.Item(2), args.Item(3)
	if n := len(args); n > 1 && n < 4 && args[n-1].Type() == pure.MrbTTHash {
		opts = args[n-1]
		if n == 2 {
			out = pure.NilValue()
		} else {
			limit = pure.NilValue()
		}
	}
	if !out.IsNil() {
		if mrb.RespondTo(out, mrb.Intern("to_io")) {
			v, err := mrb.Funcall(out, "to_io")
			if err != nil {
				return mrb.RaiseError(err)
			}
			out = v
		} else if limit.IsNil() && !mrb.RespondTo(out, mrb.Intern("write")) {
			out, limit = pure.NilValue(), out
		}
	}
	all := mrb.HashNew()
	set := func(name string, v pure.Value) { mrb.HashSet(all, pure.SymbolValue(mrb.Intern(name)), v) }
	set("allow_nan", pure.TrueValue())
	set("max_nesting", limit)
	if opts.Type() == pure.MrbTTHash {
		for _, kv := range pure.RHashEntries(opts) {
			mrb.HashSet(all, kv[0], kv[1])
		}
	}
	return generateWith(mrb, args.Item(0), all, out)
}

func (g *jsonGen) enter() error {
	g.depth++
	if g.maxNesting > 0 && g.depth > g.maxNesting || g.depth > maxDepth {
		return excError(g.mrb, g.mrb.ExcNew(jsonClass(g.mrb, "NestingError"),
			fmt.Sprintf("nesting of %d is too deep. Did you try to serialize objects with circular references?", g.depth)))
	}
	return nil
}

func (g *jsonGen) indentTo(buf []byte) []byte {
	if g.indent != "" {
		for i := 0; i < g.depth; i++ {
			buf = append(buf, g.indent...)
		}
	}
	return buf
}

// value appends v. native: not v's own to_json if v is of a subclass of
// Array, Hash or String (what GeneratorMethods#to_json asks for).
func (g *jsonGen) value(buf []byte, v pure.Value, native bool) ([]byte, error) {
	mrb := g.mrb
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
	case pure.MrbTTBigInt:
		z, err := mrb.BigInt(v)
		if err != nil {
			return nil, err
		}
		return z.Append(buf, 10), nil
	case pure.MrbTTFloat:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			if !g.allowNaN {
				if g.casts() {
					c, err := g.cast(v, false)
					if err != nil {
						return nil, err
					}
					if c != v {
						if err := g.enter(); err != nil {
							return nil, err
						}
						buf, err = g.value(buf, c, false)
						g.depth--
						return buf, err
					}
				}
				return nil, generatorError(mrb, v, "%s not allowed in JSON", mrb.String(v))
			}
			return append(buf, mrb.String(v)...), nil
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
		if native || mrb.ClassOf(v) == mrb.StringClass() {
			return g.str(buf, v, false)
		}
	case pure.MrbTTSymbol:
		return g.escaped(buf, mrb.Name(v.Sym())), nil
	case pure.MrbTTArray:
		if native || mrb.ClassOf(v) == mrb.ArrayClass() {
			return g.array(buf, v)
		}
	case pure.MrbTTHash:
		if native || mrb.ClassOf(v) == mrb.HashClass() {
			return g.hash(buf, v)
		}
	}
	return g.object(buf, v)
}

func (g *jsonGen) array(buf []byte, v pure.Value) ([]byte, error) {
	if err := g.enter(); err != nil {
		return nil, err
	}
	items := v.Array()
	if len(items) == 0 {
		g.depth--
		return append(buf, "[]"...), nil
	}
	buf = append(buf, '[')
	buf = append(buf, g.arrayNL...)
	var err error
	for i, x := range items {
		if i > 0 {
			buf = append(buf, ',')
		}
		if g.pretty {
			if i > 0 {
				buf = append(buf, g.arrayNL...)
			}
			if g.arrayNL != "" { // nothing is indented on one line
				buf = g.indentTo(buf)
			}
		}
		if buf, err = g.value(buf, x, false); err != nil {
			return nil, err
		}
	}
	g.depth--
	if g.arrayNL != "" {
		buf = append(buf, g.arrayNL...)
		buf = g.indentTo(buf)
	}
	return append(buf, ']'), nil
}

func (g *jsonGen) hash(buf []byte, v pure.Value) ([]byte, error) {
	mrb := g.mrb
	if g.sortKeys.Truthy() {
		var err error
		if g.sortKeys.Type() == pure.MrbTTTrue {
			if v, err = mrb.Funcall(v, "sort"); err == nil {
				v, err = mrb.Funcall(v, "to_h")
			}
		} else {
			v, err = mrb.Funcall(g.sortKeys, "call", v)
		}
		if err != nil {
			return nil, err
		}
		if v.Type() != pure.MrbTTHash {
			return nil, pure.ETypeError("wrong argument type %s (expected Hash)", mrb.ClassName(mrb.ObjClass(v)))
		}
		mrb.GCProtect(v)
	}
	if err := g.enter(); err != nil {
		return nil, err
	}
	entries := pure.RHashEntries(v)
	if len(entries) == 0 {
		g.depth--
		return append(buf, "{}"...), nil
	}
	if g.noDuplicates {
		if err := g.checkDuplicates(v, entries); err != nil {
			return nil, err
		}
	}
	buf = append(buf, '{')
	var err error
	for i, kv := range entries {
		if i > 0 {
			buf = append(buf, ',')
		}
		if g.pretty {
			if g.objectNL != "" {
				buf = append(buf, g.objectNL...)
				buf = g.indentTo(buf)
			}
		}
		k := kv[0]
		if t := k.Type(); t != pure.MrbTTString && t != pure.MrbTTSymbol && g.casts() {
			if k, err = g.cast(k, true); err != nil {
				return nil, err
			}
		}
		switch k.Type() {
		case pure.MrbTTString:
			buf, err = g.str(buf, k, true)
		case pure.MrbTTSymbol:
			buf = g.escaped(buf, mrb.Name(k.Sym()))
		default:
			if g.strict {
				return nil, generatorError(mrb, k, "%s not allowed as object key in JSON", mrb.ClassName(mrb.ObjClass(k)))
			}
			var s pure.Value
			if s, err = mrb.Funcall(k, "to_s"); err == nil {
				buf, err = g.str(buf, s, true)
			}
		}
		if err != nil {
			return nil, err
		}
		if g.pretty {
			buf = append(buf, g.spaceBefore...)
			buf = append(buf, ':')
			buf = append(buf, g.space...)
		} else {
			buf = append(buf, ':')
		}
		if buf, err = g.value(buf, kv[1], false); err != nil {
			return nil, err
		}
	}
	g.depth--
	if g.objectNL != "" {
		buf = append(buf, g.objectNL...)
		buf = g.indentTo(buf)
	}
	return append(buf, '}'), nil
}

// object is obj.to_json(state), as json's generator: a class's own to_json,
// ActiveSupport's, else GeneratorMethods' (to_s).
func (g *jsonGen) object(buf []byte, v pure.Value) ([]byte, error) {
	mrb := g.mrb
	if g.strict {
		fragment := jsonClass(mrb, "Fragment")
		if mrb.ClassOf(v) != fragment && g.casts() {
			c, err := g.cast(v, false)
			if err != nil {
				return nil, err
			}
			v = c
			switch cls := mrb.ClassOf(v); {
			case v.Type() == pure.MrbTTString && cls != mrb.StringClass(),
				v.Type() == pure.MrbTTArray && cls != mrb.ArrayClass(),
				v.Type() == pure.MrbTTHash && cls != mrb.HashClass():
			case v.Type() == pure.MrbTTString:
				asJSON := g.asJSON
				g.asJSON = pure.NilValue() // it has had its say
				buf, err = g.str(buf, v, false)
				g.asJSON = asJSON
				return buf, err
			case jsonNative(v):
				return g.value(buf, v, false)
			}
		}
		if mrb.ClassOf(v) != fragment {
			return nil, generatorError(mrb, v, "%s not allowed in JSON", mrb.ClassName(mrb.ObjClass(v)))
		}
		s, err := mrb.Funcall(v, "json")
		if err != nil {
			return nil, err
		}
		return append(buf, s.Bytes()...), nil
	}
	if g.state.IsNil() {
		var args []pure.Value
		if !g.opts.IsNil() {
			args = append(args, g.opts)
		}
		st, err := mrb.ObjNew(jsonClass(mrb, "State"), args...)
		if err != nil {
			return nil, err
		}
		mrb.GCProtect(st)
		g.state = st
	}
	// what it generates is nested here
	h := mrb.GetIV(g.state, "opts")
	depth := pure.SymbolValue(mrb.Intern("depth"))
	if h.Type() == pure.MrbTTHash {
		old := mrb.HashFetch(h, depth, pure.IntValue(0))
		mrb.HashSet(h, depth, pure.IntValue(int64(g.depth)))
		defer mrb.HashSet(h, depth, old)
	}
	s, err := mrb.Funcall(v, "to_json", g.state)
	if err != nil {
		return nil, err
	}
	if !s.IsString() {
		return nil, pure.ETypeError("wrong argument type %s (expected String)", mrb.ClassName(mrb.ObjClass(s)))
	}
	return append(buf, s.Bytes()...), nil
}

// jsonNative: a value the generator writes itself
func jsonNative(v pure.Value) bool {
	switch v.Type() {
	case pure.MrbTTFalse, pure.MrbTTTrue, pure.MrbTTInteger, pure.MrbTTBigInt, pure.MrbTTFloat,
		pure.MrbTTString, pure.MrbTTSymbol, pure.MrbTTArray, pure.MrbTTHash:
		return true
	}
	return v.IsNil()
}

// casts: as_json has a say in what the generator cannot write
func (g *jsonGen) casts() bool { return g.strict && g.asJSON.Truthy() }

// cast is as_json's value for v, the key of a Hash or not.
func (g *jsonGen) cast(v pure.Value, key bool) (pure.Value, error) {
	c, err := g.mrb.Funcall(g.asJSON, "call", v, pure.BoolValue(key))
	if err == nil {
		g.mrb.GCProtect(c)
	}
	return c, err
}

// checkDuplicates refuses the Hash v if a String and a Symbol key of it are
// the same text.
func (g *jsonGen) checkDuplicates(v pure.Value, entries [][2]pure.Value) error {
	strs, syms := 0, 0
	for _, kv := range entries {
		switch kv[0].Type() {
		case pure.MrbTTString:
			strs++
		case pure.MrbTTSymbol:
			syms++
		}
	}
	if strs == 0 || syms == 0 {
		return nil
	}
	seen := make(map[string]bool, len(entries))
	for _, kv := range entries {
		var s string
		switch k := kv[0]; k.Type() {
		case pure.MrbTTString:
			s = k.String()
		case pure.MrbTTSymbol:
			s = g.mrb.Name(k.Sym())
		default:
			continue
		}
		if seen[s] {
			return generatorError(g.mrb, v, "detected duplicate key %s in %s", g.mrb.String(g.mrb.Call(g.mrb.StrNew(s), "inspect")), g.mrb.String(g.mrb.Call(v, "inspect")))
		}
		seen[s] = true
	}
	return nil
}

// str appends the String v, a Hash's key or not, in UTF-8.
func (g *jsonGen) str(buf []byte, v pure.Value, key bool) ([]byte, error) {
	mrb := g.mrb
	if !g.asciiOnly && !g.scriptSafe && !pure.StrEncoded(v) {
		// one pass over the common ones
		s := v.String()
		out, ascii := appendEscaped(buf, s)
		if ascii || utf8.ValidString(s) {
			return out, nil
		}
	}
	cr := mrb.StrCoderange(v)
	if cr != pure.StrASCII && cr != pure.StrValid && g.casts() && !mrb.Call(v, "ascii_only?").Truthy() {
		c, err := g.cast(v, false)
		if err != nil {
			return nil, err
		}
		if !c.IsString() {
			if key {
				return nil, generatorError(mrb, c, "%s not allowed as object key in JSON", mrb.ClassName(mrb.ObjClass(c)))
			}
			return g.value(buf, c, false)
		}
		v, cr = c, mrb.StrCoderange(c)
	}
	switch cr {
	case pure.StrASCII, pure.StrValid:
	case pure.StrBytes:
		if enc, err := mrb.Funcall(v, "encoding"); err == nil && !g.strict && mrb.String(enc) == "ASCII-8BIT" && utf8.Valid(v.Bytes()) {
			break // binary, but UTF-8 all the same
		}
		s, err := mrb.Funcall(v, "encode", mrb.StrNew("UTF-8"))
		if err != nil {
			return nil, generatorError(mrb, v, "%s", mrb.String(mrb.ExcMessage(errValue(err))))
		}
		v = s
	default:
		return nil, generatorError(mrb, v, "source sequence is illegal/malformed utf-8")
	}
	return g.escaped(buf, v.String()), nil
}

// errValue is the exception of err, nil if it is none.
func errValue(err error) pure.Value {
	if e, ok := err.(*pure.RubyError); ok {
		return e.Exception()
	}
	return pure.NilValue()
}

// scriptTag reports whether what follows a "<" makes it unsafe in a <script>:
// "!--", "script" or "/script", in any case.
func scriptTag(rest string) bool {
	if strings.HasPrefix(rest, "!--") {
		return true
	}
	rest = strings.TrimPrefix(rest, "/")
	return len(rest) >= 6 && strings.EqualFold(rest[:6], "script")
}

func (g *jsonGen) escaped(buf []byte, s string) []byte {
	if !g.asciiOnly && !g.scriptSafe {
		return appendJSONString(buf, s)
	}
	const hex = "0123456789abcdef"
	u := func(r rune) {
		buf = append(buf, '\\', 'u', hex[r>>12&15], hex[r>>8&15], hex[r>>4&15], hex[r&15])
	}
	buf = append(buf, '"')
	for i, r := range s {
		switch {
		case r == '<' && g.scriptSafe && scriptTag(s[i+1:]):
			u(r)
		case r < 0x80:
			b := appendJSONString(nil, string(r))
			buf = append(buf, b[1:len(b)-1]...)
		case g.asciiOnly && r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			u(hi)
			u(lo)
		case g.asciiOnly:
			u(r)
		default:
			buf = utf8.AppendRune(buf, r)
		}
	}
	return append(buf, '"')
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
			if key := pure.SymbolValue(mrb.Intern("as_json")); mrb.HashFetch(o, key, pure.NilValue()).Truthy() {
				p, err := asJSONProc(mrb, mrb.HashFetch(o, key, pure.NilValue()))
				if err != nil {
					return mrb.RaiseError(err)
				}
				mrb.HashSet(h, key, p)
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
		return generateWith(mrb, mrb.GetArgsFirst(), self, mrb.GetArgs().Item(1))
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
		st.DefineMethod(strings.TrimSuffix(name, "?")+"=", func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
			v := mrb.GetArgsFirst()
			mrb.HashSet(optsOf(mrb, self), key, v)
			return v
		}, mrb.ArgsReq(1))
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

func appendJSONString(buf []byte, s string) []byte {
	buf, _ = appendEscaped(buf, s)
	return buf
}

// appendEscaped appends s as a JSON string; ascii: it is only ASCII.
func appendEscaped(buf []byte, s string) (_ []byte, ascii bool) {
	var all byte
	const hex = "0123456789abcdef"
	buf = append(buf, '"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		all |= c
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
	return append(buf, '"'), all < 0x80
}
