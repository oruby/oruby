//go:build oruby_pure

package json

import (
	"bytes"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/pure"
)

// Port of: json's ext/json/ext/parser/parser.c and json/common.rb, as in
// Ruby 4.1 (json 3.0). What json 2 still takes and 3 refuses is taken, since
// apps lock json 2: duplicate keys, comments, unknown options.

// maxDepth ends a parse or a generation with no max_nesting before Go's
// stack does.
const maxDepth = 100_000

type parseOpts struct {
	symbolize, allowNaN, freeze                bool
	trailingComma, controlChars, invalidEscape bool
	noDuplicates, noComments                   bool
	maxNesting                                 int
	decimal, onLoad, objectClass, arrayClass   pure.Value
	hooks                                      bool // any of the last three
}

func newParseOpts() parseOpts {
	return parseOpts{maxNesting: 100, decimal: pure.NilValue(), onLoad: pure.NilValue(),
		objectClass: pure.NilValue(), arrayClass: pure.NilValue()}
}

// optsEach calls f with the name of each Symbol key of the Hash h.
func optsEach(mrb *pure.MrbState, h pure.Value, f func(name string, v pure.Value)) {
	if h.Type() != pure.MrbTTHash {
		return
	}
	for _, kv := range pure.RHashEntries(h) {
		if kv[0].Type() == pure.MrbTTSymbol {
			f(mrb.Name(kv[0].Sym()), kv[1])
		}
	}
}

// nestingOf is a max_nesting option: nil, false and 0 are no limit.
func nestingOf(v pure.Value) int {
	if v.Type() == pure.MrbTTInteger {
		return int(v.Int())
	}
	return 0
}

func (o *parseOpts) set(mrb *pure.MrbState, h pure.Value) {
	optsEach(mrb, h, func(name string, v pure.Value) {
		switch name {
		case "symbolize_names":
			o.symbolize = v.Truthy()
		case "allow_nan":
			o.allowNaN = v.Truthy()
		case "freeze":
			o.freeze = v.Truthy()
		case "allow_trailing_comma":
			o.trailingComma = v.Truthy()
		case "allow_control_characters":
			o.controlChars = v.Truthy()
		case "allow_invalid_escape":
			o.invalidEscape = v.Truthy()
		case "allow_duplicate_key":
			o.noDuplicates = !v.Truthy()
		case "allow_comments":
			o.noComments = !v.Truthy()
		case "max_nesting":
			o.maxNesting = nestingOf(v)
		case "decimal_class":
			o.decimal = v
		case "on_load":
			o.onLoad = v
		case "object_class":
			o.objectClass = v
		case "array_class":
			o.arrayClass = v
		}
	})
	o.hooks = o.onLoad.Truthy() || o.objectClass.Truthy() || o.arrayClass.Truthy()
}

func parseWith(mrb *pure.MrbState, src pure.Value, o parseOpts) pure.MrbValue {
	b, err := rb.Bytes(mrb, src)
	if err != nil {
		return rb.TypeError(mrb, err)
	}
	p := jsonParser{src: b, mrb: mrb, parseOpts: o}
	v, ok := p.parseValue()
	if ok {
		if ok = p.skipWS(); ok && p.pos < len(p.src) {
			_, ok = p.fail("unexpected token at end of stream %s")
		}
	}
	if !ok {
		return mrb.RaiseError(p.err)
	}
	return v
}

func jsonParse(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
	return parseCall(mrb, newParseOpts())
}

// JSON.parse!(source, opts): no nesting limit, NaN and Infinity
func jsonParseBang(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
	o := newParseOpts()
	o.maxNesting, o.allowNaN = 0, true
	return parseCall(mrb, o)
}

func parseCall(mrb *pure.MrbState, o parseOpts) pure.MrbValue {
	args := mrb.GetArgs()
	if len(args) == 0 {
		return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments (given 0, expected 1)")
	}
	if len(args) > 1 {
		o.set(mrb, args[1]) // an options Hash, or the keywords
	}
	return parseWith(mrb, args[0], o)
}

// jsonLoad is JSON.load(source, proc = nil, options = nil), as json's: a
// String (#to_str), or what #read or #to_io.read gives; nil or "" is nil;
// NaN and Infinity are allowed. proc, when given, replaces each value
// (keys too) with what it returns, depth first, a container after its
// contents.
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
	mrb.GCProtect(src)
	o := newParseOpts()
	o.maxNesting, o.allowNaN = 0, true
	blank := true
	for _, a := range args[1:] {
		if a.Type() != pure.MrbTTHash {
			continue
		}
		o.set(mrb, a)
		optsEach(mrb, a, func(name string, v pure.Value) {
			if name == "allow_blank" {
				blank = v.Truthy()
			}
		})
	}
	if blank && (src.IsNil() || src.IsString() && len(src.Bytes()) == 0) {
		src = mrb.StrNew("null")
	}
	if len(args) > 1 && args[1].Type() != pure.MrbTTHash && !args[1].IsNil() {
		o.onLoad, o.hooks = args[1], true
	}
	return parseWith(mrb, src, o)
}

// JSON.load_file(path, opts), load_file!
func jsonLoadFile(bang bool) func(*pure.MrbState, pure.Value) pure.MrbValue {
	return func(mrb *pure.MrbState, self pure.Value) pure.MrbValue {
		args := mrb.GetArgs()
		o := newParseOpts()
		if bang {
			o.maxNesting, o.allowNaN = 0, true
		}
		if len(args) > 1 {
			o.set(mrb, args[1])
		}
		src, err := mrb.Funcall(mrb.ClassGet("File").Value(), "read", args[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.GCProtect(src)
		return parseWith(mrb, src, o)
	}
}

type jsonParser struct {
	src []byte
	pos int
	mrb *pure.MrbState
	parseOpts
	depth int
	err   error
}

func (p *jsonParser) raise(err error) (pure.Value, bool) {
	if p.err == nil {
		p.err = err
	}
	return pure.NilValue(), false
}

// fail is raise_parse_error: format's %s is what follows the position, and
// the line and column come after it.
func (p *jsonParser) fail(format string) (pure.Value, bool) {
	if p.err != nil {
		return pure.NilValue(), false
	}
	p.pos = min(p.pos, len(p.src))
	msg := format
	if i := bytes.Index([]byte(format), []byte("%s")); i >= 0 {
		msg = format[:i] + p.fragment() + format[i+2:]
	}
	return p.failWith(msg)
}

func (p *jsonParser) failWith(msg string) (pure.Value, bool) {
	before := p.src[:p.pos]
	line := 1 + bytes.Count(before, []byte("\n"))
	column := 1 + utf8.RuneCount(before[bytes.LastIndexByte(before, '\n')+1:])
	exc := p.mrb.ExcNew(jsonClass(p.mrb, "ParserError"), fmt.Sprintf("%s at line %d column %d", msg, line, column))
	p.mrb.SetIV(exc, "@line", pure.IntValue(int64(line)))
	p.mrb.SetIV(exc, "@column", pure.IntValue(int64(column)))
	return p.raise(excError(p.mrb, exc))
}

// fragment is build_parse_error_message's: up to 32 bytes, quoted.
func (p *jsonParser) fragment() string {
	b := p.src[p.pos:]
	if len(b) == 0 {
		return "EOF"
	}
	n := bytes.IndexAny(b, "\x00\n \t\r")
	if n < 0 {
		n = len(b)
	}
	n = min(n, 32)
	if n == 0 { // json gives the rest of the text, to a NUL
		b, _, _ = bytes.Cut(b, []byte{0})
		return string(b)
	}
	for n < len(b) && n > 0 && b[n]&0xC0 == 0x80 {
		n-- // not a part of a character
	}
	return "'" + string(b[:n]) + "'"
}

// peek is the next byte, 0 at the end.
func (p *jsonParser) peek() byte {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}
	return 0
}

func (p *jsonParser) skipWS() bool {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\n', '\r':
			p.pos++
		case '/':
			if !p.skipComment() {
				return false
			}
		default:
			return true
		}
	}
	return true
}

func (p *jsonParser) skipComment() bool {
	rest := p.src[p.pos:]
	switch {
	case p.noComments || len(rest) < 2 || rest[1] != '/' && rest[1] != '*':
		p.fail("unexpected token %s")
		return false
	case rest[1] == '/':
		if i := bytes.IndexByte(rest, '\n'); i >= 0 {
			p.pos += i + 1
		} else {
			p.pos = len(p.src)
		}
	default:
		i := bytes.Index(rest[2:], []byte("*/"))
		if i < 0 {
			p.fail("unterminated comment, expected closing '*/'")
			return false
		}
		p.pos += i + 4
	}
	return true
}

// push is a value read: the hooks have their say.
func (p *jsonParser) push(v pure.Value) (pure.Value, bool) {
	if p.hooks || p.freeze {
		return p.pushHooked(v)
	}
	return v, true
}

func (p *jsonParser) pushHooked(v pure.Value) (pure.Value, bool) {
	if p.freeze {
		p.mrb.ObjFreeze(v)
	}
	if !p.hooks {
		return v, true
	}
	mrb := p.mrb
	mrb.GCProtect(v)
	var err error
	switch {
	case p.objectClass.Truthy() && v.Type() == pure.MrbTTHash:
		pairs := pure.RHashEntries(v)
		if v, err = mrb.Funcall(p.objectClass, "new"); err != nil {
			return p.raise(err)
		}
		mrb.GCProtect(v)
		for _, kv := range pairs {
			if _, err = mrb.Funcall(v, "[]=", kv[0], kv[1]); err != nil {
				return p.raise(err)
			}
		}
	case p.arrayClass.Truthy() && v.Type() == pure.MrbTTArray:
		items := v.Array()
		if v, err = mrb.Funcall(p.arrayClass, "new"); err != nil {
			return p.raise(err)
		}
		mrb.GCProtect(v)
		for _, x := range items {
			if _, err = mrb.Funcall(v, "<<", x); err != nil {
				return p.raise(err)
			}
		}
	}
	if p.onLoad.Truthy() {
		if v, err = mrb.Funcall(p.onLoad, "call", v); err != nil {
			return p.raise(err)
		}
		mrb.GCProtect(v)
	}
	return v, true
}

func (p *jsonParser) keyword(word string, v pure.Value) (pure.Value, bool) {
	if !bytes.HasPrefix(p.src[p.pos:], []byte(word)) {
		return p.fail("unexpected token %s")
	}
	p.pos += len(word)
	return p.push(v)
}

func (p *jsonParser) parseValue() (pure.Value, bool) {
	if !p.skipWS() {
		return pure.NilValue(), false
	}
	if p.pos >= len(p.src) {
		return p.fail("unexpected end of input")
	}
	switch c := p.src[p.pos]; c {
	case '{':
		return p.parseObject()
	case '[':
		return p.parseArray()
	case '"':
		s, ok := p.parseStringBytes()
		if !ok {
			return pure.NilValue(), false
		}
		return p.push(p.mrb.StrNewOwned(s))
	case 't':
		return p.keyword("true", pure.TrueValue())
	case 'f':
		return p.keyword("false", pure.FalseValue())
	case 'n':
		return p.keyword("null", pure.NilValue())
	case 'N', 'I':
		if !p.allowNaN {
			return p.fail("unexpected token %s")
		}
		if c == 'N' {
			return p.keyword("NaN", pure.FloatValue(math.NaN()))
		}
		return p.keyword("Infinity", pure.FloatValue(math.Inf(1)))
	case '-', '0', '1', '2', '3', '4', '5', '6', '7', '8', '9':
		if p.allowNaN && c == '-' && p.pos+1 < len(p.src) && p.src[p.pos+1] == 'I' {
			return p.keyword("-Infinity", pure.FloatValue(math.Inf(-1)))
		}
		return p.parseNumber()
	case 0:
		return p.fail("unexpected NULL byte: %s")
	}
	return p.fail("unexpected character: %s")
}

// enter counts an array or object that is not empty.
func (p *jsonParser) enter() bool {
	p.depth++
	if p.maxNesting > 0 && p.depth > p.maxNesting || p.depth > maxDepth {
		p.raise(excError(p.mrb, p.mrb.ExcNew(jsonClass(p.mrb, "NestingError"), fmt.Sprintf("nesting of %d is too deep", p.depth))))
		return false
	}
	return true
}

func (p *jsonParser) parseObject() (pure.Value, bool) {
	start := p.pos
	p.pos++ // '{'
	if !p.skipWS() {
		return pure.NilValue(), false
	}
	h := p.mrb.HashNew()
	if p.peek() == '}' {
		p.pos++
		return p.push(h)
	}
	if !p.enter() {
		return pure.NilValue(), false
	}
	for first := true; ; first = false {
		if !first {
			if !p.skipWS() {
				return pure.NilValue(), false
			}
			if p.trailingComma && p.peek() == '}' {
				break
			}
		}
		if p.peek() != '"' {
			if first {
				return p.fail("expected object key, got %s")
			}
			return p.fail("expected object key, got: %s")
		}
		kb, ok := p.parseStringBytes()
		if !ok {
			return pure.NilValue(), false
		}
		var key pure.Value
		if p.symbolize {
			key = pure.SymbolValue(p.mrb.Intern(string(kb)))
		} else {
			key = p.mrb.StrNewOwned(kb)
		}
		if p.hooks {
			if key, ok = p.push(key); !ok {
				return pure.NilValue(), false
			}
		}
		if !p.skipWS() {
			return pure.NilValue(), false
		}
		if p.peek() != ':' {
			if first {
				return p.fail("expected ':' after object key")
			}
			return p.fail("expected ':' after object key, got: %s")
		}
		p.pos++
		val, ok := p.parseValue()
		if !ok {
			return pure.NilValue(), false
		}
		if p.noDuplicates && p.mrb.HashKeyP(h, key) {
			s, err := p.mrb.Funcall(key, "inspect")
			if err != nil {
				return p.raise(err)
			}
			p.pos = start
			return p.failWith("duplicate key " + s.String())
		}
		p.mrb.HashSet(h, key, val)
		if !p.skipWS() {
			return pure.NilValue(), false
		}
		c := p.peek()
		if c == ',' {
			p.pos++
			continue
		}
		if c != '}' {
			return p.fail("expected ',' or '}' after object value, got: %s")
		}
		break
	}
	p.pos++
	p.depth--
	return p.push(h)
}

func (p *jsonParser) parseArray() (pure.Value, bool) {
	p.pos++ // '['
	if !p.skipWS() {
		return pure.NilValue(), false
	}
	if p.peek() == ']' {
		p.pos++
		return p.push(p.mrb.AryNew())
	}
	if !p.enter() {
		return pure.NilValue(), false
	}
	var elems []pure.Value
	for {
		val, ok := p.parseValue()
		if !ok {
			return pure.NilValue(), false
		}
		elems = append(elems, val)
		if !p.skipWS() {
			return pure.NilValue(), false
		}
		c := p.peek()
		if c == ',' {
			p.pos++
			if p.trailingComma {
				if !p.skipWS() {
					return pure.NilValue(), false
				}
				if p.peek() == ']' {
					break
				}
			}
			continue
		}
		if c != ']' {
			return p.fail("expected ',' or ']' after array value")
		}
		break
	}
	p.pos++
	p.depth--
	return p.push(p.mrb.AryNewFrom(elems))
}

func (p *jsonParser) parseStringBytes() ([]byte, bool) {
	p.pos++ // '"'
	start := p.pos
	hasEsc := false
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '"' {
			raw := p.src[start:p.pos]
			if !hasEsc {
				p.pos++
				out := make([]byte, len(raw))
				copy(out, raw)
				return out, true
			}
			end := p.pos
			out, ok := p.unescapeString(raw, start)
			if ok {
				p.pos = end + 1
			}
			return out, ok
		}
		if c == '\\' {
			hasEsc = true
			p.pos += 2
			continue
		}
		if c < 0x20 && !p.controlChars {
			p.fail("invalid ASCII control character in string: %s")
			return nil, false
		}
		p.pos++
	}
	p.fail("unexpected end of input, expected closing \"")
	return nil, false
}

// unescapeString is raw, a string's text at start in the source, unescaped.
func (p *jsonParser) unescapeString(raw []byte, start int) ([]byte, bool) {
	out := make([]byte, 0, len(raw))
	failAt := func(i int, format string) ([]byte, bool) {
		p.pos = start + i
		p.fail(format)
		return nil, false
	}
	const incomplete = "incomplete unicode character escape sequence at %s"
	seg := 0 // the end of the last escape
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c != '\\' {
			out = append(out, c)
			continue
		}
		esc := i
		i++ // never the end: a '"' after a '\' does not close the string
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
			r, ok := parseHex4(raw[i+1:])
			if !ok {
				return failAt(esc, incomplete)
			}
			i += 4
			if r&0xFC00 == 0xD800 {
				if !bytes.HasPrefix(raw[i+1:], []byte(`\u`)) || len(raw) < i+7 {
					return failAt(seg, "incomplete surrogate pair at %s")
				}
				low, ok := parseHex4(raw[i+3:])
				if !ok {
					return failAt(i+1, incomplete)
				}
				if low&0xFC00 != 0xDC00 {
					return failAt(seg, "invalid surrogate pair at %s")
				}
				r = utf16.DecodeRune(r, low)
				i += 6
			}
			if utf16.IsSurrogate(r) { // a low one alone: its three bytes, as json's
				out = append(out, 0xE0|byte(r>>12), 0x80|byte(r>>6)&0x3F, 0x80|byte(r)&0x3F)
			} else {
				out = utf8.AppendRune(out, r)
			}
		default:
			if raw[i] < 0x20 && !p.controlChars {
				if raw[i] == '\n' {
					return failAt(esc, "Invalid unescaped newline character (\\n) in string: %s")
				}
				return failAt(esc, "invalid ASCII control character in string: %s")
			}
			if !p.invalidEscape {
				return failAt(esc, "invalid escape character in string: %s")
			}
			out = append(out, raw[i])
		}
		seg = i + 1
	}
	return out, true
}

func parseHex4(b []byte) (rune, bool) {
	if len(b) < 4 {
		return 0, false
	}
	var r rune
	for _, c := range b[:4] {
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

func (p *jsonParser) digits() int {
	start := p.pos
	for p.pos < len(p.src) && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
		p.pos++
	}
	return p.pos - start
}

func (p *jsonParser) parseNumber() (pure.Value, bool) {
	start := p.pos
	invalid := func() (pure.Value, bool) {
		p.pos = start
		return p.fail("invalid number: %s")
	}
	if p.src[p.pos] == '-' {
		p.pos++
	}
	first := p.peek()
	if n := p.digits(); n == 0 || first == '0' && n > 1 {
		return invalid()
	}
	isFloat := false
	if p.peek() == '.' {
		isFloat = true
		p.pos++
		if p.digits() == 0 {
			return invalid()
		}
	}
	if c := p.peek(); c == 'e' || c == 'E' {
		isFloat = true
		p.pos++
		if c := p.peek(); c == '+' || c == '-' {
			p.pos++
		}
		if p.digits() == 0 {
			return invalid()
		}
	}
	num := string(p.src[start:p.pos])
	if !isFloat {
		if len(num) <= 18 { // an Integer of pure's has 62 bits
			n, _ := strconv.ParseInt(num, 10, 64)
			return p.push(pure.IntValue(n))
		}
		z, _ := new(big.Int).SetString(num, 10)
		return p.push(p.mrb.IntValueBig(z))
	}
	if p.decimal.Truthy() {
		v, err := p.decimalValue(num)
		if err != nil {
			return p.raise(err)
		}
		return p.push(v)
	}
	f, _ := strconv.ParseFloat(num, 64) // out of range: Infinity or 0, as Ruby's
	return p.push(pure.FloatValue(f))
}

// decimalValue makes a decimal_class: with try_convert, new, or the Kernel
// method of its name (BigDecimal).
func (p *jsonParser) decimalValue(num string) (pure.Value, error) {
	mrb, c := p.mrb, p.decimal
	s := mrb.StrNew(num)
	for _, m := range []string{"try_convert", "new"} {
		if mrb.RespondTo(c, mrb.Intern(m)) {
			v, err := mrb.Funcall(c, m, s)
			mrb.GCProtect(v)
			return v, err
		}
	}
	v, err := mrb.Funcall(mrb.KernelModule().Value(), mrb.String(c), s)
	mrb.GCProtect(v)
	return v, err
}
