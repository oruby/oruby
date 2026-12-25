// Ruby methods of String.
// Port of: src/string.c, mrbgems/mruby-string-ext

package pure

import (
	"bytes"
	"encoding/hex"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (mrb *MrbState) initString() {
	sc := mrb.stringClass
	mrb.DefineClassMethodV(sc, "try_convert", func(mrb *MrbState, _ Value) Value {
		return mrb.tryConvert(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
	}, ArgsReq(1))
	// String.new(str = "", encoding: nil, capacity: nil): with no str the
	// string is binary, with one it has str's encoding, unless encoding:
	mrb.DefineMethodV(sc, "initialize", func(mrb *MrbState, self Value) Value {
		var enc Value = nilValue
		reqCap := 0
		if kw := mrb.KeywordArgsValue(); kw.Type() == MrbTTHash {
			encSym, capSym := SymbolValue(mrb.Intern("encoding")), SymbolValue(mrb.Intern("capacity"))
			var unknown Value = nilValue
			kw.hash().each(func(k, _ Value) bool {
				if k != encSym && k != capSym {
					unknown = k
					return false
				}
				return true
			})
			if !unknown.IsNil() {
				return mrb.Raisef(mrb.argumentError, "unknown keyword: %s", mrb.inspectString(unknown))
			}
			enc, _ = kw.hash().get(mrb, encSym)
			if c, _ := kw.hash().get(mrb, capSym); !c.IsNil() {
				ci, err := mrb.convertType(c, MrbTTInteger, "Integer", "to_int")
				if err != nil {
					return mrb.RaiseError(err)
				}
				if n := int(ci.Int()); n > 0 {
					reqCap = n
				}
			}
		}
		a := mrb.positionalArgs()
		if len(a) == 0 {
			rs := self.str()
			if reqCap > 0 {
				rs.b = make([]byte, 0, reqCap)
				rs.flags &^= strFlagShared
			}
			if mrb.KeywordArgsValue().Type() == MrbTTHash || len(rs.b) == 0 {
				rs.flags = rs.flags&^strEncodingMask | strFlagBinary
			}
		}
		if len(a) > 0 {
			arg := a[0]
			rs := self.str()
			if arg.Type() == MrbTTString {
				src := arg.str()
				if reqCap > len(src.b) {
					rs.b = make([]byte, len(src.b), reqCap)
					copy(rs.b, src.b)
					rs.flags &^= strFlagShared
				} else {
					// Symmetric CoW: share the backing buffer until either side mutates.
					rs.b = src.b[:len(src.b):len(src.b)]
					rs.flags |= strFlagShared
					if !arg.basic().frozen {
						src.flags |= strFlagShared
					}
				}
				// the copy has the argument's encoding (rb_str_replace)
				rs.flags = rs.flags&^strEncodingMask | src.flags&strEncodingMask
			} else {
				b := arg.Bytes()
				if reqCap > len(b) {
					rs.b = make([]byte, len(b), reqCap)
					copy(rs.b, b)
				} else {
					rs.b = cloneBytes(b)
				}
				rs.flags &^= strFlagShared
			}
		}
		if !enc.IsNil() {
			if _, err := mrb.Funcall(self, "force_encoding", enc); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsOpt(1)|ArgsKey(0, true))
	// rb_str_to_s: a String is itself, a subclass's a String copy (with its
	// encoding), which is what makes ActiveSupport::SafeBuffer#gsub's
	// to_str.gsub reach String#gsub rather than itself
	strToS := func(mrb *MrbState, self Value) Value {
		if realClass(mrb.basicClass(self.basic())) == mrb.stringClass {
			return self
		}
		v := mrb.strValue(append([]byte(nil), self.str().b...))
		v.basic().flags |= self.str().flags & strEncodingMask
		return v
	}
	mrb.DefineMethodRaw(sc, mrb.Intern("to_s"), Method{Func: strToS, Aspec: ArgsNone(), special: methodStrToS})
	mrb.DefineMethodRaw(sc, mrb.Intern("to_str"), Method{Func: strToS, Aspec: ArgsNone(), special: methodStrToS})
	mrb.DefineMethodV(sc, "inspect", func(mrb *MrbState, self Value) Value { return mrb.StrNew(StrInspect(self.str().b)) }, ArgsNone())
	mrb.DefineMethodV(sc, "dump", func(mrb *MrbState, self Value) Value {
		out := mrb.StrNew(quoteRubyString(self.str().b, true, StrBinary(self)))
		out.str().flags |= self.str().flags & strFlagBinary
		return out
	}, ArgsNone())
	mrb.DefineMethodV(sc, "to_sym", func(mrb *MrbState, self Value) Value { return SymbolValue(mrb.InternBytes(self.str().b)) }, ArgsNone())
	mrb.DefineMethodV(sc, "intern", func(mrb *MrbState, self Value) Value { return SymbolValue(mrb.InternBytes(self.str().b)) }, ArgsNone())
	mrb.DefineMethodV(sc, "length", strLength, ArgsNone())
	mrb.DefineMethodV(sc, "ljust", func(mrb *MrbState, self Value) Value { return strJust(mrb, self, 'l') }, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "rjust", func(mrb *MrbState, self Value) Value { return strJust(mrb, self, 'r') }, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "center", func(mrb *MrbState, self Value) Value { return strJust(mrb, self, 'c') }, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "delete", strDelete, ArgsRest())
	mrb.DefineMethodV(sc, "delete!", strDeleteBang, ArgsRest())
	mrb.DefineMethodV(sc, "squeeze", strSqueeze, ArgsAny())
	mrb.DefineMethodV(sc, "squeeze!", strSqueezeBang, ArgsAny())
	mrb.DefineMethodV(sc, "prepend", strPrepend, ArgsAny())
	// +str: self, or an unfrozen copy; -str: self, or a frozen copy
	mrb.DefineMethodV(sc, "+@", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			src := self.str().b
			v := mrb.strValue(src[:len(src):len(src)])
			v.basic().flags |= strFlagShared | (self.str().flags & strJapaneseMask)
			return v
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodRaw(sc, mrb.sym.uminus, Method{Func: func(mrb *MrbState, self Value) Value {
		// rb_str_uminus: a plain UTF-8 String is interned (one frozen String per
		// content); a subclass's, binary, or one with instance variables is frozen
		if b := self.basic(); b.classID == classIDOf(mrb.stringClass) && !b.hasGenericIV && b.flags&strEncodingMask == 0 {
			return mrb.internString(self)
		}
		if self.basic().frozen {
			return self
		}
		v := mrb.StrNewBytes(self.str().b)
		v.basic().classID = self.basic().classID // a frozen copy of the subclass instance
		v.basic().flags = self.basic().flags
		v.basic().frozen = true
		return v
	}, Aspec: ArgsNone(), special: methodStrUminus})
	mrb.DefineMethodV(sc, "size", strLength, ArgsNone())
	mrb.DefineMethodRaw(sc, mrb.Intern("bytesize"), Method{
		Func:  func(mrb *MrbState, self Value) Value { return IntValue(int64(len(self.str().b))) },
		Aspec: ArgsNone(), special: methodStrBytesize,
	})
	mrb.DefineMethodV(sc, "+", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTString {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into String", mrb.typeNameForError(o))
		}
		ab, ob := self.str().b, o.str().b
		out := make([]byte, len(ab)+len(ob))
		copy(out, ab)
		copy(out[len(ab):], ob)
		v := mrb.strValue(out)
		v.str().flags |= strResultEnc(self.str(), o.str())
		return v
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "*", func(mrb *MrbState, self Value) Value {
		n := mrb.GetArgsFirst().Int()
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "negative argument")
		}
		v := mrb.strValue(bytes.Repeat(self.str().b, int(n)))
		v.str().flags |= self.str().flags & strEncodingMask
		return v
	}, ArgsReq(1))
	mrb.DefineMethodRaw(sc, mrb.Intern("<<"), Method{Func: strConcat, Aspec: ArgsReq(1), special: methodStrConcat})
	mrb.DefineMethodRaw(sc, mrb.Intern("concat"), Method{Func: strConcat, Aspec: ArgsAny(), special: methodStrConcat})
	mrb.DefineMethodRaw(sc, mrb.sym.eq, Method{Func: func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() == MrbTTString {
			return BoolValue(bytes.Equal(self.str().b, o.str().b))
		}
		return mrb.strEqOther(self, o)
	}, Aspec: ArgsReq(1), special: methodStrEq})
	mrb.DefineMethodV(sc, "eql?", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		return BoolValue(o.Type() == MrbTTString && bytes.Equal(self.str().b, o.str().b))
	}, ArgsReq(1))
	mrb.DefineMethodRaw(sc, mrb.Intern("<=>"), Method{Func: func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTString {
			return mrb.strCmpOther(self, o)
		}
		return IntValue(int64(bytes.Compare(self.str().b, o.str().b)))
	}, Aspec: ArgsReq(1), special: methodBuiltinCmp})
	mrb.DefineMethodV(sc, "hash", func(mrb *MrbState, self Value) Value {
		var h uint64 = 14695981039346656037
		for _, c := range self.str().b {
			h ^= uint64(c)
			h *= 1099511628211
		}
		return IntValue(int64(h >> 2))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "upcase", func(mrb *MrbState, self Value) Value {
		if args := mrb.GetArgs(); len(args) > 0 {
			out, err := mrb.strCaseOpts(self, args, true)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.strValue(out)
		}
		if out, ok := asciiCaseBytes(self.str().b, true); ok {
			return mrb.strValue(out)
		}
		return mrb.StrNew(strings.ToUpper(self.String()))
	}, ArgsAny())
	mrb.DefineMethodV(sc, "downcase", func(mrb *MrbState, self Value) Value {
		if args := mrb.GetArgs(); len(args) > 0 {
			out, err := mrb.strCaseOpts(self, args, false)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.strValue(out)
		}
		if out, ok := asciiCaseBytes(self.str().b, false); ok {
			return mrb.strValue(out)
		}
		return mrb.StrNew(strings.ToLower(self.String()))
	}, ArgsAny())
	mrb.DefineMethodV(sc, "upcase!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen String")
		}
		if args := mrb.GetArgs(); len(args) > 0 {
			return mrb.strCaseOptsBang(self, args, true)
		}
		rs := self.str()
		if changed, ascii := asciiCaseInPlace(rs, true); ascii {
			if !changed {
				return nilValue
			}
			return self
		}
		orig := self.String()
		up := strings.ToUpper(orig)
		if up == orig {
			return nilValue
		}
		rs.b = []byte(up)
		rs.flags &^= strFlagShared
		return self
	}, ArgsAny())
	mrb.DefineMethodV(sc, "downcase!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen String")
		}
		if args := mrb.GetArgs(); len(args) > 0 {
			return mrb.strCaseOptsBang(self, args, false)
		}
		rs := self.str()
		if changed, ascii := asciiCaseInPlace(rs, false); ascii {
			if !changed {
				return nilValue
			}
			return self
		}
		orig := self.String()
		lo := strings.ToLower(orig)
		if lo == orig {
			return nilValue
		}
		rs.b = []byte(lo)
		rs.flags &^= strFlagShared
		return self
	}, ArgsAny())
	mrb.DefineMethodV(sc, "chop", func(mrb *MrbState, self Value) Value {
		b := self.str().b
		if len(b) == 0 {
			return mrb.StrNew("")
		}
		if len(b) >= 2 && b[len(b)-2] == '\r' && b[len(b)-1] == '\n' {
			return mrb.StrNewBytes(b[:len(b)-2])
		}
		_, sz := utf8.DecodeLastRune(b)
		return mrb.StrNewBytes(b[:len(b)-sz])
	}, ArgsNone())
	mrb.DefineMethodV(sc, "to_f", func(mrb *MrbState, self Value) Value {
		return FloatValue(strToF(self.String()))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "reverse", func(mrb *MrbState, self Value) Value {
		cs := strCharSpan(self)
		b := self.str().b
		out := make([]byte, 0, len(b))
		for i := cs.n() - 1; i >= 0; i-- {
			out = append(out, b[cs.off(i):cs.off(i+1)]...)
		}
		v := mrb.StrNewBytes(out)
		v.basic().flags |= self.str().flags & strEncodingMask
		return v
	}, ArgsNone())
	mrb.DefineMethodRaw(sc, mrb.Intern("empty?"), Method{Func: func(mrb *MrbState, self Value) Value { return BoolValue(len(self.str().b) == 0) }, Aspec: ArgsNone(), special: methodStrEmptyP})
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
	stripBang := func(trim func([]byte) []byte) func(*MrbState, Value) Value {
		return func(mrb *MrbState, self Value) Value {
			if err := mrb.CheckFrozen(self); err != nil {
				return mrb.RaiseError(err)
			}
			orig := self.str().b
			next := trim(orig)
			if len(next) == len(orig) {
				return nilValue
			}
			self.str().b = append([]byte(nil), next...)
			return self
		}
	}
	isAsciiSpace := func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f' || r == 0
	}
	trimLeftSpace := func(b []byte) []byte { return bytes.TrimLeftFunc(b, isAsciiSpace) }
	trimRightSpace := func(b []byte) []byte { return bytes.TrimRightFunc(b, isAsciiSpace) }
	mrb.DefineMethodV(sc, "strip!", stripBang(bytes.TrimSpace), ArgsNone())
	mrb.DefineMethodV(sc, "lstrip", func(mrb *MrbState, self Value) Value {
		return mrb.StrNewBytes(trimLeftSpace(self.str().b))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "lstrip!", stripBang(trimLeftSpace), ArgsNone())
	mrb.DefineMethodV(sc, "rstrip", func(mrb *MrbState, self Value) Value {
		return mrb.StrNewBytes(trimRightSpace(self.str().b))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "rstrip!", stripBang(trimRightSpace), ArgsNone())
	strChompBytes := func(b []byte, hasSep bool, sep []byte) ([]byte, bool) {
		if !hasSep {
			if len(b) >= 2 && b[len(b)-2] == '\r' && b[len(b)-1] == '\n' {
				return b[:len(b)-2], true
			}
			if len(b) >= 1 && (b[len(b)-1] == '\n' || b[len(b)-1] == '\r') {
				return b[:len(b)-1], true
			}
			return b, false
		}
		if len(sep) == 0 {
			out := b
			for len(out) > 0 {
				if len(out) >= 2 && out[len(out)-2] == '\r' && out[len(out)-1] == '\n' {
					out = out[:len(out)-2]
				} else if out[len(out)-1] == '\n' {
					out = out[:len(out)-1]
				} else {
					break
				}
			}
			return out, len(out) != len(b)
		}
		if bytes.HasSuffix(b, sep) {
			return b[:len(b)-len(sep)], true
		}
		return b, false
	}
	mrb.DefineMethodV(sc, "chomp", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		hasSep := len(args) > 0 && !args[0].IsNil()
		var sep []byte
		if hasSep {
			sv, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			sep = sv.str().b
		}
		out, _ := strChompBytes(self.str().b, hasSep, sep)
		return mrb.StrNewBytes(out)
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "chomp!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		args := mrb.GetArgs()
		hasSep := len(args) > 0 && !args[0].IsNil()
		var sep []byte
		if hasSep {
			sv, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			sep = sv.str().b
		}
		out, changed := strChompBytes(self.str().b, hasSep, sep)
		if !changed {
			return nilValue
		}
		self.str().b = append([]byte(nil), out...)
		return self
	}, ArgsOpt(1))
	splitLines := func(mrb *MrbState, self Value) ([]Value, error) {
		sep := "\n"
		if a := mrb.GetArgs(); len(a) > 0 && a[0].Type() == MrbTTString {
			sep = a[0].String()
		}
		s := self.String()
		if s == "" {
			return nil, nil
		}
		if sep == "" {
			return []Value{self}, nil
		}
		var out []Value
		for len(s) > 0 {
			idx := strings.Index(s, sep)
			if idx < 0 {
				out = append(out, mrb.StrNew(s))
				break
			}
			end := idx + len(sep)
			out = append(out, mrb.StrNew(s[:end]))
			s = s[end:]
		}
		return out, nil
	}
	mrb.DefineMethodV(sc, "lines", func(mrb *MrbState, self Value) Value {
		lines, err := splitLines(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if blk := mrb.iterBlock(); !blk.IsNil() {
			for _, ln := range lines {
				if _, err := mrb.Yield(blk, ln); err != nil {
					return mrb.RaiseError(err)
				}
			}
			return self
		}
		return mrb.aryValue(lines)
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "each_line", func(mrb *MrbState, self Value) Value {
		lines, err := splitLines(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		blk := mrb.iterBlock()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each_line")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		for _, ln := range lines {
			if _, err := mrb.Yield(blk, ln); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "%", func(mrb *MrbState, self Value) Value {
		arg := mrb.GetArgsFirst()
		var fargs []Value
		if arg.Type() == MrbTTArray {
			fargs = make([]Value, 1+len(arg.ary().a))
			fargs[0] = self
			copy(fargs[1:], arg.ary().a)
		} else {
			fargs = []Value{self, arg}
		}
		v, err := mrb.FuncallArgv(mrb.topSelf, mrb.Intern("format"), fargs, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "delete_prefix", func(mrb *MrbState, self Value) Value {
		pre, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.StrNewBytes(bytes.TrimPrefix(self.str().b, pre.str().b))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "delete_prefix!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		pre, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !bytes.HasPrefix(self.str().b, pre.str().b) {
			return nilValue
		}
		self.str().b = append([]byte(nil), self.str().b[len(pre.str().b):]...)
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "delete_suffix", func(mrb *MrbState, self Value) Value {
		suf, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.StrNewBytes(bytes.TrimSuffix(self.str().b, suf.str().b))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "delete_suffix!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		suf, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !bytes.HasSuffix(self.str().b, suf.str().b) {
			return nilValue
		}
		self.str().b = append([]byte(nil), self.str().b[:len(self.str().b)-len(suf.str().b)]...)
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "casecmp", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if other.Type() != MrbTTString {
			sv, err := mrb.convertType(other, MrbTTString, "String", "to_str")
			if err != nil {
				return nilValue
			}
			other = sv
		}
		a, b := strings.ToLower(self.String()), strings.ToLower(other.String())
		return IntValue(int64(strings.Compare(a, b)))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "casecmp?", func(mrb *MrbState, self Value) Value {
		other := mrb.GetArgsFirst()
		if other.Type() != MrbTTString {
			sv, err := mrb.convertType(other, MrbTTString, "String", "to_str")
			if err != nil {
				return nilValue
			}
			other = sv
		}
		return BoolValue(strings.EqualFold(self.String(), other.String()))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "ascii_only?", func(mrb *MrbState, self Value) Value {
		for _, c := range self.str().b {
			if c >= 0x80 {
				return falseValue
			}
		}
		return trueValue
	}, ArgsNone())
	mrb.DefineMethodV(sc, "valid_encoding?", func(mrb *MrbState, self Value) Value {
		if StrBinary(self) {
			return trueValue
		}
		if flags := self.str().flags; flags&strJapaneseMask != 0 {
			return BoolValue(japaneseValid(self.str().b, flags))
		}
		if enc := mrb.GetIV(self, "@__enc"); !enc.IsNil() {
			name := enc.String()
			switch name {
			case "ASCII-8BIT", "BINARY":
				return trueValue
			case "US-ASCII":
				for _, c := range self.str().b {
					if c >= 0x80 {
						return falseValue
					}
				}
				return trueValue
			}
		}
		return BoolValue(utf8.Valid(self.str().b))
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
		base := int64(10)
		if args := mrb.GetArgs(); len(args) > 0 {
			bv, err := mrb.convertType(args[0], MrbTTInteger, "Integer", "to_int")
			if err != nil {
				return mrb.RaiseError(err)
			}
			base = bv.Int64()
			if base < 0 || base == 1 || base > 36 {
				return mrb.Raisef(mrb.argumentError, "invalid radix %d", base)
			}
		}
		return mrb.strToInum(self.String(), int(base))
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "hex", func(mrb *MrbState, self Value) Value {
		s := strings.TrimLeft(self.String(), " \t\r\n\f\v")
		sign := ""
		if len(s) != 0 && (s[0] == '-' || s[0] == '+') {
			sign, s = s[:1], s[1:]
		}
		if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
			s = s[2:]
		}
		isDigit := func(c byte) bool {
			return c >= '0' && c <= '9' || (c|0x20) >= 'a' && (c|0x20) <= 'f'
		}
		i := 0
		for i < len(s) {
			if !isDigit(s[i]) && !(s[i] == '_' && i > 0 && i+1 < len(s) && isDigit(s[i+1])) {
				break
			}
			i++
		}
		digits := sign + strings.ReplaceAll(s[:i], "_", "")
		if n, err := strconv.ParseInt(digits, 16, 64); err == nil {
			return IntValue(n)
		}
		if n, ok := new(big.Int).SetString(digits, 16); ok {
			return mrb.bigValue(n)
		}
		return IntValue(0)
	}, ArgsNone())
	aref := func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if StrBinary(self) {
			b := self.str().b
			enc := self.str().flags & strEncodingMask
			newBin := func(slice []byte) Value {
				v := mrb.StrNewBytes(slice)
				v.basic().flags |= enc
				return v
			}
			if len(a) == 1 && a[0].Type() == MrbTTRange {
				rng := a[0].rng()
				beg := int(rng.beg.Int())
				if beg < 0 {
					beg += len(b)
				}
				if beg < 0 || beg > len(b) {
					return nilValue
				}
				if rng.end.IsNil() {
					return newBin(b[beg:])
				}
				end := int(rng.end.Int())
				if end < 0 {
					end += len(b)
				}
				if !rng.excl {
					end++
				}
				if end < beg {
					return newBin(nil)
				}
				if end > len(b) {
					end = len(b)
				}
				return newBin(b[beg:end])
			}
			if len(a) == 1 && a[0].Type() == MrbTTString {
				if bytes.Contains(b, a[0].str().b) {
					return newBin(a[0].str().b)
				}
				return nilValue
			}
			if len(a) == 0 || !a[0].IsInt() {
				return nilValue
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
			return newBin(b[i : i+n])
		}
		// character indexes: an invalid byte is one character, kept as is
		// (MRI's rb_enc_mbclen on a broken string)
		b := self.str().b
		cs := newCharSpan(b)
		nc := cs.n()
		sub := func(beg, end int) Value { return mrb.StrNewBytes(b[cs.off(beg):cs.off(end)]) }
		if len(a) == 1 && a[0].Type() == MrbTTRange {
			rng := a[0].rng()
			beg := int(rng.beg.Int())
			if beg < 0 {
				beg += nc
			}
			if beg < 0 || beg > nc {
				return nilValue
			}
			if rng.end.IsNil() {
				return sub(beg, nc)
			}
			end := int(rng.end.Int())
			if end < 0 {
				end += nc
			}
			if !rng.excl {
				end++
			}
			if end < beg {
				return mrb.StrNew("")
			}
			if end > nc {
				end = nc
			}
			return sub(beg, end)
		}
		if len(a) == 1 && a[0].Type() == MrbTTString {
			if bytes.Contains(b, a[0].str().b) {
				return mrb.StrNewBytes(a[0].str().b)
			}
			return nilValue
		}
		if len(a) == 0 || !a[0].IsInt() {
			return nilValue
		}
		i := int(a[0].Int())
		if i < 0 {
			i += nc
		}
		n := 1
		if len(a) > 1 {
			n = int(a[1].Int())
		}
		if i < 0 || i > nc || n < 0 || (len(a) == 1 && i == nc) {
			return nilValue
		}
		if i+n > nc {
			n = nc - i
		}
		return sub(i, i+n)
	}
	mrb.DefineMethodV(sc, "[]", aref, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "slice", aref, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "slice!", strSliceBang, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "partition", strPartition, ArgsReq(1))
	mrb.DefineMethodV(sc, "rpartition", strRpartition, ArgsReq(1))
	mrb.DefineMethodV(sc, "[]=", strAset, ArgsArg(2, 1))
	strCapitalize := func(s string) string {
		r := []rune(strings.ToLower(s))
		if len(r) > 0 {
			r = append([]rune(strings.ToUpper(string(r[0]))), r[1:]...)
		}
		return string(r)
	}
	mrb.DefineMethodV(sc, "capitalize", func(mrb *MrbState, self Value) Value {
		return mrb.StrNew(strCapitalize(self.String()))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "capitalize!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		orig := self.String()
		next := strCapitalize(orig)
		if next == orig {
			return nilValue
		}
		self.str().b = []byte(next)
		return self
	}, ArgsNone())
	mrb.DefineMethodV(sc, "count", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) == 0 {
			return mrb.Raise(mrb.argumentError, "wrong number of arguments (given 0, expected 1+)")
		}
		type matcher struct {
			negate bool
			set    map[rune]bool
		}
		matchers := make([]matcher, len(args))
		for i, a := range args {
			sv, err := mrb.convertType(a, MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			sel := sv.String()
			neg := len(sel) > 1 && sel[0] == '^'
			if neg {
				sel = sel[1:]
			}
			set := make(map[rune]bool)
			for _, r := range expandTrRunes(sel) {
				set[r] = true
			}
			matchers[i] = matcher{negate: neg, set: set}
		}
		var n int64
		for _, r := range self.String() {
			ok := true
			for _, m := range matchers {
				if m.set[r] == m.negate {
					ok = false
					break
				}
			}
			if ok {
				n++
			}
		}
		return IntValue(n)
	}, ArgsAny())
	mrb.DefineMethodV(sc, "ord", func(mrb *MrbState, self Value) Value {
		b := self.str().b
		if len(b) == 0 {
			return mrb.Raise(mrb.argumentError, "empty string")
		}
		r, _ := utf8.DecodeRune(b)
		if r == utf8.RuneError {
			return IntValue(int64(b[0]))
		}
		return IntValue(int64(r))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "tr", func(mrb *MrbState, self Value) Value {
		fromV, toV := mrb.GetArgs2()
		fromS, err := mrb.convertType(fromV, MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		toS, err := mrb.convertType(toV, MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		out, _ := strTranslate(self.String(), fromS.String(), toS.String())
		return mrb.StrNew(out)
	}, ArgsReq(2))
	mrb.DefineMethodV(sc, "tr!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		fromV, toV := mrb.GetArgs2()
		fromS, err := mrb.convertType(fromV, MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		toS, err := mrb.convertType(toV, MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		out, changed := strTranslate(self.String(), fromS.String(), toS.String())
		if !changed {
			return nilValue
		}
		self.str().b = []byte(out)
		return self
	}, ArgsReq(2))
	mrb.DefineMethodV(sc, "freeze", func(mrb *MrbState, self Value) Value { self.basic().frozen = true; return self }, ArgsNone())
	mrb.DefineMethodV(sc, "dup", func(mrb *MrbState, self Value) Value {
		if b := self.basic(); b.classID != classIDOf(mrb.stringClass) || b.hasGenericIV {
			return objDup(mrb, self) // a subclass's or one with ivars: Kernel#dup
		}
		v := mrb.StrNewBytes(self.str().b)
		v.basic().flags = self.basic().flags // the encoding
		return v
	}, ArgsNone())
	mrb.DefineMethodV(sc, "b", func(mrb *MrbState, self Value) Value {
		v := mrb.StrNewBytes(self.str().b)
		v.basic().flags |= strFlagBinary
		return v
	}, ArgsNone())
	encCls := mrb.DefineClass("Encoding", mrb.objectClass)
	encErr := mrb.DefineClass("EncodingError", mrb.standardError)
	mrb.DefineClassUnder(encCls, "CompatibilityError", encErr)
	mrb.DefineClassUnder(encCls, "UndefinedConversionError", encErr)
	mrb.DefineClassUnder(encCls, "InvalidByteSequenceError", encErr)
	mrb.DefineClassUnder(encCls, "ConverterNotFoundError", encErr)
	encObj := func(name string, ascii bool) Value {
		o := mrb.allocObject(encCls)
		_ = mrb.SetIV(o, "@name", mrb.StrNew(name))
		_ = mrb.SetIV(o, "@ascii", BoolValue(ascii))
		return o
	}
	utf8Enc := encObj("UTF-8", true)
	binEnc := encObj("ASCII-8BIT", true)
	usAsciiEnc := encObj("US-ASCII", true)
	gb18030Enc := encObj("GB18030", true)
	utf16BEEnc := encObj("UTF-16BE", false)
	utf16LEEnc := encObj("UTF-16LE", false)
	utf32BEEnc := encObj("UTF-32BE", false)
	utf32LEEnc := encObj("UTF-32LE", false)
	iso88591Enc := encObj("ISO-8859-1", true)
	win1252Enc := encObj("Windows-1252", true)
	iso2022JpEnc := encObj("ISO-2022-JP", false)
	eucJpEnc := encObj("EUC-JP", true)
	sjisEnc := encObj("Shift_JIS", true)
	windows31JEnc := encObj("Windows-31J", true)
	utf7Enc := encObj("UTF-7", false)
	encCls.Const("UTF_8", utf8Enc)
	encCls.Const("ASCII_8BIT", binEnc)
	encCls.Const("BINARY", binEnc)
	encCls.Const("US_ASCII", usAsciiEnc)
	encCls.Const("ASCII", usAsciiEnc)
	encCls.Const("GB18030", gb18030Enc)
	encCls.Const("UTF_16BE", utf16BEEnc)
	encCls.Const("UTF_16LE", utf16LEEnc)
	encCls.Const("UTF_16", utf16BEEnc)
	encCls.Const("UTF_32BE", utf32BEEnc)
	encCls.Const("UTF_32LE", utf32LEEnc)
	encCls.Const("UTF_32", utf32BEEnc)
	encCls.Const("ISO_8859_1", iso88591Enc)
	encCls.Const("Windows_1252", win1252Enc)
	encCls.Const("ISO_2022_JP", iso2022JpEnc)
	encCls.Const("EUC_JP", eucJpEnc)
	encCls.Const("Shift_JIS", sjisEnc)
	encCls.Const("Windows_31J", windows31JEnc)
	encCls.Const("UTF_7", utf7Enc)
	// single-byte encodings: ISO-8859-1 and Windows-1252 keep their objects
	sbObjs := make([]Value, len(sbEncodings))
	for i, e := range sbEncodings {
		switch e.name {
		case "ISO-8859-1":
			sbObjs[i] = iso88591Enc
		case "Windows-1252":
			sbObjs[i] = win1252Enc
		default:
			sbObjs[i] = encObj(e.name, true)
		}
		names := append([]string{strings.ReplaceAll(e.name, "-", "_")}, e.consts...)
		for _, n := range names {
			for _, c := range []string{strings.ToUpper(n[:1]) + n[1:], strings.ToUpper(n)} {
				encCls.Const(c, sbObjs[i])
			}
		}
	}
	encCls.DefineMethod("inspect", func(mrb *MrbState, self Value) MrbValue {
		name := mrb.GetIV(self, "@name").String()
		switch name {
		case "ASCII-8BIT":
			return mrb.StrNew("#<Encoding:BINARY (ASCII-8BIT)>")
		case "ISO-2022-JP", "UTF-7", "UTF-16", "UTF-32":
			return mrb.StrNew("#<Encoding:" + name + " (dummy)>")
		}
		return mrb.StrNew("#<Encoding:" + name + ">")
	}, ArgsNone())
	encCls.DefineMethod("name", func(mrb *MrbState, self Value) MrbValue { return mrb.GetIV(self, "@name") }, ArgsNone())
	encCls.DefineMethod("to_s", func(mrb *MrbState, self Value) MrbValue { return mrb.GetIV(self, "@name") }, ArgsNone())
	encCls.DefineMethod("ascii_compatible?", func(mrb *MrbState, self Value) MrbValue { return mrb.GetIV(self, "@ascii") }, ArgsNone())
	encCls.DefineMethod("dummy?", func(mrb *MrbState, self Value) MrbValue {
		switch mrb.GetIV(self, "@name").String() {
		case "ISO-2022-JP", "UTF-7":
			return trueValue
		}
		return falseValue
	}, ArgsNone())
	encFind := func(name string) Value {
		switch strings.ToUpper(name) {
		case "ASCII-8BIT", "BINARY":
			return binEnc
		case "US-ASCII", "ASCII":
			return usAsciiEnc
		case "GB18030":
			return gb18030Enc
		case "UTF-16BE", "UTF-16":
			return utf16BEEnc
		case "UTF-16LE":
			return utf16LEEnc
		case "UTF-32BE", "UTF-32":
			return utf32BEEnc
		case "UTF-32LE":
			return utf32LEEnc
		case "ISO-8859-1", "LATIN1":
			return iso88591Enc
		case "WINDOWS-1252", "CP1252":
			return win1252Enc
		case "SHIFT_JIS":
			return sjisEnc
		case "WINDOWS-31J", "CP932", "SJIS":
			return windows31JEnc
		case "EUC-JP", "EUCJP":
			return eucJpEnc
		case "ISO-2022-JP":
			return iso2022JpEnc
		case "UTF-7":
			return utf7Enc
		default:
			if i, ok := sbByName[strings.ToUpper(name)]; ok {
				return sbObjs[i]
			}
			return nilValue
		case "UTF-8", "CP65001", "LOCALE", "EXTERNAL", "FILESYSTEM":
			return utf8Enc
		}
	}
	// findEnc is encFind of a name from Ruby: an unknown one raises
	findEnc := func(mrb *MrbState, name string) (Value, bool) {
		e := encFind(name)
		if e.IsNil() {
			mrb.Raisef(mrb.argumentError, "unknown encoding name - %s", name)
		}
		return e, !e.IsNil()
	}
	encCls.DefineClassMethod("find", func(mrb *MrbState, _ Value) MrbValue {
		if arg := mrb.GetArgsFirst(); arg.Type() == MrbTTObject {
			return arg // an Encoding
		} else {
			e, _ := findEnc(mrb, arg.String())
			return e
		}
	}, ArgsReq(1))
	encCls.DefineClassMethod("name_list", func(mrb *MrbState, _ Value) MrbValue {
		names := []string{"UTF-8", "ASCII-8BIT", "BINARY", "US-ASCII", "ASCII", "GB18030", "UTF-16BE", "UTF-16LE", "UTF-16", "UTF-32BE", "UTF-32LE", "UTF-32", "ISO-2022-JP", "EUC-JP", "EUCJP", "Shift_JIS", "Windows-31J", "CP932", "SJIS", "UTF-7"}
		for _, enc := range sbEncodings {
			names = append(names, enc.name)
			names = append(names, enc.aliases...)
		}
		return mrb.Value(names)
	}, ArgsNone())
	defaultExt := utf8Enc
	defaultInt := nilValue
	encCls.DefineClassMethod("default_external", func(mrb *MrbState, _ Value) MrbValue { return defaultExt }, ArgsNone())
	encCls.DefineClassMethod("default_external=", func(mrb *MrbState, _ Value) MrbValue {
		arg := mrb.GetArgsFirst()
		if arg.Type() == MrbTTObject {
			defaultExt = arg
		} else if e, ok := findEnc(mrb, arg.String()); ok {
			defaultExt = e
		} else {
			return nilValue
		}
		return defaultExt
	}, ArgsReq(1))
	encCls.DefineClassMethod("default_internal", func(mrb *MrbState, _ Value) MrbValue { return defaultInt }, ArgsNone())
	encCls.DefineClassMethod("default_internal=", func(mrb *MrbState, _ Value) MrbValue {
		arg := mrb.GetArgsFirst()
		if arg.IsNil() {
			defaultInt = nilValue
		} else if arg.Type() == MrbTTObject {
			defaultInt = arg
		} else if e, ok := findEnc(mrb, arg.String()); ok {
			defaultInt = e
		} else {
			return nilValue
		}
		return defaultInt
	}, ArgsReq(1))
	encCls.DefineClassMethod("locale_charmap", func(mrb *MrbState, _ Value) MrbValue { return mrb.StrNew("UTF-8") }, ArgsNone())
	mrb.DefineMethodV(sc, "encoding", func(mrb *MrbState, self Value) Value {
		if i, ok := sbIndex(self.str().flags); ok {
			return sbObjs[i]
		}
		switch self.str().flags & strEncodingMask {
		case strFlagBinary:
			return binEnc
		case strFlagShiftJIS:
			return sjisEnc
		case strFlagWindows31J:
			return windows31JEnc
		case strFlagEUCJP:
			return eucJpEnc
		default:
			return utf8Enc
		}
	}, ArgsNone())
	encodingFlag := func(mrb *MrbState, arg Value) uint32 {
		if arg.Type() == MrbTTObject {
			switch arg {
			case utf8Enc:
				return 0
			case binEnc:
				return strFlagBinary
			case sjisEnc:
				return strFlagShiftJIS
			case windows31JEnc:
				return strFlagWindows31J
			case eucJpEnc:
				return strFlagEUCJP
			}
			arg = mrb.GetIV(arg, "@name")
		}
		var name string
		if arg.Type() == MrbTTString {
			name = strUnsafeKey(arg.str().b)
		} else {
			name = arg.String()
		}
		switch {
		case strings.EqualFold(name, "ASCII-8BIT"), strings.EqualFold(name, "BINARY"):
			return strFlagBinary
		case strings.EqualFold(name, "UTF-8"), strings.EqualFold(name, "US-ASCII"):
			return 0
		case strings.EqualFold(name, "SHIFT_JIS"):
			return strFlagShiftJIS
		case strings.EqualFold(name, "WINDOWS-31J"), strings.EqualFold(name, "CP932"), strings.EqualFold(name, "SJIS"):
			return strFlagWindows31J
		case strings.EqualFold(name, "EUC-JP"), strings.EqualFold(name, "EUCJP"):
			return strFlagEUCJP
		}
		return sbFlags(name)
	}
	mrb.DefineMethodRaw(sc, mrb.Intern("force_encoding"), Method{Func: func(mrb *MrbState, self Value) Value {
		flags := encodingFlag(mrb, mrb.GetArgsFirst())
		self.str().flags = self.str().flags&^strEncodingMask | flags
		return self
	}, Aspec: ArgsReq(1), special: methodStrForceEncoding})
	// encode(dst = default, src = self's, **opts): transcodes between UTF-8,
	// single-byte and Japanese encodings; other targets only relabel.
	strApplyEnc := func(mrb *MrbState, dst Value) Value {
		args := mrb.positionalArgs()
		opts := mrb.KeywordArgsValue()
		if n := len(args); n > 0 && args[n-1].Type() == MrbTTHash {
			opts, args = args[n-1], args[:n-1]
		}
		s := dst.str()
		source := s.flags & strEncodingMask
		if len(args) > 1 && !args[1].IsNil() {
			source = encodingFlag(mrb, args[1])
			s.flags = s.flags&^strEncodingMask | source
		}
		target := source
		if len(args) > 0 && !args[0].IsNil() {
			target = encodingFlag(mrb, args[0])
		}
		if (source|target)&strJapaneseMask != 0 {
			return mrb.transcodeJapanese(dst, target)
		}
		_, srcSB := sbIndex(source)
		_, dstSB := sbIndex(target)
		switch {
		case source == target:
			// MRI scrubs a string encoded to its own encoding only with
			// invalid: :replace
			if source == 0 && opts.Type() == MrbTTHash && !utf8.Valid(s.b) {
				if o := mrb.encodeOptions(opts); o.invalidReplace {
					rep := []byte("\uFFFD")
					if o.hasReplace {
						rep = o.replace
					}
					s.b = scrubUTF8(s.b, rep)
					s.flags &^= strFlagShared
				}
			}
			return dst
		case (srcSB && (target == 0 || dstSB)) || (dstSB && source == 0):
			out, ok := mrb.sbTranscode(s.b, source, target, mrb.encodeOptions(opts))
			if !ok {
				return nilValue
			}
			s.b = out
			s.flags = s.flags&^(strEncodingMask|strFlagShared) | target
			return dst
		}
		s.flags = s.flags&^strEncodingMask | target
		return dst
	}
	mrb.DefineMethodV(sc, "encode", func(mrb *MrbState, self Value) Value {
		dup := mrb.StrNewBytes(self.str().b)
		dup.basic().flags = self.basic().flags & strEncodingMask
		return strApplyEnc(mrb, dup)
	}, ArgsAny())
	mrb.DefineMethodV(sc, "encode!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		return strApplyEnc(mrb, self)
	}, ArgsAny())
	strScrub := func(mrb *MrbState, self Value, inplace bool) Value {
		if inplace {
			if err := mrb.CheckFrozen(self); err != nil {
				return mrb.RaiseError(err)
			}
		}
		args := mrb.GetArgs()
		blk := mrb.GetArgsBlock()
		var repl []byte
		hasRepl := false
		if len(args) > 0 && !args[0].IsNil() {
			sv, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			repl = sv.str().b
			if !StrBinary(sv) && !utf8.Valid(repl) {
				return mrb.Raise(mrb.argumentError, "replacement must be valid byte sequence")
			}
			hasRepl = true
		} else if blk.IsNil() {
			repl = []byte("\uFFFD")
			hasRepl = true
		}

		b := self.str().b
		if StrBinary(self) || utf8.Valid(b) {
			if inplace {
				return self
			}
			dup := mrb.StrNewBytes(b)
			dup.basic().flags |= self.basic().flags & strFlagBinary
			return dup
		}

		out := make([]byte, 0, len(b))
		for i := 0; i < len(b); {
			r, size := utf8.DecodeRune(b[i:])
			if r != utf8.RuneError || size != 1 {
				out = append(out, b[i:i+size]...)
				i += size
				continue
			}
			if hasRepl {
				out = append(out, repl...)
			} else {
				bad := mrb.StrNewBytes(b[i : i+1])
				bad.basic().flags |= strFlagBinary
				yv, err := mrb.Yield(blk, bad)
				if err != nil {
					return mrb.RaiseError(err)
				}
				sv, err := mrb.convertType(yv, MrbTTString, "String", "to_str")
				if err != nil {
					return mrb.RaiseError(err)
				}
				out = append(out, sv.str().b...)
			}
			i++
		}
		if inplace {
			self.str().b = out
			return self
		}
		return mrb.StrNewBytes(out)
	}
	mrb.DefineMethodV(sc, "scrub", func(mrb *MrbState, self Value) Value {
		return strScrub(mrb, self, false)
	}, ArgsOpt(1)|ArgsBlock())
	mrb.DefineMethodV(sc, "scrub!", func(mrb *MrbState, self Value) Value {
		return strScrub(mrb, self, true)
	}, ArgsOpt(1)|ArgsBlock())
	mrb.DefineMethodV(sc, "unpack1", func(mrb *MrbState, self Value) Value {
		tpl := mrb.GetArgsFirst().String()
		b := self.str().b
		switch tpl {
		case "H*":
			return mrb.StrNew(hex.EncodeToString(b))
		case "C":
			if len(b) == 0 {
				return nilValue
			}
			return IntValue(int64(b[0]))
		}
		return mrb.Raisef(mrb.notImpError, "String#unpack1(%q) is not ported yet", tpl)
	}, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "each_char", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each_char")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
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
	mrb.DefineMethodV(sc, "rindex", strRindex, ArgsArg(1, 1))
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
	mrb.DefineMethodV(sc, "setbyte", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		args := mrb.GetArgs()
		if !args[0].IsInt() {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Integer", mrb.typeNameForError(args[0]))
		}
		if !args[1].IsInt() {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Integer", mrb.typeNameForError(args[1]))
		}
		orig := int(args[0].Int64())
		rs := self.str()
		rs.ensureUnshared()
		b := rs.b
		i := orig
		if i < 0 {
			i += len(b)
		}
		if i < 0 || i >= len(b) {
			return mrb.Raisef(mrb.indexError, "index %d out of string", orig)
		}
		b[i] = byte(args[1].Int64() & 0xff)
		return args[1]
	}, ArgsReq(2))
	mrb.DefineMethodV(sc, "byteslice", strByteslice, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "bytesplice", strBytesplice, ArgsArg(2, 3))
	mrb.DefineMethodV(sc, "replace", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.Raise(mrb.frozenError, "can't modify frozen String")
		}
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTString {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into String", mrb.typeNameForError(o))
		}
		rs := self.str()
		if o.basic().frozen {
			src := o.str().b
			rs.b = src[:len(src):len(src)]
			rs.flags |= strFlagShared
		} else {
			rs.ensureUnshared()
			rs.b = append(rs.b[:0], o.str().b...)
		}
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
	cs := strCharSpan(self)
	if off < 0 {
		off += cs.n()
	}
	if off < 0 || off > cs.n() {
		return nilValue
	}
	boff := cs.off(off)
	idx := bytes.Index(b[boff:], sub)
	if idx < 0 {
		return nilValue
	}
	return IntValue(int64(cs.index(boff + idx)))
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

func strAset(mrb *MrbState, self Value) Value {
	if self.basic().frozen {
		return mrb.Raise(mrb.frozenError, "can't modify frozen String")
	}
	a := mrb.GetArgs()
	val := a[len(a)-1]
	if val.Type() != MrbTTString {
		return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into String", mrb.typeNameForError(val))
	}
	rep := val.str().b
	b := self.str().b
	cs := strCharSpan(self)
	nc := cs.n()
	var beg, end int
	switch {
	case len(a) == 2 && a[0].IsInt():
		beg = int(a[0].Int())
		if beg < 0 {
			beg += nc
		}
		if beg < 0 || beg >= nc {
			return mrb.Raisef(mrb.indexError, "index %d out of string", int(a[0].Int()))
		}
		end = beg + 1
	case len(a) == 3 && a[0].IsInt() && a[1].IsInt():
		beg = int(a[0].Int())
		n := int(a[1].Int())
		if beg < 0 {
			beg += nc
		}
		if beg < 0 || beg > nc {
			return mrb.Raisef(mrb.indexError, "index %d out of string", int(a[0].Int()))
		}
		if n < 0 {
			return mrb.Raisef(mrb.indexError, "negative length %d", n)
		}
		end = beg + n
		if end > nc {
			end = nc
		}
	case len(a) == 2 && a[0].Type() == MrbTTRange:
		rng := a[0].rng()
		beg = int(rng.beg.Int())
		if beg < 0 {
			beg += nc
		}
		if beg < 0 || beg > nc {
			return mrb.Raisef(mrb.rangeError, "%s out of range", mrb.inspectString(a[0]))
		}
		if rng.end.IsNil() {
			end = nc
		} else {
			end = int(rng.end.Int())
			if end < 0 {
				end += nc
			}
			if !rng.excl {
				end++
			}
			if end < beg {
				end = beg
			}
			if end > nc {
				end = nc
			}
		}
	case len(a) == 2 && a[0].Type() == MrbTTString:
		sub := a[0].str().b
		idx := bytes.Index(b, sub)
		if idx < 0 {
			return mrb.Raise(mrb.indexError, "string not matched")
		}
		self.str().b = append(append(append([]byte(nil), b[:idx]...), rep...), b[idx+len(sub):]...)
		return val
	default:
		return mrb.Raise(mrb.typeError, "no implicit conversion into Integer")
	}
	bb, eb := cs.off(beg), cs.off(end)
	self.str().b = append(append(append(make([]byte, 0, len(b)-(eb-bb)+len(rep)), b[:bb]...), rep...), b[eb:]...)
	return val
}

func strRindex(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	if a[0].Type() != MrbTTString {
		return mrb.Raisef(mrb.typeError, "type mismatch: %s given", mrb.typeNameForError(a[0]))
	}
	sub := a[0].str().b
	b := self.str().b
	cs := strCharSpan(self)
	off := cs.n()
	if len(a) > 1 {
		off = int(a[1].Int())
		if off < 0 {
			off += cs.n()
		}
		if off < 0 {
			return nilValue
		}
		if off > cs.n() {
			off = cs.n()
		}
	}
	boff := cs.off(off)
	if len(sub) == 0 {
		return IntValue(int64(off))
	}
	end := boff + len(sub)
	if end > len(b) {
		end = len(b)
	}
	idx := bytes.LastIndex(b[:end], sub)
	if idx < 0 || idx > boff {
		return nilValue
	}
	return IntValue(int64(cs.index(idx)))
}

func strToF(s string) float64 {
	s = strings.TrimLeft(s, " \t\n\r\f\v")
	if s == "" {
		return 0.0
	}
	i := 0
	if s[i] == '+' || s[i] == '-' {
		i++
	}
	hasDigit := false
	for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == '_') {
		if s[i] != '_' {
			hasDigit = true
		}
		i++
	}
	if i < len(s) && s[i] == '.' && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
		i++
		for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == '_') {
			if s[i] != '_' {
				hasDigit = true
			}
			i++
		}
	}
	if !hasDigit {
		return 0.0
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		expDigit := false
		for j < len(s) && ((s[j] >= '0' && s[j] <= '9') || s[j] == '_') {
			if s[j] != '_' {
				expDigit = true
			}
			j++
		}
		if expDigit {
			i = j
		}
	}
	clean := strings.ReplaceAll(s[:i], "_", "")
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		return 0.0
	}
	return f
}

// strJust is String#ljust/#rjust: pad to width characters with padstr
// (" " by default) on the right (ljust) or left (rjust).
// strJust is String#ljust (mode 'l'), #rjust ('r') and #center ('c'): the
// fill is the pad repeated from its start on each side, a center's odd
// character on the right
func strJust(mrb *MrbState, self Value, mode byte) Value {
	a := mrb.GetArgs()
	wv, err := mrb.convertType(a[0], MrbTTInteger, "Integer", "to_int")
	if err != nil {
		return mrb.RaiseError(err)
	}
	width := int(wv.Int())
	pad := []byte(" ")
	if len(a) > 1 {
		pv, err := mrb.convertType(a[1], MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		pad = pv.str().b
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
	fill := func(n int) string {
		f := make([]rune, n)
		for i := range f {
			f[i] = padRunes[i%len(padRunes)]
		}
		return string(f)
	}
	switch mode {
	case 'r':
		return mrb.StrNew(fill(n) + string(b))
	case 'c':
		return mrb.StrNew(fill(n/2) + string(b) + fill(n-n/2))
	}
	return mrb.StrNew(string(b) + fill(n))
}

// TryBuiltinStringForceEncoding applies a cached encoding argument only when
// the resolved method is the builtin. Overrides can retain or mutate an
// argument, so callers should pass a fresh argument on a guard miss.
func (mrb *MrbState) TryBuiltinStringForceEncoding(self Value, mid MrbSym, enc Value) (error, bool) {
	if !self.IsString() {
		return nil, false
	}
	method, _ := mrb.FindMethod(mrb.ClassOf(self), mid)
	if method.special != methodStrForceEncoding {
		return nil, false
	}
	_, err, ok := mrb.TryCallGoDirect(self, mid, method, []Value{enc})
	return err, ok
}

func strLength(mrb *MrbState, self Value) Value {
	s := self.str()
	if s.flags&strFlagBinary != 0 {
		return IntValue(int64(len(s.b)))
	}
	if s.flags&strJapaneseMask != 0 {
		n := int64(0)
		for b := s.b; len(b) > 0; n++ {
			b = b[max(1, japaneseCharWidth(b, s.flags)):]
		}
		return IntValue(n)
	}
	return IntValue(int64(utf8.RuneCount(s.b)))
}

func appendBytesSmart(dst, src []byte) []byte {
	need := len(dst) + len(src)
	if need > cap(dst) && len(dst) >= 2048 {
		// a buffer that is growing (an ERB output buffer) doubles: Go's
		// append grows a large slice by ~1.25x, copying it many times
		c := 16384
		if need >= c {
			c = 2 * cap(dst)
			if c < need {
				c = need
			}
		}
		b := make([]byte, need, c)
		copy(b, dst)
		copy(b[len(dst):], src)
		return b
	}
	return append(dst, src...)
}

func strConcat(mrb *MrbState, self Value) Value {
	if self.basic().frozen {
		return mrb.RaiseError(mrb.frozenErr(self))
	}
	isASCIIOnly := func(b []byte) bool {
		for _, c := range b {
			if c >= 0x80 {
				return false
			}
		}
		return true
	}
	args := mrb.GetArgs()
	if len(args) == 1 && args[0].Type() == MrbTTString {
		rs := self.str()
		rs.ensureUnshared()
		if oe := args[0].str().flags & strEncodingMask; oe != rs.flags&strEncodingMask && oe != 0 && isASCIIOnly(rs.b) && !isASCIIOnly(args[0].str().b) {
			rs.flags = rs.flags&^strEncodingMask | oe
		}
		rs.b = appendBytesSmart(rs.b, args[0].str().b)
		return self
	}
	rs := self.str()
	rs.ensureUnshared()
	for _, o := range args {
		switch o.Type() {
		case MrbTTString:
			if oe := o.str().flags & strEncodingMask; oe != rs.flags&strEncodingMask && oe != 0 && isASCIIOnly(rs.b) && !isASCIIOnly(o.str().b) {
				rs.flags = rs.flags&^strEncodingMask | oe
			}
			rs.b = appendBytesSmart(rs.b, o.str().b)
		case MrbTTInteger:
			rs.b = utf8.AppendRune(rs.b, rune(o.Int()))
		default:
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into String", mrb.typeNameForError(o))
		}
	}
	return self
}

func strPartition(mrb *MrbState, self Value) Value {
	sepV, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	b := self.str().b
	sep := sepV.str().b
	idx := bytes.Index(b, sep)
	if idx < 0 {
		return mrb.AryNewFromValues(mrb.StrNewBytes(b), mrb.StrNew(""), mrb.StrNew(""))
	}
	return mrb.AryNewFromValues(
		mrb.StrNewBytes(b[:idx]),
		mrb.StrNewBytes(sep),
		mrb.StrNewBytes(b[idx+len(sep):]),
	)
}

func strRpartition(mrb *MrbState, self Value) Value {
	sepV, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	b := self.str().b
	sep := sepV.str().b
	idx := bytes.LastIndex(b, sep)
	if idx < 0 {
		return mrb.AryNewFromValues(mrb.StrNew(""), mrb.StrNew(""), mrb.StrNewBytes(b))
	}
	return mrb.AryNewFromValues(
		mrb.StrNewBytes(b[:idx]),
		mrb.StrNewBytes(sep),
		mrb.StrNewBytes(b[idx+len(sep):]),
	)
}

func strSliceBang(mrb *MrbState, self Value) Value {
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	a := mrb.GetArgs()
	res, err := mrb.Funcall(self, "slice", a...)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if res.IsNil() {
		return nilValue
	}
	asetArgs := append(append([]Value(nil), a...), mrb.StrNew(""))
	if _, err := mrb.Funcall(self, "[]=", asetArgs...); err != nil {
		return mrb.RaiseError(err)
	}
	return res
}

func strBuildMatcher(mrb *MrbState, args []Value) (func(rune) bool, error) {
	sels := make([]string, len(args))
	for i, a := range args {
		sv, err := mrb.convertType(a, MrbTTString, "String", "to_str")
		if err != nil {
			return nil, err
		}
		sels[i] = sv.String()
	}
	return func(r rune) bool {
		for _, sel := range sels {
			neg := false
			if strings.HasPrefix(sel, "^") && len(sel) > 1 {
				neg = true
				sel = sel[1:]
			}
			inSet := false
			runes := []rune(sel)
			for i := 0; i < len(runes); i++ {
				if i+2 < len(runes) && runes[i+1] == '-' {
					if r >= runes[i] && r <= runes[i+2] {
						inSet = true
						break
					}
					i += 2
				} else if r == runes[i] {
					inSet = true
					break
				}
			}
			if neg {
				inSet = !inSet
			}
			if !inSet {
				return false
			}
		}
		return true
	}, nil
}

func strDeleteRun(s string, matchAll func(rune) bool) (string, bool) {
	var sb strings.Builder
	changed := false
	for _, r := range s {
		if !matchAll(r) {
			sb.WriteRune(r)
		} else {
			changed = true
		}
	}
	return sb.String(), changed
}

func strDelete(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	if len(args) == 0 {
		return mrb.Raise(mrb.argumentError, "wrong number of arguments (given 0, expected 1+)")
	}
	matchAll, err := strBuildMatcher(mrb, args)
	if err != nil {
		return mrb.RaiseError(err)
	}
	out, _ := strDeleteRun(self.String(), matchAll)
	return mrb.StrNew(out)
}

func strDeleteBang(mrb *MrbState, self Value) Value {
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	args := mrb.GetArgs()
	if len(args) == 0 {
		return mrb.Raise(mrb.argumentError, "wrong number of arguments (given 0, expected 1+)")
	}
	matchAll, err := strBuildMatcher(mrb, args)
	if err != nil {
		return mrb.RaiseError(err)
	}
	out, changed := strDeleteRun(self.String(), matchAll)
	if !changed {
		return nilValue
	}
	self.str().b = []byte(out)
	return self
}

func strSqueezeRun(s string, match func(rune) bool) (string, bool) {
	var sb strings.Builder
	sb.Grow(len(s))
	var prev rune
	hasPrev := false
	changed := false
	for _, r := range s {
		if hasPrev && r == prev && (match == nil || match(r)) {
			changed = true
			continue
		}
		sb.WriteRune(r)
		prev = r
		hasPrev = true
	}
	if !changed {
		return s, false
	}
	return sb.String(), true
}

func strSqueeze(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	var match func(rune) bool
	if len(args) > 0 {
		var err error
		match, err = strBuildMatcher(mrb, args)
		if err != nil {
			return mrb.RaiseError(err)
		}
	}
	out, _ := strSqueezeRun(self.String(), match)
	return mrb.StrNew(out)
}

func strSqueezeBang(mrb *MrbState, self Value) Value {
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	args := mrb.GetArgs()
	var match func(rune) bool
	if len(args) > 0 {
		var err error
		match, err = strBuildMatcher(mrb, args)
		if err != nil {
			return mrb.RaiseError(err)
		}
	}
	out, changed := strSqueezeRun(self.String(), match)
	if !changed {
		return NilValue()
	}
	self.str().b = []byte(out)
	return self
}

func strPrepend(mrb *MrbState, self Value) Value {
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	args := mrb.GetArgs()
	if len(args) == 0 {
		return self
	}
	var prefix []byte
	for _, a := range args {
		sv, err := mrb.convertType(a, MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		prefix = append(prefix, sv.str().b...)
	}
	self.str().b = append(prefix, self.str().b...)
	return self
}

func expandTrRunes(s string) []rune {
	rs := []rune(s)
	out := make([]rune, 0, len(rs))
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\\' && i+1 < len(rs) {
			i++
			out = append(out, rs[i])
			continue
		}
		if i+2 < len(rs) && rs[i+1] == '-' {
			lo, hi := rs[i], rs[i+2]
			for c := lo; c <= hi; c++ {
				out = append(out, c)
			}
			i += 2
			continue
		}
		out = append(out, rs[i])
	}
	return out
}

func strTranslate(s, fromStr, toStr string) (string, bool) {
	return strTranslateSqueeze(s, fromStr, toStr, false)
}

// strTranslateSqueeze is tr, or with squeeze tr_s: a run of one translated
// character becomes one.
func strTranslateSqueeze(s, fromStr, toStr string, squeeze bool) (string, bool) {
	if fromStr == "" {
		return s, false
	}
	negate := false
	if len(fromStr) > 1 && fromStr[0] == '^' {
		negate = true
		fromStr = fromStr[1:]
	}
	from := expandTrRunes(fromStr)
	to := expandTrRunes(toStr)

	var sb strings.Builder
	sb.Grow(len(s))
	changed := false
	if negate {
		set := make(map[rune]bool, len(from))
		for _, r := range from {
			set[r] = true
		}
		var repl rune
		hasRepl := len(to) > 0
		if hasRepl {
			repl = to[len(to)-1]
		}
		lastTr := false
		for _, r := range s {
			if !set[r] {
				if hasRepl {
					if squeeze && lastTr {
						changed = true
						continue
					}
					lastTr = true
					if r != repl {
						changed = true
					}
					sb.WriteRune(repl)
				} else {
					changed = true
				}
			} else {
				lastTr = false
				sb.WriteRune(r)
			}
		}
		return sb.String(), changed
	}

	mapping := make(map[rune]int, len(from))
	for idx, r := range from {
		mapping[r] = idx
	}
	var last rune
	lastTr := false
	for _, r := range s {
		if idx, ok := mapping[r]; ok {
			if len(to) == 0 {
				changed = true
				continue
			}
			ti := idx
			if ti >= len(to) {
				ti = len(to) - 1
			}
			nr := to[ti]
			if squeeze && lastTr && nr == last {
				changed = true
				continue
			}
			last, lastTr = nr, true
			if nr != r {
				changed = true
			}
			sb.WriteRune(nr)
		} else {
			lastTr = false
			sb.WriteRune(r)
		}
	}
	return sb.String(), changed
}

// strBytesplice is String#bytesplice(index, length, str [, str_index,
// str_length]) or (range, str [, str_range]): the bytes replaced in place.
// The offsets must be in range and, outside a binary String, on character
// boundaries, of self and of str. The result keeps self's encoding, or takes
// str's when self is ASCII only (pure raises no encoding incompatibility).
// Port of: string.c (rb_str_bytesplice) of MRI 4.1.
func strBytesplice(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	n := len(a)
	if n == 4 {
		return mrb.Raisef(mrb.argumentError, "wrong number of arguments (given 4, expected 2, 3, or 5)")
	}
	toInt := func(v Value) (int, error) {
		i, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
		return int(i.Int()), err
	}
	toStr := func(v Value) (Value, error) { return mrb.convertType(v, MrbTTString, "String", "to_str") }
	// rb_range_beg_len(range, len, err = 2)
	rangeBegLen := func(v Value, size int) (int, int, error) {
		if v.Type() != MrbTTRange {
			return 0, 0, mrb.errorf(mrb.typeError, "wrong argument type %s (expected Range)", mrb.ClassName(mrb.ObjClass(v)))
		}
		r := v.rng()
		beg, end := 0, -1
		var err error
		if !r.beg.IsNil() {
			if beg, err = toInt(r.beg); err != nil {
				return 0, 0, err
			}
		}
		if !r.end.IsNil() {
			if end, err = toInt(r.end); err != nil {
				return 0, 0, err
			}
		}
		excl := !r.end.IsNil() && r.excl
		outOfRange := func() error {
			s, _ := mrb.Funcall(v, "inspect")
			return mrb.errorf(mrb.rangeError, "%s out of range", s.String())
		}
		if beg < 0 {
			if beg += size; beg < 0 {
				return 0, 0, outOfRange()
			}
		}
		if end < 0 {
			end += size
		}
		if !excl {
			end++
		}
		if beg > size {
			return 0, 0, outOfRange()
		}
		end = min(end, size)
		return beg, max(end-beg, 0), nil
	}
	var beg, length, vbeg, vlen int
	var val Value
	var err error
	if n == 2 || n == 3 && a[0].Type() != MrbTTInteger {
		if beg, length, err = rangeBegLen(a[0], len(self.str().b)); err != nil {
			return mrb.RaiseError(err)
		}
		if val, err = toStr(a[1]); err != nil {
			return mrb.RaiseError(err)
		}
		vlen = len(val.str().b)
		if n == 3 {
			if vbeg, vlen, err = rangeBegLen(a[2], len(val.str().b)); err != nil {
				return mrb.RaiseError(err)
			}
		}
	} else {
		if beg, err = toInt(a[0]); err == nil {
			length, err = toInt(a[1])
		}
		if err == nil {
			val, err = toStr(a[2])
		}
		if err == nil {
			vlen = len(val.str().b)
			if n == 5 {
				if vbeg, err = toInt(a[3]); err == nil {
					vlen, err = toInt(a[4])
				}
			}
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
	}
	// str_check_beg_len
	check := func(s *RString, beg, length int) (int, int, error) {
		size := len(s.b)
		if length < 0 {
			return 0, 0, mrb.errorf(mrb.indexError, "negative length %d", length)
		}
		if size < beg || beg < 0 && beg+size < 0 {
			return 0, 0, mrb.errorf(mrb.indexError, "index %d out of string", beg)
		}
		if beg < 0 {
			beg += size
		}
		length = min(length, size-beg)
		if s.flags&strEncodingMask == 0 {
			for _, off := range []int{beg, beg + length} {
				if off < size && s.b[off]&0xc0 == 0x80 {
					return 0, 0, mrb.errorf(mrb.indexError, "offset %d does not land on character boundary", off)
				}
			}
		}
		return beg, length, nil
	}
	rs, vs := self.str(), val.str()
	if beg, length, err = check(rs, beg, length); err != nil {
		return mrb.RaiseError(err)
	}
	if vbeg, vlen, err = check(vs, vbeg, vlen); err != nil {
		return mrb.RaiseError(err)
	}
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	asciiOnly := func(b []byte) bool {
		for _, c := range b {
			if c >= 0x80 {
				return false
			}
		}
		return true
	}
	if rs.flags&strEncodingMask != vs.flags&strEncodingMask && asciiOnly(rs.b) {
		rs.flags = rs.flags&^strEncodingMask | vs.flags&strEncodingMask
	}
	out := make([]byte, 0, len(rs.b)-length+vlen)
	out = append(append(append(out, rs.b[:beg]...), vs.b[vbeg:vbeg+vlen]...), rs.b[beg+length:]...)
	rs.b = out
	rs.flags &^= strFlagShared
	return self
}

// strEqOther is String#== with a non-String o (rb_str_equal): an object
// that responds to to_str decides, through its own ==, as MRI asks it
// (ActionController compares a media type String with a Mime::Type).
func (mrb *MrbState) strEqOther(self, o Value) Value {
	if !mrb.RespondTo(o, mrb.Intern("to_str")) {
		return falseValue
	}
	v, err := mrb.FuncallArgv(o, mrb.sym.eq, []Value{self}, nil)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return BoolValue(v.Truthy())
}

// strCmpOther is String#<=> with a non-String o (rb_str_cmp_m): o.to_str
// when that gives a String, otherwise -(o <=> self) when o answers one.
func (mrb *MrbState) strCmpOther(self, o Value) Value {
	toStr := mrb.Intern("to_str")
	if mrb.RespondTo(o, toStr) {
		t, err := mrb.FuncallArgv(o, toStr, nil, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if t.Type() == MrbTTString {
			return IntValue(int64(bytes.Compare(self.str().b, t.str().b)))
		}
	}
	if !mrb.RespondTo(o, mrb.sym.cmp) {
		return nilValue
	}
	r, err := mrb.FuncallArgv(o, mrb.sym.cmp, []Value{self}, nil)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if r.IsNil() {
		return nilValue
	}
	if r.IsInt() {
		return IntValue(-r.Int())
	}
	n, err := mrb.FuncallArgv(IntValue(0), mrb.Intern("-"), []Value{r}, nil)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return n
}

func asciiCaseBytes(b []byte, upper bool) ([]byte, bool) {
	if len(b) == 0 {
		return nil, true
	}
	for _, c := range b {
		if c >= 0x80 {
			return nil, false
		}
	}
	out := make([]byte, len(b))
	if upper {
		for i, c := range b {
			if c >= 'a' && c <= 'z' {
				c -= 'a' - 'A'
			}
			out[i] = c
		}
	} else {
		for i, c := range b {
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			out[i] = c
		}
	}
	return out, true
}

func asciiCaseInPlace(rs *RString, upper bool) (changed, ascii bool) {
	b := rs.b
	for _, c := range b {
		if c >= 0x80 {
			return false, false
		}
		if upper {
			if c >= 'a' && c <= 'z' {
				changed = true
			}
		} else {
			if c >= 'A' && c <= 'Z' {
				changed = true
			}
		}
	}
	if !changed {
		return false, true
	}
	if rs.flags&strFlagShared != 0 {
		b = cloneBytes(b)
		rs.b = b
		rs.flags &^= strFlagShared
	}
	if upper {
		for i, c := range b {
			if c >= 'a' && c <= 'z' {
				b[i] = c - ('a' - 'A')
			}
		}
	} else {
		for i, c := range b {
			if c >= 'A' && c <= 'Z' {
				b[i] = c + ('a' - 'A')
			}
		}
	}
	return true, true
}
