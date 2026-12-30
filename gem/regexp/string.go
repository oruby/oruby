package regexp

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

//go:embed string_ext.rb
var stringExtRb []byte

func initString(mrb *rt.MrbState) {
	str := mrb.StringClass()
	for _, m := range []struct {
		name, old string
		f         rt.MrbFuncT
	}{{"rindex", "old_rindex", stringRindex}, {"byteindex", "old_byteindex", stringByteindex},
		{"byterindex", "old_byterindex", stringByterindex}} {
		if mrb.RespondTo(mrb.StrNew(""), mrb.Intern(m.name)) {
			str.DefineAlias(m.old, m.name)
		}
		str.DefineMethod(m.name, m.f, mrb.ArgsArg(1, 1))
	}
	// after string_ext.rb (deferred calls run last first)
	defer installStartWith(mrb)
	// core String methods: <internal:> frames pass $~ through to the caller
	defer rb.LoadRuby(mrb, "<internal:regexp/string_ext>", stringExtRb)

	str.DefineMethod("=~", stringMatchEqual, mrb.ArgsReq(1))
	str.DefineMethod("match", stringMatch, mrb.ArgsArg(1, 1)+mrb.ArgsBlock())
	str.DefineMethod("match?", stringIsMatch, mrb.ArgsArg(1, 1))
	str.DefineAlias("old_index", "index")
	str.DefineMethod("index", stringIndex, mrb.ArgsArg(1, 1))
	str.DefineAlias("old_sub", "sub")
	str.DefineMethod("sub", stringSub, mrb.ArgsArg(1, 1)+mrb.ArgsBlock())
	str.DefineMethod("sub!", stringSubBang, mrb.ArgsArg(1, 1)+mrb.ArgsBlock())
	str.DefineAlias("old_gsub", "gsub")
	str.DefineMethod("gsub", stringGsub, mrb.ArgsArg(1, 1)+mrb.ArgsBlock())
	str.DefineMethod("gsub!", stringGsubBang, mrb.ArgsArg(1, 1)+mrb.ArgsBlock())
	str.DefineMethod("scan", stringScan, mrb.ArgsReq(1)+mrb.ArgsBlock())
	str.DefineAlias("old_slice", "slice")
	str.DefineMethod("slice", stringSlice, mrb.ArgsArg(1, 1))
	str.DefineAlias("old_aref", "[]")
	str.DefineMethod("[]", stringAref, mrb.ArgsArg(1, 1))
	str.DefineAlias("old_split", "split")
	str.DefineMethod("split", stringSplit, mrb.ArgsOpt(2)+mrb.ArgsBlock())
}

// literalCache keeps compiled patterns for String arguments of sub/gsub/scan,
// which match literally.
type literalKey struct{ source, encoding string }

var literalCache sync.Map // literalKey -> *Regexp

// getRegexp returns the pattern of a Regexp argument; a String argument
// matches literally (as in sub, gsub, scan, index, split).
func getRegexp(mrb *rt.MrbState, value rt.Value) *Regexp {
	switch value.Type() {
	case rt.MrbTTCData:
		if reg, ok := mrb.Data(value).(*Regexp); ok {
			return reg
		}
	case rt.MrbTTString:
		s := rstrRO(value)
		key := literalKey{source: s}
		if !isASCII(s) {
			key.encoding = regexpSubjectEncoding(mrb, value)
		}
		if r, ok := literalCache.Load(key); ok {
			return r.(*Regexp)
		}
		s = rstr(value)
		key.source = s
		normalized := newRegexpText(s, key.encoding).text
		pattern := QuoteMeta(normalized)
		source := pattern
		if normalized != s {
			source = quoteRegexp(s, japaneseRegexpEncoding(mrb, strEnc(mrb, value)))
		}
		r, err := compileRubySource(source, pattern, key.encoding, 0)
		if err != nil {
			return nil
		}
		if normalized != s {
			r.pattern, r.source, r.enc = pattern, source, key.encoding
		}
		literalCache.Store(key, r)
		return r
	}
	return nil
}

func strOrNil(mrb *rt.MrbState, s *string) rt.MrbValue {
	if s == nil {
		return mrb.NilValue()
	}
	return mrb.StrNew(*s)
}

// stringSplit is String#split, a port of MRI's rb_str_split_m: awk mode
// (nil or " ": runs of ASCII whitespace, leading ones skipped), chars mode
// (""), a String or a Regexp; limit > 0 caps the pieces, limit 0 drops
// trailing empty strings, a negative one keeps them; with a block each
// piece is yielded and self returned. The pieces are Strings (not of a
// subclass) in self's encoding.
func stringSplit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithIterBlock()
	if args.Len() > 2 {
		return mrb.ArgnumError(args.Len(), 0, 2)
	}
	pattern := args.Item(0)

	lim := 0
	hasLimit := false
	if args.Len() == 2 {
		n, err := splitLimit(mrb, args.Item(1))
		if err != nil {
			return mrb.RaiseError(err)
		}
		lim = n
		hasLimit = lim > 0
	}

	// self's encoding, for the pieces (UTF-8 strings need nothing)
	var enc rt.MrbValue
	isUTF8 := true
	if rt.StrEncoded(self) {
		if e, err := rt.Funcall(mrb, self, "encoding"); err == nil {
			enc, isUTF8 = e, false
		}
	}
	charEnc := ""
	if !isUTF8 {
		charEnc = regexpSubjectEncoding(mrb, self)
	}
	unit := 0 // the least a character takes in UTF-16 and UTF-32
	switch {
	case strings.HasPrefix(charEnc, "UTF-16"):
		unit = 2
	case strings.HasPrefix(charEnc, "UTF-32"):
		unit = 4
	}
	legacy := unit > 0 || legacyRegexpEncoding(charEnc) // characters of more than a byte
	s := rstr(self)
	withBlock := !block.IsNil()
	result := mrb.AryNew()

	emitVal := func(v rt.Value) {
		if withBlock {
			if _, err := rt.Yield1(mrb, block, v); err != nil {
				mrb.RaiseError(err)
			}
		} else {
			mrb.AryPush(result, v)
		}
	}
	emit := func(piece string) {
		v := mrb.StrNew(piece)
		if !isUTF8 {
			_, _ = rt.Funcall(mrb, v, "force_encoding", enc.Value())
		}
		emitVal(v)
	}
	emitSub := func(beg, n int) {
		if rt.Pure || isUTF8 {
			if v, err := mrb.StrByteSubseq(self, beg, n); err == nil {
				emitVal(v)
				return
			}
		}
		emit(s[beg : beg+n])
	}
	done := func() rt.MrbValue {
		if withBlock {
			return self
		}
		return result
	}

	if hasLimit && lim == 1 {
		if len(s) > 0 {
			emitSub(0, len(s))
		}
		return done()
	}

	// MRI's split_string: with limit 0 empty pieces wait for a non-empty
	// one (trailing ones are dropped)
	emptyCount := -1
	if !hasLimit && lim == 0 {
		emptyCount = 0
	}
	push := func(beg, n int) {
		if emptyCount >= 0 && n == 0 {
			emptyCount++
			return
		}
		for ; emptyCount > 0; emptyCount-- {
			emit("")
		}
		emitSub(beg, n)
	}
	brokenErr := func() rt.MrbValue {
		name := "UTF-8"
		if !isUTF8 {
			name = encName(mrb, enc.Value())
		}
		return mrb.EArgumentError().Raise("invalid byte sequence in " + name)
	}
	valid := func(str rt.Value, utf8Str bool) bool {
		if utf8Str {
			return utf8.ValidString(mrb.String(str))
		}
		v, err := rt.Funcall(mrb, str, "valid_encoding?")
		return err != nil || v.Bool()
	}
	charLen := func(i int) int {
		if unit > 0 {
			n := unit
			if lead := i + strings.IndexByte("BL", charEnc[len(charEnc)-2]); unit == 2 && lead < len(s) && s[lead]&0xfc == 0xd8 {
				n = 4 // a surrogate pair
			}
			return min(n, len(s)-i)
		}
		if legacy {
			return encodedWidth(s[i:], charEnc)
		}
		if !isUTF8 {
			return 1
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		return n
	}

	// the pattern: $; when none is given
	if pattern.IsNil() {
		if fs := mrb.GetGV("$;"); !fs.IsNil() {
			// MRI: a deprecation warning, through Kernel#warn
			if mrb.ObjectClass().ConstDefinedAt("Warning") {
				w := rt.ConstGet(mrb, mrb.ObjectClass(), mrb.Intern("Warning"))
				if on, err := rt.Funcall(mrb, w, "[]", mrb.SymbolValue(mrb.Intern("deprecated"))); err == nil && on.Bool() {
					_, _ = rt.Funcall(mrb, mrb.KernelModule().Value(), "warn", mrb.StrNew("warning: $; is set to non-nil value"))
				}
			}
			pattern = fs
		}
	}
	if exc := patternCompat(mrb, self, pattern); exc != nil {
		return exc
	}
	var re *Regexp
	mode := "awk"
	spat := ""
	if !pattern.IsNil() {
		if r, ok := mrb.Data(pattern).(*Regexp); ok && pattern.Type() == rt.MrbTTCData {
			re, mode = r, "regexp"
		} else {
			if !pattern.IsString() {
				p, found, err := rt.CheckFuncall(mrb, pattern, "to_str")
				if err != nil {
					return mrb.RaiseError(err)
				}
				if !found {
					return mrb.ETypeError().Raisef("wrong argument type %s (expected Regexp)", mrb.ClassName(mrb.ObjClass(pattern)))
				}
				pattern = p.Value()
			}
			spat = mrb.String(pattern)
			switch spat {
			case " ":
				mode = "awk"
			case "":
				mode = "chars"
			default:
				mode = "string"
			}
		}
	}
	if mode != "awk" && !valid(self, isUTF8) {
		return brokenErr()
	}

	beg, i := 0, 1
	switch mode {
	case "awk":
		if !valid(self, isUTF8) {
			return brokenErr()
		}
		skip := true
		end := 0
		for p := 0; p < len(s); {
			c := s[p]
			n := 1
			if c >= 0x80 {
				n = charLen(p)
			}
			p += n
			space := n == 1 && (c == ' ' || (c >= '\t' && c <= '\r'))
			if skip {
				if space {
					beg = p
				} else {
					end = p
					skip = false
					if hasLimit && lim <= i {
						break
					}
				}
			} else if space {
				push(beg, end-beg)
				skip = true
				beg = p
				if hasLimit {
					i++
				}
			} else {
				end = p
			}
		}
	case "chars":
		for beg < len(s) {
			n := charLen(beg)
			push(beg, n)
			beg += n
			if hasLimit {
				i++
				if lim <= i {
					break
				}
			}
		}
	case "string":
		if pv := pattern; !valid(pv, isUTF8) || (isUTF8 && !utf8.ValidString(spat)) {
			return brokenErr()
		}
		p, char := 0, 0
		for p < len(s) {
			k := strings.Index(s[p:], spat)
			if k < 0 {
				break
			}
			at := p + k
			if legacy {
				for char < at {
					char += charLen(char)
				}
				if char > at {
					p = char
					continue
				}
			}
			// a match inside a character does not count
			if isUTF8 && at < len(s) && !utf8.RuneStart(s[at]) {
				p = at + 1
				continue
			}
			push(beg, at-beg)
			p = at + len(spat)
			beg = p
			if hasLimit {
				i++
				if lim <= i {
					break
				}
			}
		}
	case "regexp":
		start := 0
		lastNull := false
		enc := regexpSubjectEncoding(mrb, self)
		input := re.regexpText(s, enc)
		deadline := re.deadline()
		for {
			if start > len(s) {
				break
			}
			m, err := re.findText(input, start, &deadline)
			if err != nil {
				return raiseTimeout(mrb, err)
			}
			if m == nil {
				break
			}
			end := m[0]
			if start == end && m[0] == m[1] {
				if len(s) == 0 {
					// MRI: an empty string splits into nothing
					break
				} else if lastNull {
					push(beg, start-beg)
					beg = start
				} else {
					if start == len(s) {
						start++
					} else {
						start += charLen(start)
					}
					lastNull = true
					continue
				}
			} else {
				push(beg, end-beg)
				beg = m[1]
				start = m[1]
			}
			lastNull = false
			for g := 2; g+1 < len(m); g += 2 {
				if m[g] < 0 {
					continue // a group that did not take part
				}
				push(m[g], m[g+1]-m[g])
			}
			if hasLimit {
				i++
				if lim <= i {
					break
				}
			}
			if start > len(s) {
				break
			}
		}
	}
	if len(s) > 0 && (hasLimit || len(s) > beg || lim < 0) {
		if beg > len(s) {
			beg = len(s)
		}
		push(beg, len(s)-beg)
	}
	return done()
}

// splitLimit is NUM2INT of the limit
func splitLimit(mrb *rt.MrbState, v rt.Value) (int, error) {
	var n int64
	switch {
	case v.IsInteger():
		n = v.Int64()
	case v.Type() == rt.MrbTTFloat:
		n = int64(v.Float64())
	case v.IsNil():
		return 0, rt.ETypeError("no implicit conversion from nil to integer")
	case mrb.RespondTo(v, mrb.Intern("to_int")):
		r, err := rt.Funcall(mrb, v, "to_int")
		if err != nil {
			return 0, err
		}
		if !r.IsInteger() {
			return 0, rt.ETypeError("can't convert %s to Integer", mrb.ClassName(mrb.ObjClass(v)))
		}
		n = r.Int64()
	default:
		return 0, rt.ETypeError("no implicit conversion of %s into Integer", mrb.ClassName(mrb.ObjClass(v)))
	}
	if v.Type() == rt.MrbTTBigInt || n > 2147483647 || n < -2147483648 {
		size := "big"
		if n < 0 {
			size = "small"
		}
		return 0, rt.ERangeError("integer %d too %s to convert to 'int'", n, size)
	}
	return int(n), nil
}

func stringSlice(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return sliceWith(mrb, self, "old_slice")
}

func stringAref(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return sliceWith(mrb, self, "old_aref")
}

// sliceWith implements String#slice / String#[] for Regexp arguments and
// delegates other argument types to the original method
func sliceWith(mrb *rt.MrbState, self rt.Value, old string) rt.MrbValue {
	args := mrb.GetArgs()
	pattern := args.Item(0)
	if pattern.Type() != rt.MrbTTCData {
		if args.Len() == 2 && pattern.Type() == rt.MrbTTFixnum && args.Item(1).Type() == rt.MrbTTFixnum {
			if self.Type() == rt.MrbTTString && !rt.StrEncoded(self) {
				s := rstrRO(self)
				if strASCII(mrb, self, s) {
					nc := len(s)
					i := int(pattern.Int())
					if i < 0 {
						i += nc
					}
					n := int(args.Item(1).Int())
					if i < 0 || i > nc || n < 0 {
						return mrb.NilValue()
					}
					if i+n > nc {
						n = nc - i
					}
					return mrb.StrNew(s[i : i+n])
				}
			}
		}
		if args.Len() == 1 {
			return mrb.Call(self, old, pattern)
		}
		return mrb.Call(self, old, args.Item(0), args.Item(1))
	}
	r, ok := mrb.Data(pattern).(*Regexp)
	if !ok {
		if args.Len() == 1 {
			return mrb.Call(self, old, pattern)
		}
		return mrb.Call(self, old, args.Item(0), args.Item(1))
	}
	hasCap := args.Len() > 1
	capture := args.ItemDef(1, mrb.NilValue())
	if hasCap {
		switch capture.Type() {
		case rt.MrbTTFixnum, rt.MrbTTString, rt.MrbTTSymbol:
		default:
			if !capture.IsNil() && mrb.RespondTo(capture, mrb.Intern("to_int")) {
				toI, err := rt.Funcall(mrb, capture, "to_int")
				if err != nil {
					return mrb.RaiseError(err)
				}
				if toI.Type() != rt.MrbTTFixnum {
					cname := mrb.ClassName(mrb.ObjClass(capture))
					return mrb.ETypeError().Raisef("can't convert %s into Integer (%s#to_int gives %s)", cname, cname, mrb.ClassName(mrb.ObjClass(toI.Value())))
				}
				capture = toI.Value()
			} else {
				return mrb.ETypeError().Raisef("no implicit conversion of %s into Integer", mrb.ClassName(mrb.ObjClass(capture)))
			}
		}
	}
	matchData := doMatch(mrb, r, rstr(self), 0, regexpSubjectEncoding(mrb, self))
	if matchData.Value().Type() != rt.MrbTTCData {
		return matchData
	}
	m := matchDataOf(mrb, matchData.Value())
	m.enc = encName(mrb, strEnc(mrb, self))
	if !hasCap {
		return mdGroup(mrb, m, 0)
	}
	if capture.Type() == rt.MrbTTFixnum {
		i := rt.MrbFixnum(capture)
		if i < 0 && i+m.Size() <= 0 {
			return mrb.NilValue()
		}
	}
	return matchDataGetIndex(mrb, m, capture.Value())
}

// expandReplacement expands \0 \& \1..\N \k<name> \` \' \\ in replace
// A \k<name> of a group the pattern does not have is MRI's IndexError, one
// with no closing > its RuntimeError: bad is the error, in Ruby.
func expandReplacement(mrb *rt.MrbState, replace string, m *MatchData) (out string, bad rt.MrbValue) {
	if !strings.Contains(replace, "\\") {
		return replace, nil
	}
	var b strings.Builder
	for i := 0; i < len(replace); i++ {
		c := replace[i]
		if c != '\\' || i+1 >= len(replace) {
			b.WriteByte(c)
			continue
		}
		n := replace[i+1]
		switch {
		case n >= '0' && n <= '9':
			// one digit, as MRI's rb_reg_regsub (\10 is \1 then "0"); with
			// named groups the numbered ones are not captures
			k := int(n - '0')
			if k == 0 || !m.hasNames() {
				if v, isNil := m.toString(k); !isNil {
					b.WriteString(v)
				}
			}
			i++
		case n == '&':
			v, _ := m.toString(0)
			b.WriteString(v)
			i++
		case n == '`':
			b.WriteString(m.PreMatch())
			i++
		case n == '\'':
			b.WriteString(m.PostMatch())
			i++
		case n == '+':
			for g := m.Size() - 1; g > 0; g-- {
				if v, isNil := m.toString(g); !isNil {
					b.WriteString(v)
					break
				}
			}
			i++
		case n == '\\':
			b.WriteByte('\\')
			i++
		case n == 'k' && i+2 < len(replace) && replace[i+2] == '<':
			end := strings.IndexByte(replace[i+3:], '>')
			if end < 0 {
				return "", mrb.ERuntimeError().Raise("invalid group name reference format")
			}
			name := replace[i+3 : i+3+end]
			found := false
			for g, nm := range m.names {
				if g > 0 && nm == name {
					found = true
					if v, isNil := m.toString(g); !isNil {
						b.WriteString(v)
					}
				}
			}
			if !found {
				return "", mrb.Raisef(mrb.ClassGet("IndexError"), "undefined group name reference: %s", name)
			}
			i += 3 + end
		default:
			b.WriteByte(c)
		}
	}
	return b.String(), nil
}

// replacer produces the replacement for one match and its encoding (Nil
// for UTF-8), or an exception value
type replacer func(md rt.Value, m *MatchData) (string, rt.Value, rt.MrbValue)

// strEnc is v's Encoding, Nil for UTF-8 (the common case, without a call)
func strEnc(mrb *rt.MrbState, v rt.Value) rt.Value {
	if rt.StrEncoded(v) {
		if e, err := rt.Funcall(mrb, v, "encoding"); err == nil {
			return e.Value()
		}
	}
	return rt.Nil
}

// encBuf assembles a substitution as MRI's rb_enc_cr_str_buf_cat: an
// ASCII-only piece keeps the encoding, a piece in another encoding turns an
// ASCII-only result into that one and is an Encoding::CompatibilityError
// otherwise
type encBuf struct {
	b     strings.Builder
	enc   rt.Value // Nil: UTF-8
	ascii bool
}

func sameEnc(a, b rt.Value) bool {
	if a.IsNil() || b.IsNil() {
		return a.IsNil() == b.IsNil()
	}
	return a.Pointer() == b.Pointer()
}

func encName(mrb *rt.MrbState, e rt.Value) string {
	if e.IsNil() {
		return "UTF-8"
	}
	name := mrb.String(mrb.Call(e, "to_s"))
	if name == "BINARY" {
		return "ASCII-8BIT"
	}
	return name
}

// encLabel names an encoding in an error, as MRI 4.1's rb_enc_inspect_name:
// BINARY (ASCII-8BIT) for the binary one
func encLabel(mrb *rt.MrbState, e rt.Value) string {
	if n := encName(mrb, e); n != "ASCII-8BIT" {
		return n
	}
	return "BINARY (ASCII-8BIT)"
}

func (e *encBuf) add(mrb *rt.MrbState, s string, enc rt.Value) rt.MrbValue {
	if len(s) == 0 {
		return nil
	}
	sa := isASCII(s)
	if !sa && !sameEnc(e.enc, enc) {
		if !e.ascii {
			return mrb.Raisef(mrb.ClassGetUnder(mrb.EncodingClass(), "CompatibilityError"),
				"incompatible character encodings: %s and %s", encLabel(mrb, e.enc), encLabel(mrb, enc))
		}
		e.enc = enc
	}
	e.ascii = e.ascii && sa
	e.b.WriteString(s)
	return nil
}

// patternCompat is the Encoding::CompatibilityError of a String pattern that
// self cannot hold, nil if it can. core_ext checks it with cgo.
func patternCompat(mrb *rt.MrbState, self, pattern rt.Value) rt.MrbValue {
	if !rt.Pure || !pattern.IsString() || !rt.StrEncoded(self) && !rt.StrEncoded(pattern) {
		return nil
	}
	v, err := rt.Funcall(mrb, mrb.EncodingClass().Value(), "compatible?", self, pattern)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if v.IsNil() {
		return mrb.Raisef(mrb.ClassGetUnder(mrb.EncodingClass(), "CompatibilityError"),
			"incompatible character encodings: %s and %s", encLabel(mrb, strEnc(mrb, self)), encLabel(mrb, strEnc(mrb, pattern)))
	}
	return nil
}

// implicitStr is MRI's rb_str_to_str: a String, or #to_str's String
func implicitStr(mrb *rt.MrbState, v rt.Value) (rt.Value, rt.MrbValue) {
	if v.Type() == rt.MrbTTString {
		return v, nil
	}
	cname := mrb.ClassName(mrb.ObjClass(v))
	if v.IsNil() {
		cname = "nil"
	}
	r, found, err := rt.CheckFuncall(mrb, v, "to_str")
	if err != nil {
		return rt.Nil, mrb.RaiseError(err)
	}
	if !found {
		return rt.Nil, mrb.ETypeError().Raisef("no implicit conversion of %s into String", cname)
	}
	if r.Type() != rt.MrbTTString {
		return rt.Nil, mrb.ETypeError().Raisef("can't convert %s into String (%s#to_str gives %s)", cname, cname, mrb.ClassName(mrb.ObjClass(r.Value())))
	}
	return r.Value(), nil
}

// valueEnc: a non-ASCII replacement's encoding
func valueEnc(mrb *rt.MrbState, v rt.Value, s string) rt.Value {
	if isASCII(s) {
		return rt.Nil
	}
	return strEnc(mrb, v)
}

// matchStr is the matched text a block or Hash gets: in self's encoding, as
// MRI's rb_reg_nth_match makes it (a BINARY subject's match is BINARY)
func matchStr(mrb *rt.MrbState, m *MatchData, selfEnc rt.Value) rt.Value {
	v := mrb.StrNew(m.ToS())
	if !selfEnc.IsNil() {
		_, _ = rt.Funcall(mrb, v, "force_encoding", selfEnc)
	}
	return v
}

// needsMatch: the replacer looks at each match's MatchData (a block sees $~)
func needsMatch(replace, block rt.Value) bool {
	return !block.IsNil() || replace.Type() == rt.MrbTTHash
}

func makeReplacer(mrb *rt.MrbState, self, replace, block, selfEnc rt.Value) (replacer, rt.MrbValue) {
	switch {
	case !block.IsNil():
		size := mrb.Call(self, "bytesize").Int()
		return func(md rt.Value, m *MatchData) (string, rt.Value, rt.MrbValue) {
			setLastMatch(mrb, md)
			ret, err := rt.Yield1(mrb, block, matchStr(mrb, m, selfEnc))
			if err != nil {
				return "", rt.Nil, mrb.RaiseError(err)
			}
			if mrb.HasExc() {
				return "", rt.Nil, ret
			}
			// MRI's str_mod_check: the block may not resize self
			if int64(len(rstrRO(self))) != int64(size) {
				return "", rt.Nil, mrb.ERuntimeError().Raisef("string modified")
			}
			if ret.Type() != rt.MrbTTString {
				ret = mrb.Call(ret, "to_s")
			}
			str := rstrRO(ret)
			if isASCII(str) && !rt.StrBinary(ret.Value()) {
				return str, selfEnc, nil
			}
			str = mrb.String(ret)
			return str, valueEnc(mrb, ret, str), nil
		}, nil
	case replace.Type() == rt.MrbTTHash:
		return func(md rt.Value, m *MatchData) (string, rt.Value, rt.MrbValue) {
			v := mrb.Call(replace, "[]", matchStr(mrb, m, selfEnc))
			if v.IsNil() {
				return "", rt.Nil, nil
			}
			if v.Type() != rt.MrbTTString {
				v = mrb.Call(v, "to_s")
			}
			str := mrb.String(v)
			return str, valueEnc(mrb, v, str), nil
		}, nil
	default:
		rs, exc := implicitStr(mrb, replace)
		if exc != nil {
			return nil, exc
		}
		// read in place: rs is the caller's argument for the whole call and
		// no Ruby code runs while the template is expanded
		str := rstrRO(rs)
		// an ASCII-only template's non-ASCII comes from self's captures
		enc := selfEnc
		if !isASCII(str) {
			enc = strEnc(mrb, rs)
		}
		return func(md rt.Value, m *MatchData) (string, rt.Value, rt.MrbValue) {
			out, bad := expandReplacement(mrb, str, m)
			if bad != nil {
				return "", rt.Nil, bad
			}
			return out, enc, nil
		}, nil
	}
}

// substMatches finds the first (all=false) or every match of re in s.
func substMatches(re *Regexp, s string, all bool, enc string) ([][]int, error) {
	if all {
		return re.findAll(s, enc)
	}
	m, err := re.findErr(s, 0, enc)
	if m == nil || err != nil {
		return nil, err
	}
	return [][]int{m}, nil
}

// substitute replaces matches, those of re in s.
func substitute(mrb *rt.MrbState, re *Regexp, s string, matches [][]int, rep replacer, selfEnc rt.Value, eachMatch bool) (rt.MrbValue, rt.MrbValue) {
	enc := encName(mrb, selfEnc)
	b := encBuf{enc: selfEnc, ascii: true}
	if len(matches) == 0 {
		setLastMatch(mrb, mrb.NilValue())
		b.add(mrb, s, selfEnc)
		return b.result(mrb), nil
	}
	last := 0
	md := rt.Nil
	var data *MatchData
	for _, m := range matches {
		data = NewMatchData(re, s, m, 0)
		data.enc = enc
		// a MatchData object for each match only when the replacement sees
		// it; $~ is the last one
		if eachMatch {
			md = mrb.DataWrapInterface(mrb.ClassGetID(mrb.Intern("MatchData")), data).Value()
		}
		repl, enc, exc := rep(md, data)
		if exc != nil {
			return nil, exc
		}
		if exc := b.add(mrb, s[last:m[0]], selfEnc); exc != nil {
			return nil, exc
		}
		if exc := b.add(mrb, repl, enc); exc != nil {
			return nil, exc
		}
		last = m[1]
	}
	if exc := b.add(mrb, s[last:], selfEnc); exc != nil {
		return nil, exc
	}
	if !eachMatch {
		md = mrb.DataWrapInterface(mrb.ClassGetID(mrb.Intern("MatchData")), data).Value()
	}
	setLastMatch(mrb, md)
	return b.result(mrb), nil
}

// result is the String, in the encoding reached
func (e *encBuf) result(mrb *rt.MrbState) rt.MrbValue {
	v := mrb.StrNew(e.b.String())
	if !e.enc.IsNil() {
		_, _ = rt.Funcall(mrb, v, "force_encoding", e.enc)
	}
	return v
}

func doSubst(mrb *rt.MrbState, self rt.Value, all bool, name string) (rt.MrbValue, bool) {
	args, block := mrb.GetArgsWithIterBlock()
	pattern := args.Item(0)
	replace := args.ItemDef(1, mrb.NilValue()).Value()
	nargs := args.Len()
	if nargs == 1 {
		// gsub(re, "a" => "b"): mruby passes a brace-less hash as keywords
		if kw := mrb.KeywordArgs().Value(); !kw.IsNil() && !mrb.Call(kw, "empty?").Bool() {
			replace, nargs = kw, 2
		}
	}
	r := getRegexp(mrb, pattern)
	if r == nil && !pattern.IsString() {
		// MRI's get_pat_quoted: a pattern other than a Regexp is a String
		// by #to_str
		p, found, err := rt.CheckFuncall(mrb, pattern, "to_str")
		if err != nil {
			return mrb.RaiseError(err), false
		}
		if !found {
			return mrb.ETypeError().Raisef("wrong argument type %s (expected Regexp)", mrb.ClassName(mrb.ObjClass(pattern))), false
		}
		if p.Type() != rt.MrbTTString {
			return mrb.ETypeError().Raisef("wrong argument type %s (expected Regexp)", mrb.ClassName(mrb.ObjClass(pattern))), false
		}
		pattern = p.Value()
		r = getRegexp(mrb, pattern)
	}
	if r == nil {
		old := "old_sub"
		if all {
			old = "old_gsub"
		}
		ret, _ := rt.FuncallWithBlock(mrb, self, old, pattern, replace, block)
		return ret, false
	}
	if rt.StrBinary(self) && mrb.RespondTo(self, mrb.Intern("valid_encoding?")) || !rt.StrBinary(self) && !utf8.ValidString(rstrRO(self)) {
		if valid := mrb.Call(self, "valid_encoding?"); !valid.IsNil() && !valid.Bool() {
			enc := mrb.Call(self, "encoding")
			encName := "UTF-8"
			if !enc.IsNil() {
				if nameVal := mrb.Call(enc, "name"); !nameVal.IsNil() && nameVal.IsString() {
					encName = nameVal.String()
				} else {
					encName = mrb.String(enc)
				}
			}
			return mrb.Raise(mrb.EArgumentError(), "invalid byte sequence in "+encName), false
		}
	}
	if block.IsNil() && nargs < 2 {
		if all {
			// an enumerator without a size, as MRI
			e := mrb.Call(self, "to_enum", mrb.Intern(name), pattern)
			// a size block that answers nil (a nil one means "none set")
			_ = mrb.IVSet(e, mrb.Intern("@size_block"), mrb.ProcNewCFunc(func(*rt.MrbState, rt.Value) rt.MrbValue { return rt.Nil }).Value())
			return e, false
		}
		return mrb.Raise(mrb.EArgumentError(), "wrong number of arguments (given 1, expected 2)"), false
	}
	blk := block.Value()
	if !block.IsNil() && nargs >= 2 {
		blk = mrb.NilValue()
	}
	selfEnc := strEnc(mrb, self)
	eachMatch := needsMatch(replace, blk)
	if bang := strings.HasSuffix(name, "!"); bang && (eachMatch || replace.Type() == rt.MrbTTString) {
		// sub!/gsub! mostly find nothing (the inflector tries rule after
		// rule): look in place first, no Ruby code runs meanwhile. A
		// replacement to convert with #to_str is converted before the search.
		matches, err := substMatches(r, rstrRO(self), all, encName(mrb, selfEnc))
		if err != nil {
			return raiseTimeout(mrb, err), false
		}
		if len(matches) == 0 {
			setLastMatch(mrb, mrb.NilValue())
			return mrb.NilValue(), false
		}
		s := rstr(self)
		rep, exc := makeReplacer(mrb, self, replace, blk, selfEnc)
		if exc != nil {
			return exc, false
		}
		res, exc := substitute(mrb, r, s, matches, rep, selfEnc, eachMatch)
		if exc != nil {
			return exc, false
		}
		return res, true
	}
	rep, exc := makeReplacer(mrb, self, replace, blk, selfEnc)
	if exc != nil {
		return exc, false
	}
	s := rstr(self)
	matches, err := substMatches(r, s, all, encName(mrb, selfEnc))
	if err != nil {
		return raiseTimeout(mrb, err), false
	}
	res, exc := substitute(mrb, r, s, matches, rep, selfEnc, eachMatch)
	if exc != nil {
		return exc, false
	}
	return res, len(matches) > 0
}

func stringSub(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithIterBlock()
	if block.IsNil() && args.Len() == 2 && self.Type() == rt.MrbTTString {
		patV, replV := args.Item(0), args.Item(1)
		if patV.Type() == rt.MrbTTString && replV.Type() == rt.MrbTTString &&
			!rt.StrEncoded(self) && !rt.StrEncoded(patV) && !rt.StrEncoded(replV) {
			s, pat, repl := rstrRO(self), rstrRO(patV), rstrRO(replV)
			if strASCII(mrb, self, s) && isASCII(pat) && isASCII(repl) && strings.IndexByte(repl, '\\') < 0 {
				idx := strings.Index(s, pat)
				if idx < 0 {
					setLastMatch(mrb, mrb.NilValue())
					return mrb.StrNew(s)
				}
				if re := getRegexp(mrb, patV); re != nil {
					data := NewMatchData(re, s, []int{idx, idx + len(pat)}, 0)
					data.enc = "UTF-8"
					md := mrb.DataWrapInterface(mrb.ClassGetID(mrb.Intern("MatchData")), data).Value()
					setLastMatch(mrb, md)
					buf := make([]byte, 0, len(s)-len(pat)+len(repl))
					buf = append(buf, s[:idx]...)
					buf = append(buf, repl...)
					buf = append(buf, s[idx+len(pat):]...)
					return mrb.StrNew(string(buf))
				}
			}
		}
	}
	res, _ := doSubst(mrb, self, false, "sub")
	return res
}

func stringSubBang(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	res, modified := doSubst(mrb, self, false, "sub!")
	if mrb.HasExc() {
		return res
	}
	if !modified {
		return mrb.NilValue()
	}
	mrb.Call(self, "replace", res)
	// replace keeps mruby's binary flag, not the encoding
	if enc := strEnc(mrb, res.Value()); !sameEnc(enc, strEnc(mrb, self)) || !enc.IsNil() {
		if enc.IsNil() {
			enc = mrb.Call(mrb.EncodingClass().Value(), "find", mrb.StrNew("UTF-8")).Value()
		}
		_, _ = rt.Funcall(mrb, self, "force_encoding", enc)
	}
	return self
}

func stringGsub(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	res, _ := doSubst(mrb, self, true, "gsub")
	return res
}

func stringGsubBang(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	res, modified := doSubst(mrb, self, true, "gsub!")
	if mrb.HasExc() {
		return res
	}
	if !modified {
		if res.Value().Type() != rt.MrbTTString {
			return res // enumerator
		}
		return mrb.NilValue()
	}
	mrb.Call(self, "replace", res)
	// replace keeps mruby's binary flag, not the encoding
	if enc := strEnc(mrb, res.Value()); !sameEnc(enc, strEnc(mrb, self)) || !enc.IsNil() {
		if enc.IsNil() {
			enc = mrb.Call(mrb.EncodingClass().Value(), "find", mrb.StrNew("UTF-8")).Value()
		}
		_, _ = rt.Funcall(mrb, self, "force_encoding", enc)
	}
	return self
}

// patternRegexp converts the argument of match/match?: a String is compiled
// as a regexp (not escaped)
func patternRegexp(mrb *rt.MrbState, v rt.Value) (*Regexp, rt.Value, rt.MrbValue) {
	if r, ok := mrb.Data(v).(*Regexp); ok && v.Type() == rt.MrbTTCData {
		return r, v, nil
	}
	if v.Type() == rt.MrbTTString {
		obj, err := mrb.ObjNew(mrb.ClassGet("Regexp"), v)
		if err != nil {
			return nil, rt.Nil, mrb.RaiseError(err)
		}
		return mrb.Data(obj.Value()).(*Regexp), obj.Value(), nil
	}
	return nil, rt.Nil, mrb.ETypeError().Raisef("wrong argument type %s (expected Regexp)", mrb.ClassName(mrb.ObjClass(v)))
}

func stringIsMatch(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	re, reValue, exc := patternRegexp(mrb, args.Item(0))
	if exc != nil {
		return exc
	}
	enc, ok := matchEncoding(mrb, reValue, self)
	if !ok {
		return mrb.Exc().Value()
	}
	s := rstrRO(self)
	pos, ok := regexpByteIndexVal(mrb, self, s, rt.MrbFixnum(args.ItemDef(1, rt.MrbFixnumValue(0))), enc)
	if !ok {
		return rt.False
	}
	matched, err := re.matches(s, pos, enc)
	if err != nil {
		return raiseTimeout(mrb, err)
	}
	return mrb.BoolValue(matched)
}

func stringMatch(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithIterBlock()
	re, reValue, exc := patternRegexp(mrb, args.Item(0))
	if exc != nil {
		return exc
	}
	// a Regexp subclass: its own #match (rb_str_match_m calls it)
	if args.Item(0).Type() == rt.MrbTTCData && mrb.ObjClass(reValue).Value().Pointer() != mrb.ClassGet("Regexp").Value().Pointer() {
		vals := []interface{}{self}
		if args.Len() > 1 {
			vals = append(vals, args.Item(1))
		}
		if !block.IsNil() {
			vals = append(vals, block)
		}
		v, err := rt.FuncallWithBlock(mrb, reValue, "match", vals...)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	if !matchCheck(mrb, reValue, self) {
		return mrb.Exc().Value()
	}
	s := rstr(self)
	enc := regexpSubjectEncoding(mrb, self)
	pos, ok := regexpByteIndexVal(mrb, self, s, rt.MrbFixnum(args.ItemDef(1, rt.MrbFixnumValue(0))), enc)
	if !ok {
		setLastMatch(mrb, mrb.NilValue())
		return mrb.NilValue()
	}
	md := doMatch(mrb, re, s, pos, enc)
	if !md.Value().IsNil() && md.Value().Type() == rt.MrbTTCData {
		_ = mrb.IVSet(md.Value(), mrb.Intern("@regexp"), reValue)
		if m := matchDataOf(mrb, md.Value()); m != nil {
			m.enc = encName(mrb, strEnc(mrb, self))
		}
		if !block.IsNil() {
			v, err := rt.Yield1(mrb, block, md)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
	}
	return md
}

func stringMatchEqual(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	arg := mrb.GetArgsFirst()
	re, ok := mrb.Data(arg).(*Regexp)
	if arg.Type() != rt.MrbTTCData || !ok {
		if arg.Type() == rt.MrbTTString {
			return mrb.Raise(mrb.ETypeError(), "wrong argument type String (expected Regexp)")
		}
		return mrb.Call(arg, "=~", self)
	}
	if !matchCheck(mrb, arg, self) {
		return mrb.Exc().Value()
	}
	s := rstr(self)
	enc := encName(mrb, strEnc(mrb, self))
	result, ret, ok := matchLazy(mrb, pendingMatch{re: re, s: s, enc: enc}, 0, regexpSubjectEncoding(mrb, self))
	if !ok || result == nil {
		return ret
	}
	return rt.MrbFixnumValue(regexpCharIndexVal(mrb, self, s, re.attemptStart(s, 0, result), enc))
}

func stringIndex(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	arg := args.Item(0)
	if arg.Type() != rt.MrbTTCData {
		if arg.Type() == rt.MrbTTString && self.Type() == rt.MrbTTString && !rt.StrEncoded(self) && !rt.StrEncoded(arg) {
			s, sub := rstrRO(self), rstrRO(arg)
			if strASCII(mrb, self, s) && isASCII(sub) {
				off := 0
				if args.Len() > 1 {
					if args.Item(1).Type() != rt.MrbTTFixnum {
						return mrb.Call(self, "old_index", arg, args.Item(1))
					}
					off = int(args.Item(1).Int())
				}
				if off < 0 {
					off += len(s)
				}
				if off < 0 || off > len(s) {
					return mrb.NilValue()
				}
				idx := strings.Index(s[off:], sub)
				if idx < 0 {
					return mrb.NilValue()
				}
				return rt.MrbFixnumValue(off + idx)
			}
		}
		if args.Len() > 1 {
			return mrb.Call(self, "old_index", arg, args.Item(1))
		}
		return mrb.Call(self, "old_index", arg)
	}
	re, ok := mrb.Data(arg).(*Regexp)
	if !ok {
		if args.Len() > 1 {
			return mrb.Call(self, "old_index", arg, args.Item(1))
		}
		return mrb.Call(self, "old_index", arg)
	}
	if !matchCheck(mrb, arg, self) {
		return mrb.Exc().Value()
	}
	s := rstr(self)
	enc := regexpSubjectEncoding(mrb, self)
	pos, ok := regexpByteIndexVal(mrb, self, s, rt.MrbFixnum(args.ItemDef(1, rt.MrbFixnumValue(0))), enc)
	if !ok {
		setLastMatch(mrb, mrb.NilValue())
		return mrb.NilValue()
	}
	mdEnc := encName(mrb, strEnc(mrb, self))
	result, ret, ok := matchLazy(mrb, pendingMatch{re: re, s: s, enc: mdEnc}, pos, enc)
	if !ok || result == nil {
		return ret
	}
	return rt.MrbFixnumValue(regexpCharIndexVal(mrb, self, s, result[0], mdEnc))
}

func stringScan(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithIterBlock()
	arg := args.Item(0)
	if exc := patternCompat(mrb, self, arg); exc != nil {
		return exc
	}
	r := getRegexp(mrb, arg)
	if r == nil {
		return mrb.ETypeError().Raisef("wrong argument type %s (expected Regexp)", mrb.ClassName(mrb.ObjClass(arg)))
	}

	s := rstr(self)
	results, err := r.findAll(s, regexpSubjectEncoding(mrb, self))
	if err != nil {
		return raiseTimeout(mrb, err)
	}
	ret := mrb.AryNew()
	if len(results) == 0 {
		setLastMatch(mrb, mrb.NilValue())
		if !block.IsNil() {
			return self
		}
		return ret
	}

	groups := r.numSubexp() > 0
	var md rt.Value
	enc := encName(mrb, strEnc(mrb, self))
	for i, result := range results {
		m := NewMatchData(r, s, result, 0)
		m.enc = enc
		var item rt.MrbValue
		if groups {
			caps := mrb.AryNew()
			for _, c := range m.Captures() {
				if c == nil {
					mrb.AryPush(caps, mrb.NilValue())
				} else {
					mrb.AryPush(caps, mdStr(mrb, m, c.(string)))
				}
			}
			item = caps
		} else {
			item = mdStr(mrb, m, s[result[0]:result[1]])
		}
		if !block.IsNil() {
			md = mrb.DataWrapInterface(mrb.ClassGet("MatchData"), m).Value()
			setLastMatch(mrb, md)
			v, err := rt.Yield1(mrb, block, item)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if mrb.HasExc() {
				return v
			}
		} else {
			// without a block only the last match is observable ($~): the
			// others need no MatchData object
			if i == len(results)-1 {
				md = mrb.DataWrapInterface(mrb.ClassGet("MatchData"), m).Value()
			}
			mrb.AryPush(ret, item.Value())
		}
	}

	setLastMatch(mrb, md)
	if !block.IsNil() {
		return self
	}
	return ret
}

// stringRindex is String#rindex(regexp, pos): the last match starting at or
// before character pos
func stringRindex(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return reverseSearch(mrb, self, "old_rindex", false)
}

// stringByterindex is String#byterindex(regexp, pos) with byte offsets
func stringByterindex(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return reverseSearch(mrb, self, "old_byterindex", true)
}

func reverseSearch(mrb *rt.MrbState, self rt.Value, old string, bytes bool) rt.MrbValue {
	args := mrb.GetArgs()
	arg := args.Item(0)
	if arg.Type() != rt.MrbTTCData {
		if arg.Type() == rt.MrbTTString && self.Type() == rt.MrbTTString && !rt.StrEncoded(self) && !rt.StrEncoded(arg) {
			s, sub := rstrRO(self), rstrRO(arg)
			if strASCII(mrb, self, s) && isASCII(sub) && (args.Len() == 1 || args.Item(1).Type() == rt.MrbTTFixnum) {
				off := len(s)
				if args.Len() > 1 {
					off = int(args.Item(1).Int())
					if off < 0 {
						off += len(s)
					}
					if off < 0 {
						return mrb.NilValue()
					}
					if off > len(s) {
						off = len(s)
					}
				}
				if len(sub) == 0 {
					return rt.MrbFixnumValue(off)
				}
				end := off + len(sub)
				if end > len(s) {
					end = len(s)
				}
				idx := strings.LastIndex(s[:end], sub)
				if idx < 0 || idx > off {
					return mrb.NilValue()
				}
				return rt.MrbFixnumValue(idx)
			}
		}
		if args.Len() > 1 {
			return mrb.Call(self, old, arg, args.Item(1))
		}
		return mrb.Call(self, old, arg)
	}
	re, ok := mrb.Data(arg).(*Regexp)
	if !ok {
		if args.Len() > 1 {
			return mrb.Call(self, old, arg, args.Item(1))
		}
		return mrb.Call(self, old, arg)
	}
	if !matchCheck(mrb, arg, self) {
		return mrb.Exc().Value()
	}
	s := rstr(self)
	enc := regexpSubjectEncoding(mrb, self)
	input := re.regexpText(s, enc)
	pos := len(s)
	if args.Len() > 1 {
		if args.Item(1).IsNil() {
			return mrb.ETypeError().Raisef("no implicit conversion from nil to integer")
		}
		n := rt.MrbFixnum(args.Item(1))
		if bytes {
			if n < 0 {
				n += len(s)
			}
			if n < 0 {
				setLastMatch(mrb, mrb.NilValue())
				return mrb.NilValue()
			}
			if n < len(s) {
				pos = n
			}
		} else {
			b, ok := regexpByteIndexVal(mrb, self, s, n, enc)
			if !ok {
				if n < 0 {
					setLastMatch(mrb, mrb.NilValue())
					return mrb.NilValue()
				}
				b = len(s)
			}
			pos = b
		}
	}
	deadline := re.deadline()
	find := func(pos int) ([]int, error) { return re.findText(input, pos, &deadline) }
	// Each candidate moves backwards, while \G stays at the given offset.
	if engine, ok := re.engine.(interface {
		WithSearchOrigin(string, int) (Engine, error)
	}); ok && strings.Contains(re.source, `\G`) {
		if !input.boundary(s, pos) {
			return mrb.Raisef(mrb.EIndexError(), "offset %d does not land on character boundary", pos)
		}
		fixed, err := engine.WithSearchOrigin(input.text, input.engineOffset(pos))
		if err != nil {
			return raiseRegexpError(mrb, err)
		}
		find = func(pos int) ([]int, error) {
			match, err := re.findWithText(fixed, input, input.engineOffset(pos), &deadline)
			return input.sourceMatch(match), err
		}
	}
	for p := pos; p >= 0; {
		m, err := find(p)
		if err != nil {
			return raiseTimeout(mrb, err)
		}
		if m != nil && m[0] == p {
			md := newMatchValue(mrb, re, s, m)
			matchDataOf(mrb, md).enc = enc
			setLastMatch(mrb, md)
			if bytes {
				return rt.MrbFixnumValue(p)
			}
			return rt.MrbFixnumValue(regexpCharIndexVal(mrb, self, s, p, enc))
		}
		if p == 0 {
			break
		}
		p = input.previous(s, p)
	}
	setLastMatch(mrb, mrb.NilValue())
	return mrb.NilValue()
}

// stringByteindex is String#byteindex(regexp, pos) with byte offsets
func stringByteindex(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	arg := args.Item(0)
	re, ok := mrb.Data(arg).(*Regexp)
	if arg.Type() != rt.MrbTTCData || !ok {
		if args.Len() > 1 {
			return mrb.Call(self, "old_byteindex", arg, args.Item(1))
		}
		return mrb.Call(self, "old_byteindex", arg)
	}
	s := rstr(self)
	enc := regexpSubjectEncoding(mrb, self)
	pos := 0
	if args.Len() > 1 {
		pos = rt.MrbFixnum(args.Item(1))
		if pos < 0 {
			pos += len(s)
		}
	}
	if pos < 0 || pos > len(s) {
		setLastMatch(mrb, mrb.NilValue())
		return mrb.NilValue()
	}
	input := re.regexpText(s, enc)
	if !input.boundary(s, pos) {
		return mrb.Raise(mrb.EIndexError(), "offset "+strconv.Itoa(pos)+" does not land on character boundary")
	}
	dl := re.deadline()
	result, err := re.findText(input, pos, &dl)
	if err != nil {
		return raiseTimeout(mrb, err)
	}
	if result == nil {
		setLastMatch(mrb, mrb.NilValue())
		return mrb.NilValue()
	}
	md := newMatchValue(mrb, re, s, result)
	matchDataOf(mrb, md).enc = enc
	setLastMatch(mrb, md)
	if md.Value().IsNil() || md.Value().Type() != rt.MrbTTCData {
		return md
	}
	return rt.MrbFixnumValue(matchDataOf(mrb, md.Value()).byteBegin(0))
}
