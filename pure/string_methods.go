// Ruby methods of String.
// Port of: src/string.c, mrbgems/mruby-string-ext

package pure

import (
	"bytes"
	"strings"
	"unicode/utf8"
)

func (mrb *MrbState) initString() {
	sc := mrb.stringClass
	mrb.DefineMethodV(sc, "initialize", func(mrb *MrbState, self Value) Value {
		if a := mrb.GetArgs(); len(a) > 0 {
			self.str().b = append([]byte(nil), a[0].Bytes()...)
		}
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "to_s", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(sc, "to_str", func(mrb *MrbState, self Value) Value { return self }, ArgsNone())
	mrb.DefineMethodV(sc, "inspect", func(mrb *MrbState, self Value) Value { return mrb.StrNew(StrInspect(self.str().b)) }, ArgsNone())
	mrb.DefineMethodV(sc, "to_sym", func(mrb *MrbState, self Value) Value { return SymbolValue(mrb.InternBytes(self.str().b)) }, ArgsNone())
	mrb.DefineMethodV(sc, "intern", func(mrb *MrbState, self Value) Value { return SymbolValue(mrb.InternBytes(self.str().b)) }, ArgsNone())
	mrb.DefineMethodV(sc, "length", strLength, ArgsNone())
	mrb.DefineMethodV(sc, "ljust", func(mrb *MrbState, self Value) Value { return strJust(mrb, self, false) }, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "rjust", func(mrb *MrbState, self Value) Value { return strJust(mrb, self, true) }, ArgsArg(1, 1))
	// +str: self, or an unfrozen copy; -str: self, or a frozen copy
	mrb.DefineMethodV(sc, "+@", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.StrNewBytes(self.str().b)
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(sc, "-@", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return self
		}
		v := mrb.StrNewBytes(self.str().b)
		v.basic().frozen = true
		return v
	}, ArgsNone())
	mrb.DefineMethodV(sc, "size", strLength, ArgsNone())
	mrb.DefineMethodV(sc, "bytesize", func(mrb *MrbState, self Value) Value { return IntValue(int64(len(self.str().b))) }, ArgsNone())
	mrb.DefineMethodV(sc, "+", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTString {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into String", mrb.typeNameForError(o))
		}
		return mrb.strValue(append(append([]byte(nil), self.str().b...), o.str().b...))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "*", func(mrb *MrbState, self Value) Value {
		n := mrb.GetArgsFirst().Int()
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "negative argument")
		}
		return mrb.strValue(bytes.Repeat(self.str().b, int(n)))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "<<", strConcat, ArgsReq(1))
	mrb.DefineMethodV(sc, "concat", strConcat, ArgsAny())
	mrb.DefineMethodV(sc, "==", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		return BoolValue(o.Type() == MrbTTString && bytes.Equal(self.str().b, o.str().b))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "eql?", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		return BoolValue(o.Type() == MrbTTString && bytes.Equal(self.str().b, o.str().b))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "<=>", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTString {
			return nilValue
		}
		return IntValue(int64(bytes.Compare(self.str().b, o.str().b)))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "hash", func(mrb *MrbState, self Value) Value {
		var h uint64 = 14695981039346656037
		for _, c := range self.str().b {
			h ^= uint64(c)
			h *= 1099511628211
		}
		return IntValue(int64(h >> 2))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "upcase", func(mrb *MrbState, self Value) Value { return mrb.StrNew(strings.ToUpper(self.String())) }, ArgsNone())
	mrb.DefineMethodV(sc, "downcase", func(mrb *MrbState, self Value) Value { return mrb.StrNew(strings.ToLower(self.String())) }, ArgsNone())
	mrb.DefineMethodV(sc, "reverse", func(mrb *MrbState, self Value) Value {
		r := []rune(self.String())
		for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
			r[i], r[j] = r[j], r[i]
		}
		return mrb.StrNew(string(r))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "empty?", func(mrb *MrbState, self Value) Value { return BoolValue(len(self.str().b) == 0) }, ArgsNone())
	mrb.DefineMethodV(sc, "include?", func(mrb *MrbState, self Value) Value {
		return BoolValue(bytes.Contains(self.str().b, mrb.GetArgsFirst().Bytes()))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "start_with?", func(mrb *MrbState, self Value) Value {
		for _, a := range mrb.GetArgs() {
			if bytes.HasPrefix(self.str().b, a.Bytes()) {
				return trueValue
			}
		}
		return falseValue
	}, ArgsAny())
	mrb.DefineMethodV(sc, "end_with?", func(mrb *MrbState, self Value) Value {
		for _, a := range mrb.GetArgs() {
			if bytes.HasSuffix(self.str().b, a.Bytes()) {
				return trueValue
			}
		}
		return falseValue
	}, ArgsAny())
	mrb.DefineMethodV(sc, "strip", func(mrb *MrbState, self Value) Value {
		return mrb.StrNewBytes(bytes.TrimSpace(self.str().b))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "split", func(mrb *MrbState, self Value) Value {
		var parts []string
		if a := mrb.GetArgs(); len(a) > 0 && a[0].Type() == MrbTTString && a[0].String() != " " {
			parts = strings.Split(self.String(), a[0].String())
			for len(parts) > 0 && parts[len(parts)-1] == "" {
				parts = parts[:len(parts)-1]
			}
		} else {
			parts = strings.Fields(self.String())
		}
		out := make([]Value, len(parts))
		for i, p := range parts {
			out[i] = mrb.StrNew(p)
		}
		return mrb.aryValue(out)
	}, ArgsOpt(2))
	mrb.DefineMethodV(sc, "to_i", func(mrb *MrbState, self Value) Value {
		s := strings.TrimSpace(self.String())
		n, neg, i := int64(0), false, 0
		if i < len(s) && (s[i] == '-' || s[i] == '+') {
			neg = s[i] == '-'
			i++
		}
		for ; i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == '_'); i++ {
			if s[i] != '_' {
				n = n*10 + int64(s[i]-'0')
			}
		}
		if neg {
			n = -n
		}
		return IntValue(n)
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "[]", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		r := []rune(self.String())
		if len(a) == 0 || !a[0].IsInt() {
			return nilValue
		}
		i := int(a[0].Int())
		if i < 0 {
			i += len(r)
		}
		n := 1
		if len(a) > 1 {
			n = int(a[1].Int())
		}
		if i < 0 || i > len(r) || n < 0 || (len(a) == 1 && i == len(r)) {
			return nilValue
		}
		if i+n > len(r) {
			n = len(r) - i
		}
		return mrb.StrNew(string(r[i : i+n]))
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "freeze", func(mrb *MrbState, self Value) Value { self.basic().frozen = true; return self }, ArgsNone())
	mrb.DefineMethodV(sc, "dup", func(mrb *MrbState, self Value) Value { return mrb.StrNewBytes(self.str().b) }, ArgsNone())
	mrb.DefineMethodV(sc, "each_char", func(mrb *MrbState, self Value) Value {
		blk := mrb.GetArgsBlock()
		for _, r := range self.String() {
			if _, err := mrb.Yield(blk, mrb.StrNew(string(r))); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(sc, "chars", func(mrb *MrbState, self Value) Value {
		var out []Value
		for _, r := range self.String() {
			out = append(out, mrb.StrNew(string(r)))
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	mrb.DefineMethodV(sc, "byteindex", func(mrb *MrbState, self Value) Value {
		return strIndex(mrb, self, true)
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "index", func(mrb *MrbState, self Value) Value {
		return strIndex(mrb, self, false)
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "getbyte", func(mrb *MrbState, self Value) Value {
		i := int(mrb.GetArgsFirst().Int())
		b := self.str().b
		if i < 0 {
			i += len(b)
		}
		if i < 0 || i >= len(b) {
			return nilValue
		}
		return IntValue(int64(b[i]))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "byteslice", strByteslice, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "replace", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen String")
		}
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTString {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into String", mrb.typeNameForError(o))
		}
		self.str().b = append(self.str().b[:0], o.str().b...)
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "__sub_replace", strSubReplace, ArgsReq(3))
}

func strIndex(mrb *MrbState, self Value, byBytes bool) Value {
	a := mrb.GetArgs()
	if a[0].Type() != MrbTTString {
		return mrb.Raisef(mrb.typeError, "type mismatch: %s given", mrb.typeNameForError(a[0]))
	}
	sub := a[0].str().b
	b := self.str().b
	off := 0
	if len(a) > 1 {
		off = int(a[1].Int())
	}
	if byBytes {
		if off < 0 {
			off += len(b)
		}
		if off < 0 || off > len(b) {
			return nilValue
		}
		idx := bytes.Index(b[off:], sub)
		if idx < 0 {
			return nilValue
		}
		return IntValue(int64(off + idx))
	}
	r := []rune(string(b))
	if off < 0 {
		off += len(r)
	}
	if off < 0 || off > len(r) {
		return nilValue
	}
	boff := len(string(r[:off]))
	idx := bytes.Index(b[boff:], sub)
	if idx < 0 {
		return nilValue
	}
	return IntValue(int64(off + utf8.RuneCount(b[boff:boff+idx])))
}

func strByteslice(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	b := self.str().b
	if len(a) == 1 && a[0].Type() == MrbTTRange {
		r := a[0].rng()
		beg := int(r.beg.Int())
		if beg < 0 {
			beg += len(b)
		}
		if beg < 0 || beg > len(b) {
			return nilValue
		}
		if r.end.IsNil() {
			return mrb.StrNewBytes(b[beg:])
		}
		end := int(r.end.Int())
		if end < 0 {
			end += len(b)
		}
		if !r.excl {
			end++
		}
		if end < beg {
			return mrb.StrNew("")
		}
		if end > len(b) {
			end = len(b)
		}
		return mrb.StrNewBytes(b[beg:end])
	}
	i := int(a[0].Int())
	if i < 0 {
		i += len(b)
	}
	n := 1
	if len(a) > 1 {
		n = int(a[1].Int())
	}
	if i < 0 || i > len(b) || n < 0 || (len(a) == 1 && i == len(b)) {
		return nilValue
	}
	if i+n > len(b) {
		n = len(b) - i
	}
	return mrb.StrNewBytes(b[i : i+n])
}

func strSubReplace(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	if a[0].Type() != MrbTTString || a[1].Type() != MrbTTString {
		return mrb.Raise(mrb.typeError, "no implicit conversion into String")
	}
	rep, pat := a[0].str().b, a[1].str().b
	found := int(a[2].Int())
	b := self.str().b
	if found < 0 || len(b) < found {
		return mrb.Raise(mrb.runtimeError, "argument out of range")
	}
	var out []byte
	for i := 0; i < len(rep); i++ {
		if rep[i] != '\\' || i+1 == len(rep) {
			out = append(out, rep[i])
			continue
		}
		i++
		switch rep[i] {
		case '\\':
			out = append(out, '\\')
		case '`':
			out = append(out, b[:found]...)
		case '&', '0':
			out = append(out, pat...)
		case '\'':
			off := found + len(pat)
			if len(b) > off {
				out = append(out, b[off:]...)
			}
		case '1', '2', '3', '4', '5', '6', '7', '8', '9':
			// no Regexp sub-group match
		default:
			out = append(out, '\\', rep[i])
		}
	}
	return mrb.StrNewBytes(out)
}

// strJust is String#ljust/#rjust: pad to width characters with padstr
// (" " by default) on the right (ljust) or left (rjust).
func strJust(mrb *MrbState, self Value, right bool) Value {
	a := mrb.GetArgs()
	width := int(a[0].Int())
	pad := []byte(" ")
	if len(a) > 1 {
		if a[1].Type() != MrbTTString {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into String", mrb.typeNameForError(a[1]))
		}
		pad = a[1].str().b
		if len(pad) == 0 {
			return mrb.Raise(mrb.argumentError, "zero width padding")
		}
	}
	b := self.str().b
	n := width - utf8.RuneCount(b)
	if n <= 0 {
		return mrb.StrNewBytes(b)
	}
	padRunes := []rune(string(pad))
	fill := make([]rune, n)
	for i := range fill {
		fill[i] = padRunes[i%len(padRunes)]
	}
	if right {
		return mrb.StrNew(string(fill) + string(b))
	}
	return mrb.StrNew(string(b) + string(fill))
}

func strLength(mrb *MrbState, self Value) Value {
	return IntValue(int64(utf8.RuneCount(self.str().b)))
}

func strConcat(mrb *MrbState, self Value) Value {
	if self.basic().frozen {
		return mrb.RaiseError(mrb.frozenErr(self))
	}
	for _, o := range mrb.GetArgs() {
		switch o.Type() {
		case MrbTTString:
			self.str().b = append(self.str().b, o.str().b...)
		case MrbTTInteger:
			self.str().b = utf8.AppendRune(self.str().b, rune(o.Int()))
		default:
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into String", mrb.typeNameForError(o))
		}
	}
	return self
}
