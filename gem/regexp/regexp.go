package regexp

import (
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/oruby/oruby/rt"
)

// oruby regex options
const (
	IgnoreCase    = 1
	Extended      = 2
	Multiline     = 4
	FixedEncoding = 16
	NoEncoding    = 32
)

func init() {
	rt.RegisterRegexpRangeValidator(validateLiteralRange)
	rt.Gem("regexp", func(mrb *rt.MrbState) interface{} {
		// StringScanner is provided by stdlib gem (require "strscan")

		data := mrb.DefineGoClass("MatchData", &MatchData{})
		data.DefineMethodV("[]", matchDataIndex, mrb.ArgsArg(1, 1))
		data.DefineMethodV("to_a", matchDataToA, mrb.ArgsNone())
		data.DefineMethodV("captures", matchDataCaptures, mrb.ArgsNone())
		if rt.Pure {
			data.DefineMethodV("__last_group", matchDataLastGroup, mrb.ArgsNone())
			singleton := rt.SingletonClass(mrb, data.Value())
			singleton.UndefMethod("allocate")
			singleton.UndefMethod("new")
			data.DefineMethod("match", matchDataPos(func(m *MatchData, i int) (interface{}, error) {
				if capture, missing := m.toString(i); !missing {
					return capture, nil
				}
				return nil, nil
			}), mrb.ArgsReq(1))
			data.DefineMethod("match_length", matchDataPos(func(m *MatchData, i int) (interface{}, error) {
				begin, end := m.result[2*i], m.result[2*i+1]
				if begin < 0 {
					return nil, nil
				}
				return regexpCharIndex(m.s[begin:end], end-begin, m.enc), nil
			}), mrb.ArgsReq(1))
			data.DefineMethodV("deconstruct_keys", matchDataDeconstructKeys, mrb.ArgsReq(1))
		}
		data.DefineAlias("deconstruct", "captures")
		data.DefineMethodV("pre_match", matchDataPreMatch, mrb.ArgsNone())
		data.DefineMethodV("post_match", matchDataPostMatch, mrb.ArgsNone())
		data.DefineMethodV("string", matchDataString, mrb.ArgsNone())
		data.DefineMethodV("initialize_copy", matchDataInitCopy, mrb.ArgsReq(1))
		data.DefineMethod("values_at", matchGoValuesAt, mrb.ArgsAny())
		data.DefineMethodV("regexp", matchDataRegexp, mrb.ArgsNone())
		data.DefineMethod("begin", matchDataPos(func(m *MatchData, i int) (interface{}, error) { return m.charBegin(i) }), mrb.ArgsReq(1))
		data.DefineMethod("end", matchDataPos(func(m *MatchData, i int) (interface{}, error) { return m.charEnd(i) }), mrb.ArgsReq(1))
		data.DefineMethod("offset", matchDataPos(func(m *MatchData, i int) (interface{}, error) { return m.charOffset(i) }), mrb.ArgsReq(1))
		data.DefineMethod("byteoffset", matchDataPos(func(m *MatchData, i int) (interface{}, error) { return m.byteOffset(i) }), mrb.ArgsReq(1))
		data.DefineMethod("bytebegin", matchDataPos(func(m *MatchData, i int) (interface{}, error) {
			o, err := m.byteOffset(i)
			if err != nil {
				return nil, err
			}
			return o[0], nil
		}), mrb.ArgsReq(1))
		data.DefineMethod("byteend", matchDataPos(func(m *MatchData, i int) (interface{}, error) {
			o, err := m.byteOffset(i)
			if err != nil {
				return nil, err
			}
			return o[1], nil
		}), mrb.ArgsReq(1))
		// mruby compiles $& and $1..$9 to $~.__group(n)
		data.DefineMethodV("__group", matchDataIndex, mrb.ArgsReq(1))
		data.DefineMethodV("size", matchDataSize, mrb.ArgsNone())
		data.DefineAlias("length", "size")
		data.DefineMethodV("to_s", matchDataToS, mrb.ArgsNone())
		data.DefineMethodV("names", matchDataNames, mrb.ArgsNone())
		if rt.Pure {
			data.DefineMethodV("named_captures", matchDataNamedCaptures, mrb.ArgsKey(0, 1))
		} else {
			data.DefineMethodV("named_captures", matchDataNamedCaptures, mrb.ArgsNone())
		}
		data.DefineMethodV("inspect", matchDataInspect, mrb.ArgsNone())
		data.DefineMethodV("==", matchDataEqual, mrb.ArgsReq(1))
		data.DefineMethodV("eql?", matchDataEqual, mrb.ArgsReq(1))
		data.DefineMethodV("hash", matchDataHash, mrb.ArgsNone())
		// $` and $' compile to $~.__pre_match / $~.__post_match
		data.DefineAlias("__pre_match", "pre_match")
		data.DefineAlias("__post_match", "post_match")

		cls := mrb.DefineGoClass("Regexp", newRegexpGo)
		cls.Const("IGNORECASE", IgnoreCase)
		cls.Const("EXTENDED", Extended)
		cls.Const("MULTILINE", Multiline)
		cls.Const("FIXEDENCODING", FixedEncoding)
		cls.Const("NOENCODING", NoEncoding)

		cls.DefineMethod("source", regexSource, mrb.ArgsNone())
		cls.DefineMethod("~", regexTilde, mrb.ArgsNone())
		cls.UndefMethod("initialize")
		cls.DefineMethod("initialize", regexInit, mrb.ArgsArg(1, 3)+mrb.ArgsKey(0, 1)+mrb.ArgsBlock())
		if rt.Pure {
			mrb.Call(cls.Value(), "private", mrb.SymbolValue(mrb.Intern("initialize")))
		}
		cls.DefineMethod("encoding", regexEncoding, mrb.ArgsNone())
		cls.DefineMethodV("fixed_encoding?", regexFixedEncoding, mrb.ArgsNone())
		cls.DefineMethod("after_init", regexAfterInit, mrb.ArgsNone())
		cls.DefineMethodV("initialize_copy", regexInitCopy, mrb.ArgsReq(1))
		cls.DefineMethod("match", regexMatch, mrb.ArgsArg(1, 1)+mrb.ArgsBlock())
		cls.DefineMethodV("==", regexEqual, mrb.ArgsReq(1))
		cls.DefineAlias("eql?", "==")
		// === sets $~ (used by case/when); match? does not
		cls.DefineMethod("===", regexCaseEq, mrb.ArgsReq(1))
		cls.DefineMethod("__starts?", regexpStartsString, mrb.ArgsReq(1))
		cls.DefineMethod("match?", regexEqualMatch, mrb.ArgsArg(1, 1))
		cls.DefineMethod("=~", regexMatchOperator, mrb.ArgsReq(1))
		cls.DefineMethodV("casefold?", regexCasefold, mrb.ArgsNone())
		cls.DefineMethodV("options", regexOptions, mrb.ArgsNone())
		cls.DefineMethod("to_s", regexToS, mrb.ArgsNone())
		cls.DefineMethod("inspect", regexInspect, mrb.ArgsNone())
		cls.DefineMethodV("hash", regexHash, mrb.ArgsNone())
		cls.DefineMethod("named_captures", regexNamedCaptures, mrb.ArgsNone())
		cls.DefineMethod("names", regexNames, mrb.ArgsNone())

		cls.DefineClassMethod("quote", regexQuote, mrb.ArgsReq(1))
		rt.SingletonClass(mrb, cls.Value()).DefineAlias("escape", "quote")
		cls.DefineClassMethodV("compile", regexCompile, mrb.ArgsAny()+mrb.ArgsKey(0, 1)+mrb.ArgsBlock())
		cls.DefineClassMethodV("last_match", regexLastMatch, mrb.ArgsOpt(1))
		// re.__match_raw(str): a MatchData or nil, leaving $~ alone (for
		// core Ruby, whose frames are its callers', go-mrb.c)
		cls.DefineMethod("__match_raw", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
			arg := mrb.GetArgsFirst()
			re := regexpOf(mrb, self)
			if re == nil || arg.Type() != rt.MrbTTString {
				return mrb.NilValue()
			}
			s := rstr(arg)
			result, err := re.findErr(s, 0, regexpSubjectEncoding(mrb, arg))
			if err != nil {
				return raiseTimeout(mrb, err)
			}
			if len(result) == 0 {
				return mrb.NilValue()
			}
			md := newMatchValue(mrb, re, s, result)
			_ = mrb.IVSet(md, mrb.Intern("@regexp"), self)
			if m := matchDataOf(mrb, md); m != nil {
				m.enc = encName(mrb, strEnc(mrb, arg))
			}
			return md
		}, mrb.ArgsReq(1))
		cls.DefineClassMethodV("try_convert", regexTryConvert, mrb.ArgsReq(1))
		cls.DefineClassMethod("union", regexUnion, mrb.ArgsAny())
		cls.DefineClassMethod("timeout", regexTimeout, mrb.ArgsNone())
		cls.DefineClassMethod("timeout=", regexSetTimeout, mrb.ArgsReq(1))
		cls.DefineMethod("timeout", regexInstanceTimeout, mrb.ArgsNone())
		cls.DefineClassMethod("linear_time?", regexLinearTime, mrb.ArgsArg(1, 1))
		mrb.DefineClassUnder(cls, "TimeoutError", mrb.ERegexpError())

		mrb.DefineGlobalConst("Regexp", cls.Value())

		initString(mrb)
		installNativeFast(mrb, cls, mrb.StringClass())
		return nil
	})
}

// newRegexpGo registers *Regexp as the Go type behind Ruby Regexp objects.
// Ruby-side construction goes through regexInit.
func newRegexpGo(source string) (*Regexp, error) {
	return compileRubyShared(source, source, "", 0)
}

func raiseRegexpError(mrb *rt.MrbState, err error) rt.MrbValue {
	msg := err.Error()
	if re, ok := err.(*RegexpError); ok {
		msg = re.msg
	}
	return mrb.Raise(mrb.ERegexpError(), msg)
}

// rubyOptions converts a Ruby options argument: Integer, String ("mix"),
// true (IGNORECASE) or nil/false (none).
func rubyOptions(mrb *rt.MrbState, v rt.Value) int {
	switch v.Type() {
	case rt.MrbTTFixnum:
		return rt.MrbFixnum(v) & (IgnoreCase | Extended | Multiline | 16 | 32)
	case rt.MrbTTString:
		opts := 0
		for _, c := range mrb.String(v) {
			switch c {
			case 'i':
				opts |= IgnoreCase
			case 'x':
				opts |= Extended
			case 'm':
				opts |= Multiline
			}
		}
		return opts
	case rt.MrbTTFalse:
		return 0
	}
	if v.IsNil() {
		return 0
	}
	return IgnoreCase
}

func regexCompile(mrb *rt.MrbState, self rt.Value) rt.Value {
	args, block := mrb.GetArgsWithBlock()
	if kw := mrb.KeywordArgsValue(); !kw.IsNil() {
		list := mrb.AryNewFromValues(args.Slice()...)
		ret, err := rt.Funcall(mrb, self, "__oruby_compile_keywords", list, kw, block)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return ret
	}
	var short [4]interface{}
	call := short[:0]
	for _, arg := range args.Slice() {
		call = append(call, arg)
	}
	if !block.IsNil() {
		call = append(call, block.Value())
	}
	ret, err := rt.FuncallWithBlock(mrb, self, "new", call...)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return ret
}

// regexSource is Regexp#source, in the regexp's encoding
func regexSource(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if regexpOf(mrb, self) == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Regexp")
	}
	return mrb.IVGet(self, mrb.Intern("@source"))
}

// regexTilde is Regexp#~: self =~ $_
func regexTilde(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	line := mrb.GVGet(mrb.Intern("$_"))
	if line.Type() != rt.MrbTTString {
		setLastMatch(mrb, mrb.NilValue())
		return mrb.NilValue()
	}
	ret, err := rt.Funcall(mrb, self, "=~", line)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return ret
}

func regexLinearTime(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	source := args.Item(0)

	var r *Regexp
	if other, ok := mrb.Data(source).(*Regexp); ok {
		r = other
		if args.Len() > 1 && !args.Item(1).IsNil() {
			mrb.Call(mrb.ModuleGet("Kernel").Value(), "warn", mrb.StrNew("warning: flags ignored"))
		}
	} else {
		if source.Type() != rt.MrbTTString {
			s, exc := implicitStr(mrb, source)
			if exc != nil {
				return exc
			}
			source = s
		}
		src := mrb.String(source)
		opts := rubyOptions(mrb, args.ItemDef(1, mrb.NilValue()))
		compiled, err := compileRubyShared(src, src, "", opts)
		if err != nil {
			return raiseRegexpError(mrb, err)
		}
		r = compiled
	}

	return rt.Bool(r != nil && !hasBackref(r.source))
}

// hasBackref: whether a pattern uses a back-reference (\1..\9, \k<name>),
// the one construct Onigmo's memoization cannot match in linear time
// (lookarounds, atomic groups and possessive quantifiers it can)
func hasBackref(src string) bool {
	inClass := 0
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '\\' && i+1 < len(src):
			n := src[i+1]
			if inClass == 0 && ((n >= '1' && n <= '9') || n == 'k') {
				return true
			}
			i++
		case c == '[':
			inClass++
		case c == ']' && inClass > 0:
			inClass--
		}
	}
	return false
}

// regexAfterInit is called when a Go-created *Regexp is passed to oruby
func regexAfterInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	r, ok := mrb.Data(self).(*Regexp)
	if !ok {
		return self
	}
	_ = mrb.IVSet(self, mrb.Intern("@source"), mrb.StrNew(r.source))
	_ = mrb.IVSet(self, mrb.Intern("@options"), rt.MrbFixnumValue(r.options))
	return self
}

// regexInit is Regexp#initialize, as MRI's rb_reg_initialize_m: a Regexp
// copies source, options and encoding ("flags ignored"); a String (by
// #to_str) is compiled with the options (Integer, "imx" or truthy) and the
// encoding letter of a literal (Regexp.compile's third argument). A Regexp
// is frozen (an instance of a subclass is not).
func regexInit(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	if regexpOf(mrb, self) != nil {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.Raise(mrb.ETypeError(), "already initialized regexp")
	}
	args := mrb.GetArgs()
	source := args.Item(0)
	var src, enc string
	var opts int
	var timeout time.Duration
	if kw := mrb.KeywordArgsValue(); !kw.IsNil() {
		key := mrb.SymbolValue(mrb.Intern("timeout"))
		for _, k := range rt.RArraySlice(mrb.HashKeys(kw).Value()) {
			if !k.IsSymbol() || k.Symbol() != key.Symbol() {
				iv, _ := rt.Funcall(mrb, k, "inspect")
				return mrb.Raise(mrb.EArgumentError(), "unknown keyword: "+iv.String())
			}
		}
		var exc rt.MrbValue
		timeout, exc = regexpTimeoutArg(mrb, mrb.HashGet(kw, key))
		if exc != nil {
			return exc
		}
	}

	if other, ok := mrb.Data(source).(*Regexp); ok && source.Type() == rt.MrbTTCData {
		if args.Len() > 1 && !args.Item(1).IsNil() {
			warn(mrb, "flags ignored")
		}
		src, opts, enc = ivString(mrb, source, "@source"), ivOptions(mrb, source), regexpEncName(mrb, source)
		if other == nil {
			return mrb.Raise(mrb.ETypeError(), "uninitialized Regexp")
		}
	} else {
		sv, exc := implicitStr(mrb, source)
		if exc != nil {
			return exc
		}
		src = mrb.String(sv)
		if args.Len() > 1 {
			o, exc := regexpOptArg(mrb, args.Item(1))
			if exc != nil {
				return exc
			}
			opts = o
		}
		var lit byte
		if l := args.ItemDef(2, mrb.NilValue()).Value(); l.Type() == rt.MrbTTString {
			if ls := rstrRO(l); len(ls) > 0 {
				lit = ls[0] | 0x20
			}
		}
		srcEnc := strEnc(mrb, sv)
		if _, msg := unicodeEscapesIn(src, japaneseRegexpEncoding(mrb, srcEnc)); msg != "" {
			return mrb.Raise(mrb.ERegexpError(), msg+": /"+src+"/")
		}
		enc, opts = regexpEncoding(mrb, src, srcEnc, opts, lit)
	}

	pattern := regexpPatternText(src, enc)
	var r *Regexp
	var err error
	if timeout == 0 {
		r, err = compileRubyShared(src, pattern, enc, opts)
		if err != nil {
			return raiseRegexpError(mrb, err)
		}
		if r.nestedRepeat {
			warn(mrb, "nested repeat operator '+' and '{...}': /"+src+"/")
		}
	} else {
		r, err = compileRubySource(src, pattern, enc, opts&^NoEncoding)
		if err != nil {
			return raiseRegexpError(mrb, err)
		}
		if r.nestedRepeat {
			warn(mrb, "nested repeat operator '+' and '{...}': /"+src+"/")
		}
		r.enc = enc
		r.source, r.options = src, opts
		if pattern != src {
			r.pattern = pattern
		}
		r.timeout = timeout
	}
	mrb.DataSetInterface(self, r)
	_ = mrb.IVSet(self, mrb.Intern("@source"), sourceValue(mrb, src, enc))
	_ = mrb.IVSet(self, mrb.Intern("@options"), rt.MrbFixnumValue(opts))
	markNative(mrb, self, r)
	if mrb.ObjClass(self).Name() == "Regexp" {
		self.Freeze()
	}
	return self
}

func regexInitCopy(mrb *rt.MrbState, self rt.Value) rt.Value {
	src := mrb.GetArgsFirst()
	if r, ok := mrb.Data(src).(*Regexp); ok {
		// compiled patterns are immutable and safe to share
		mrb.DataSetInterface(self, r)
		_ = mrb.IVSet(self, mrb.Intern("@source"), sourceValue(mrb, r.source, regexpEncName(mrb, src)))
		_ = mrb.IVSet(self, mrb.Intern("@options"), rt.MrbFixnumValue(r.options))
		markNative(mrb, self, r)
	}
	return self
}

func regexpOf(mrb *rt.MrbState, self rt.Value) *Regexp {
	r, _ := mrb.Data(self).(*Regexp)
	return r
}

func matchDataInitCopy(mrb *rt.MrbState, self rt.Value) rt.Value {
	src := mrb.GetArgsFirst()
	if m := matchDataOf(mrb, src); m != nil {
		cp := *m
		mrb.DataSetInterface(self, &cp)
		if v := mrb.IVGet(src, mrb.Intern("@regexp")); !v.IsNil() {
			_ = mrb.IVSet(self, mrb.Intern("@regexp"), v)
		}
	}
	return self
}

func matchDataGetIndex(mrb *rt.MrbState, m *MatchData, idx rt.Value) rt.Value {
	s := ""
	switch idx.Type() {
	case rt.MrbTTSymbol:
		s = mrb.SymString(idx.Symbol())
	case rt.MrbTTString:
		s = rstrRO(idx)
	case rt.MrbTTRange:
		return mrb.Call(mdToA(mrb, m, 0), "[]", idx)
	case rt.MrbTTFixnum:
		return mdGroup(mrb, m, rt.MrbFixnum(idx))
	default:
		if mrb.RespondTo(idx, mrb.Intern("to_int")) {
			toI, err := rt.Funcall(mrb, idx, "to_int")
			if err != nil {
				return mrb.RaiseError(err).Value()
			}
			if toI.Type() != rt.MrbTTFixnum {
				cname := mrb.ClassName(mrb.ObjClass(idx))
				return mrb.ETypeError().Raisef("can't convert %s into Integer (%s#to_int gives %s)", cname, cname, mrb.ClassName(mrb.ObjClass(toI.Value()))).Value()
			}
			return mdGroup(mrb, m, rt.MrbFixnum(toI.Value()))
		}
		return mrb.NilValue()
	}

	// named group; with duplicate names the last participating group wins
	found := false
	result := mrb.NilValue()
	for i, name := range m.names {
		if i == 0 || name != s {
			continue
		}
		found = true
		if str, isNil := m.toString(i); !isNil {
			result = mdStr(mrb, m, str)
		}
	}
	if !found {
		return mrb.Raise(mrb.EIndexError(), "undefined group name reference: "+s)
	}
	return result
}

// MatchData#[](i) / (name) / (range) / (start, len)
func matchDataIndex(mrb *rt.MrbState, self rt.Value) rt.Value {
	data := matchDataOf(mrb, self)
	args := mrb.GetArgs()
	if args.Len() == 2 {
		if rt.Pure {
			// Array#[] already applies the same start and length coercions.
			return mrb.Call(mdToA(mrb, data, 0), "[]", args.Item(0), args.Item(1))
		}
		start, err := rt.Funcall(mrb, mrb.KernelModule().Value(), "__to_int", args.Item(0))
		if err != nil {
			return mrb.RaiseError(err)
		}
		n, err := rt.Funcall(mrb, mrb.KernelModule().Value(), "__to_int", args.Item(1))
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.Call(mdToA(mrb, data, 0), "[]", start, n)
	}
	return matchDataGetIndex(mrb, data, args.Item(0))
}

func matchDataRegexp(mrb *rt.MrbState, self rt.Value) rt.Value {
	if v := mrb.IVGet(self, mrb.Intern("@regexp")); !v.IsNil() {
		return v
	}
	data := matchDataOf(mrb, self)
	if rt.Pure {
		re := mrb.DataWrapInterface(mrb.ClassGet("Regexp"), data.r).Value()
		_ = mrb.IVSet(self, mrb.Intern("@regexp"), re)
		return re
	}
	return mrb.Value(data.r)
}

func matchGoValuesAt(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	data := matchDataOf(mrb, self)
	args := mrb.GetArgs()
	values := mrb.AryNewCapa(args.Len())
	for i := 0; i < args.Len(); i++ {
		arg := args.Item(i)
		if rt.Pure && arg.Type() == rt.MrbTTRange {
			if err := appendMatchRange(mrb, values.Value(), data, arg); err != nil {
				return mrb.RaiseError(err)
			}
			continue
		}
		if rt.Pure && arg.Type() != rt.MrbTTString && arg.Type() != rt.MrbTTSymbol && !arg.IsInteger() {
			var err error
			arg, err = matchInteger(mrb, arg)
			if err != nil {
				return mrb.RaiseError(err)
			}
		}
		if rt.Pure && arg.IsInteger() && !arg.IsInt() {
			mrb.AryPush(values, rt.Nil)
			continue
		}
		value := matchDataGetIndex(mrb, data, arg)
		if rt.Pure && rt.HasExc(mrb) {
			return mrb.Exc()
		}
		mrb.AryPush(values, value)
	}

	return values
}

func optionFlags(options int) (on, off string) {
	for _, f := range []struct {
		bit int
		c   string
	}{{Multiline, "m"}, {IgnoreCase, "i"}, {Extended, "x"}} {
		if options&f.bit != 0 {
			on += f.c
		} else {
			off += f.c
		}
	}
	return on, off
}

func ivString(mrb *rt.MrbState, self rt.Value, name string) string {
	if v := mrb.IVGet(self, mrb.Intern(name)); !v.IsNil() {
		return mrb.String(v)
	}
	if r := regexpOf(mrb, self); r != nil && name == "@source" {
		return r.source
	}
	return ""
}

func ivOptions(mrb *rt.MrbState, self rt.Value) int {
	if v := mrb.IVGet(self, mrb.Intern("@options")); v.Type() == rt.MrbTTFixnum {
		return rt.MrbFixnum(v)
	}
	if r := regexpOf(mrb, self); r != nil {
		return r.options
	}
	return 0
}

// regexToS returns (?flags-flags:source), as Regexp#to_s
func regexToS(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	formatToS := func(source string, options int) string {
		src, opts := regexToSOptions(source, options)
		on, off := optionFlags(opts)
		s := "(?" + on
		if off != "" {
			s += "-" + off
		}
		return s + ":" + src + ")"
	}
	if r := regexpOf(mrb, self); r != nil {
		r.toSOnce.Do(func() {
			r.toSCache = formatToS(ivString(mrb, self, "@source"), ivOptions(mrb, self))
		})
		return mrb.StringValue(r.toSCache)
	}
	return mrb.StringValue(formatToS(ivString(mrb, self, "@source"), ivOptions(mrb, self)))
}

// escapeSlashes escapes unescaped "/" for Regexp#inspect
func escapeSlashes(src string) string {
	if !strings.Contains(src, "/") {
		return src
	}
	var b strings.Builder
	for i := 0; i < len(src); i++ {
		c := src[i]
		if c == '\\' && i+1 < len(src) {
			b.WriteByte(c)
			b.WriteByte(src[i+1])
			i++
			continue
		}
		if c == '/' {
			b.WriteByte('\\')
		}
		b.WriteByte(c)
	}
	return b.String()
}

func regexInspect(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	opts := ivOptions(mrb, self)
	on, _ := optionFlags(opts)
	if opts&NoEncoding != 0 {
		on += "n"
	}
	return mrb.StringValue("/" + escapeSlashes(ivString(mrb, self, "@source")) + "/" + on)
}

func regexOptions(mrb *rt.MrbState, self rt.Value) rt.Value {
	if regexpOf(mrb, self) == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Regexp")
	}
	return rt.MrbFixnumValue(ivOptions(mrb, self))
}

func regexHash(mrb *rt.MrbState, self rt.Value) rt.Value {
	h := 0
	for _, c := range ivString(mrb, self, "@source") {
		h = h*31 + int(c)
	}
	// the matching options only, as MRI's rb_reg_hash (//n hashes as //)
	return rt.MrbFixnumValue(h ^ ivOptions(mrb, self)&(IgnoreCase|Extended|Multiline))
}

// regexMatchOperator is Regexp#=~: the match position, $~ left pending.
func regexMatchOperator(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	regx, s, subjectValue, enc, pos, ret, done := regexMatchArgs(mrb, self, mrb.GetArgs())
	if done {
		return ret
	}
	mdEnc := matchDataEnc(mrb, subjectValue, enc)
	result, ret, ok := matchLazy(mrb, pendingMatch{re: regx, s: s, enc: mdEnc, regexp: self, hasRegexp: true}, pos, enc)
	if !ok || result == nil {
		return ret
	}
	return rt.MrbFixnumValue(regexpCharIndexVal(mrb, subjectValue, s, regx.attemptStart(s, pos, result), mdEnc))
}

// attemptStart is what =~ answers for a match: where it began, which a \K
// in the pattern leaves before group 0 (Onigmo's search answers that).
func (r *Regexp) attemptStart(s string, pos int, result []int) int {
	if e, ok := r.engine.(interface{ AttemptStart(string, int) (int, bool) }); ok {
		if start, ok := e.AttemptStart(s, pos); ok {
			return start
		}
	}
	return result[0]
}

// charIndex converts a byte offset to a character index
func charIndex(s string, byteOff int) int {
	if byteOff <= 0 {
		return byteOff
	}
	run := asciiRun(s, byteOff)
	n := run
	for i := range s[run:] {
		if run+i >= byteOff {
			break
		}
		n++
	}
	return n
}

// asciiRun is how many of s's first limit bytes are known, 8 at a time, to
// be ASCII: characters of one byte.
func asciiRun(s string, limit int) int {
	i := 0
	for limit = min(limit, len(s)); i+8 <= limit; i += 8 {
		w := s[i : i+8]
		if (w[0]|w[1]|w[2]|w[3]|w[4]|w[5]|w[6]|w[7])&0x80 != 0 {
			break
		}
	}
	return i
}

// byteIndex converts a character index (negative from the end) to a byte offset
func byteIndex(s string, pos int) (int, bool) {
	if pos < 0 {
		pos += utf8.RuneCountInString(s)
		if pos < 0 {
			return 0, false
		}
	}
	if pos == 0 {
		return 0, true
	}
	i := asciiRun(s, pos)
	skip := i
	for b := range s[skip:] {
		if i == pos {
			return skip + b, true
		}
		i++
	}
	if i == pos {
		return len(s), true
	}
	return 0, false
}

// setLastMatch sets $~, which is frame-local (go-mrb.c's svar_set): the
// caller's, a Go method's frame being passed through
func setLastMatch(mrb *rt.MrbState, matchData rt.Value) {
	mrb.GVSet(mrb.Intern("$~"), matchData)
}

func newMatchValue(mrb *rt.MrbState, re *Regexp, s string, result []int) rt.Value {
	m := NewMatchData(re, s, result, 0)
	return mrb.DataWrapInterface(mrb.ClassGetID(mrb.Intern("MatchData")), m).Value()
}

// doMatch matches at byte offset pos and sets $~; returns nil value on no match
func doMatch(mrb *rt.MrbState, re *Regexp, s string, pos int, encoding ...string) rt.MrbValue {
	result, err := re.findErr(s, pos, encoding...)
	if err != nil {
		return raiseTimeout(mrb, err)
	}
	if len(result) == 0 {
		setLastMatch(mrb, mrb.NilValue())
		return mrb.NilValue()
	}
	matchData := newMatchValue(mrb, re, s, result)
	if len(encoding) > 0 {
		matchDataOf(mrb, matchData).enc = encoding[0]
	}
	setLastMatch(mrb, matchData)
	return matchData
}

func raiseTimeout(mrb *rt.MrbState, err error) rt.MrbValue {
	if _, ok := err.(*RegexpError); ok {
		return raiseRegexpError(mrb, err)
	}
	cls := mrb.ClassGet("Regexp")
	if cls.ConstDefinedAt("TimeoutError") {
		return mrb.Raise(mrb.ClassPtr(rt.ConstGet(mrb, cls, mrb.Intern("TimeoutError"))), err.Error())
	}
	return mrb.Raise(mrb.ERuntimeError(), err.Error())
}

// subject returns the string to match: String, Symbol or nil (no match)
func subject(mrb *rt.MrbState, v rt.Value) (string, rt.Value, bool) {
	switch v.Type() {
	case rt.MrbTTSymbol:
		return mrb.SymString(rt.MrbSymbol(v)), v, true
	case rt.MrbTTString:
		return rstr(v), v, true
	}
	if v.IsNil() {
		return "", rt.Nil, false
	}
	s, exc := implicitStr(mrb, v)
	if exc != nil {
		return "", rt.Nil, false
	}
	return rstr(s), s, true
}

// regexMatchArgs parses the arguments of Regexp#match and #=~ (subject,
// optional start position). done: ret is the method's result.
func regexMatchArgs(mrb *rt.MrbState, self rt.Value, args rt.RArgs) (regx *Regexp, s string, subjectValue rt.Value, enc string, pos int, ret rt.MrbValue, done bool) {
	if r, ok := mrb.Data(self).(*Regexp); !ok || r == nil {
		return nil, "", subjectValue, "", 0, mrb.ETypeError().Raisef("uninitialized Regexp"), true
	}
	s, subjectValue, ok := subject(mrb, args.Item(0))
	if !ok {
		if mrb.HasExc() {
			return nil, "", subjectValue, "", 0, mrb.Exc().Value(), true
		}
		setLastMatch(mrb, mrb.NilValue())
		return nil, "", subjectValue, "", 0, mrb.NilValue(), true
	}
	enc, ok = matchEncoding(mrb, self, subjectValue)
	if !ok {
		return nil, "", subjectValue, "", 0, mrb.Exc().Value(), true
	}
	pos, ok = regexpByteIndexVal(mrb, subjectValue, s, rt.MrbFixnum(args.ItemDef(1, rt.MrbFixnumValue(0))), enc)
	if !ok {
		setLastMatch(mrb, mrb.NilValue())
		return nil, "", subjectValue, "", 0, mrb.NilValue(), true
	}
	regx = regexpOf(mrb, self)
	if regx == nil {
		return nil, "", subjectValue, "", 0, mrb.Raise(mrb.ETypeError(), "uninitialized Regexp"), true
	}
	return regx, s, subjectValue, enc, pos, ret, false
}

// matchDataEnc is the encoding a MatchData of subject gets.
func matchDataEnc(mrb *rt.MrbState, subjectValue rt.Value, enc string) string {
	if subjectValue.IsString() && rt.StrPlainBinary(subjectValue) {
		return "ASCII-8BIT"
	}
	if subjectValue.IsString() && enc == "UTF-8" {
		return encName(mrb, strEnc(mrb, subjectValue))
	}
	return enc
}

func regexMatch(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args, block := mrb.GetArgsWithIterBlock()
	regx, s, subjectValue, enc, pos, ret, done := regexMatchArgs(mrb, self, args)
	if done {
		return ret
	}
	matchData := doMatch(mrb, regx, s, pos, enc)
	if mrb.HasExc() {
		return matchData
	}
	if !matchData.Value().IsNil() && matchData.Value().Type() == rt.MrbTTCData {
		_ = mrb.IVSet(matchData.Value(), mrb.Intern("@regexp"), self)
		matchDataOf(mrb, matchData.Value()).enc = matchDataEnc(mrb, subjectValue, enc)
	}

	if !block.IsNil() && !matchData.Value().IsNil() {
		v, err := rt.Yield1(mrb, block, matchData)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	return matchData
}

func regexEqual(mrb *rt.MrbState, self rt.Value) rt.Value {
	dest := mrb.GetArgsFirst()
	if _, ok := mrb.Data(dest).(*Regexp); !ok {
		return mrb.FalseValue()
	}
	// as MRI's rb_reg_equal: source, the matching options, the encoding
	// and whether it is fixed (not NOENCODING)
	const mask = IgnoreCase | Extended | Multiline | FixedEncoding
	return mrb.BoolValue(ivString(mrb, self, "@source") == ivString(mrb, dest, "@source") &&
		ivOptions(mrb, self)&mask == ivOptions(mrb, dest)&mask &&
		regexpEncName(mrb, self) == regexpEncName(mrb, dest))
}

func regexCasefold(mrb *rt.MrbState, self rt.Value) rt.Value {
	return rt.Bool(ivOptions(mrb, self)&IgnoreCase != 0).Value()
}

// regexCaseEq is Regexp#===: like =~ but returns true/false (sets $~)
func regexCaseEq(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	dest := mrb.GetArgsFirst()
	var s string
	switch dest.Type() {
	case rt.MrbTTSymbol:
		s = mrb.SymString(rt.MrbSymbol(dest))
	case rt.MrbTTString:
		s = rstr(dest)
	default:
		v, found, err := rt.Nil, false, error(nil)
		if !dest.IsNil() {
			v, found, err = rt.CheckFuncall(mrb, dest, "to_str")
		}
		if !found && err == nil {
			setLastMatch(mrb, mrb.NilValue())
			return rt.False
		}
		if err != nil || v.Type() != rt.MrbTTString {
			mrb.ExcClear()
			return rt.False
		}
		s = rstr(v)
		dest = v.Value()
	}
	enc, ok := matchEncoding(mrb, self, dest)
	if !ok {
		return mrb.Exc().Value()
	}
	result, ret, ok := matchLazy(mrb, pendingMatch{re: regexpOf(mrb, self), s: s, enc: enc}, 0, enc)
	if !ok {
		return ret
	}
	return rt.Bool(result != nil)
}

// regexEqualMatch is Regexp#match?: does not set $~
func regexEqualMatch(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	var s string
	var subjectValue rt.Value
	ok := true
	if v := args.Item(0); v.Type() == rt.MrbTTString {
		// nothing keeps the subject, and no Ruby code runs while the
		// search reads it: the String's own bytes, not a copy
		s, subjectValue = rstrRO(v), v
	} else {
		s, subjectValue, ok = subject(mrb, v)
	}
	if !ok {
		if mrb.HasExc() {
			return mrb.Exc().Value()
		}
		return rt.False
	}
	enc, ok := matchEncoding(mrb, self, subjectValue)
	if !ok {
		return mrb.Exc().Value()
	}
	pos, ok := regexpByteIndexVal(mrb, subjectValue, s, rt.MrbFixnum(args.ItemDef(1, rt.MrbFixnumValue(0))), enc)
	if !ok {
		return rt.False
	}
	matched, err := regexpOf(mrb, self).matches(s, pos, enc)
	if err != nil {
		return raiseTimeout(mrb, err)
	}
	return rt.Bool(matched)
}

func regexNamedCaptures(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	names := regexpOf(mrb, self).subexpNames()
	ret := mrb.HashNewCapa(len(names))
	for idx, name := range names {
		if idx == 0 || name == "" {
			continue
		}
		key := mrb.StringValue(name)
		ary := mrb.HashGet(ret, key)
		if ary.IsNil() {
			ary = mrb.AryNew().Value()
			mrb.HashSet(ret, key, ary)
		}
		mrb.AryPush(ary, rt.MrbFixnumValue(idx))
	}
	return ret
}

func regexNames(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return captureNames(mrb, regexpOf(mrb, self).subexpNames())
}

func captureNames(mrb *rt.MrbState, names []string) rt.Value {
	ret := mrb.AryNewCapa(len(names))
	seen := map[string]bool{}
	for idx, name := range names {
		if idx == 0 || name == "" || seen[name] {
			continue
		}
		seen[name] = true
		mrb.AryPush(ret, mrb.StringValue(name))
	}
	return ret.Value()
}

func regexTryConvert(mrb *rt.MrbState, self rt.Value) rt.Value {
	arg := mrb.GetArgsFirst()
	if arg.IsNil() {
		return arg
	}
	if _, ok := mrb.Data(arg).(*Regexp); ok {
		return arg
	}

	toRegexp := mrb.Intern("to_regexp")
	if !mrb.RespondTo(arg, toRegexp) {
		return mrb.NilValue()
	}

	ret, err := rt.Funcall(mrb, arg, "to_regexp")
	if err != nil {
		return mrb.RaiseError(err)
	}
	if ret.IsNil() {
		return ret
	}
	if _, ok := mrb.Data(ret).(*Regexp); !ok || ret.Type() != rt.MrbTTCData {
		cname := mrb.ClassName(mrb.ObjClass(arg))
		return mrb.ETypeError().Raisef("can't convert %s into Regexp (%s#to_regexp gives %s)", cname, cname, mrb.ClassName(mrb.ObjClass(ret.Value())))
	}
	return ret
}

func regexLastMatch(mrb *rt.MrbState, self rt.Value) rt.Value {
	matchValue := mrb.GVGet(mrb.Intern("$~")) // the caller's (frame-local)
	m := matchDataOf(mrb, matchValue)
	ok := m != nil
	if !ok {
		return mrb.NilValue()
	}

	arg := mrb.GetArgsFirst()
	if arg.IsNil() {
		return matchValue
	}
	switch arg.Type() {
	case rt.MrbTTFixnum, rt.MrbTTString, rt.MrbTTSymbol:
	default:
		if !mrb.RespondTo(arg, mrb.Intern("to_int")) {
			return mrb.ETypeError().Raisef("no implicit conversion of %s into Integer", mrb.ClassName(mrb.ObjClass(arg)))
		}
	}
	return matchDataGetIndex(mrb, m, arg)
}

func regexTimeout(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return regexpTimeoutValue(mrb, MatchTimeout())
}

func regexInstanceTimeout(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	r := regexpOf(mrb, self)
	if r == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Regexp")
	}
	return regexpTimeoutValue(mrb, r.timeout)
}

func regexpTimeoutValue(mrb *rt.MrbState, d time.Duration) rt.MrbValue {
	if d <= 0 {
		return mrb.NilValue()
	}
	return mrb.FloatValue(d.Seconds())
}

func regexSetTimeout(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	v := mrb.GetArgsFirst()
	d, exc := regexpTimeoutArg(mrb, v)
	if exc != nil {
		return exc
	}
	SetMatchTimeout(d)
	return v
}

func regexpTimeoutArg(mrb *rt.MrbState, v rt.Value) (time.Duration, rt.MrbValue) {
	var seconds float64
	switch v.Type() {
	case rt.MrbTTFixnum:
		seconds = float64(rt.MrbFixnum(v))
	case rt.MrbTTFloat:
		seconds = v.Float64()
	default:
		if v.IsNil() {
			return 0, nil
		}
		if !mrb.ObjIsKindOf(v, mrb.ClassGet("Numeric")) {
			return 0, mrb.Raise(mrb.ETypeError(), "timeout must be a Numeric or nil")
		}
		number, err := rt.Funcall(mrb, v, "to_f")
		if err != nil {
			return 0, mrb.RaiseError(err)
		}
		seconds = number.Float64()
	}
	if seconds <= 0 {
		iv, _ := rt.Funcall(mrb, v, "inspect")
		return 0, mrb.Raise(mrb.EArgumentError(), "invalid timeout: "+iv.String())
	}
	nanos := seconds * float64(time.Second)
	if math.IsNaN(nanos) {
		return 0, nil
	}
	if nanos >= math.MaxInt64 {
		return time.Duration(math.MaxInt64), nil
	}
	return time.Duration(nanos), nil
}

// matchDataPos adapts a group-position accessor; the group is an index or name
func matchDataPos(f func(m *MatchData, i int) (interface{}, error)) rt.MrbFuncT {
	return func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		m := matchDataOf(mrb, self)
		arg := mrb.GetArgsFirst()
		idx := -1
		switch arg.Type() {
		case rt.MrbTTFixnum:
			idx = rt.MrbFixnum(arg)
		case rt.MrbTTString, rt.MrbTTSymbol:
			name := mrb.String(arg)
			if arg.Type() == rt.MrbTTSymbol {
				name = mrb.SymString(arg.Symbol())
			}
			if rt.Pure {
				idx = m.namedIndex(name)
			} else {
				for i, n := range m.names {
					if i > 0 && n == name {
						idx = i
					}
				}
			}
			if idx < 0 {
				return mrb.Raise(mrb.EIndexError(), "undefined group name reference: "+name)
			}
		default:
			if mrb.RespondTo(arg, mrb.Intern("to_int")) {
				v, err := rt.Funcall(mrb, arg, "to_int")
				if err != nil {
					return mrb.RaiseError(err)
				}
				if v.Type() != rt.MrbTTFixnum {
					cname := mrb.ClassName(mrb.ObjClass(arg))
					return mrb.ETypeError().Raisef("can't convert %s into Integer (%s#to_int gives %s)", cname, cname, mrb.ClassName(mrb.ObjClass(v.Value())))
				}
				idx = rt.MrbFixnum(v.Value())
			} else {
				return mrb.ETypeError().Raisef("no implicit conversion of %s into Integer", mrb.ClassName(mrb.ObjClass(arg)))
			}
		}
		if rt.Pure && (idx < 0 || idx >= m.Size()) {
			return mrb.Raisef(mrb.EIndexError(), "index %d out of matches", idx)
		}
		v, err := f(m, idx)
		if err != nil {
			return mrb.Raise(mrb.EIndexError(), err.Error())
		}
		if rt.Pure {
			if s, ok := v.(string); ok {
				return mdStr(mrb, m, s)
			}
		}
		return mrb.Value(v)
	}
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func encodingConst(mrb *rt.MrbState, name string) rt.MrbValue {
	obj := mrb.ObjectClass()
	if !obj.ConstDefinedAt("Encoding") {
		return mrb.NilValue()
	}
	encv := rt.ConstGet(mrb, obj, mrb.Intern("Encoding"))
	if encv.Type() != rt.MrbTTClass && encv.Type() != rt.MrbTTModule {
		return mrb.NilValue()
	}
	enc := mrb.ClassPtr(encv)
	if !enc.ConstDefinedAt(name) {
		return mrb.NilValue()
	}
	return rt.ConstGet(mrb, enc, mrb.Intern(name))
}

// regexEncoding is Regexp#encoding
func regexEncoding(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return findEncoding(mrb, regexpEncName(mrb, self))
}

func regexFixedEncoding(mrb *rt.MrbState, self rt.Value) rt.Value {
	if r := regexpOf(mrb, self); r != nil && r.enc != "" {
		return rt.Bool(ivOptions(mrb, self)&FixedEncoding != 0).Value()
	}
	opts := ivOptions(mrb, self)
	if opts&NoEncoding != 0 {
		return rt.False.Value()
	}
	return rt.Bool(opts&FixedEncoding != 0 || !isASCII(ivString(mrb, self, "@source"))).Value()
}
