// Ruby methods of String.
// Port of: src/string.c, mrbgems/mruby-string-ext

package pure

import (
	"bytes"
	"encoding/hex"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/oruby/oruby/internal/ucd"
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
			rs := mrb.str(self)
			if reqCap > 0 {
				mrb.strSetOwned(rs, make([]byte, 0, reqCap))
			}
			if mrb.KeywordArgsValue().Type() == MrbTTHash || rs.slen == 0 {
				rs.flags = rs.flags&^strEncodingMask | strFlagBinary
			}
		}
		if len(a) > 0 {
			arg := a[0]
			rs := mrb.str(self)
			if arg.Type() == MrbTTString {
				src := mrb.str(arg)
				sb := mrb.strBytes(src)
				if reqCap > len(sb) {
					buf := make([]byte, len(sb), reqCap)
					copy(buf, sb)
					mrb.strSetOwned(rs, buf)
				} else if src.bufIdx == 0 {
					mrb.strSetCopy(rs, sb)
				} else {
					// Symmetric CoW: share the backing buffer until either side mutates.
					mrb.strSetOwned(rs, sb[:len(sb):len(sb)])
					rs.flags |= strFlagShared
					src.flags |= strFlagShared
				}
				// the copy has the argument's encoding (rb_str_replace)
				rs.flags = rs.flags&^strEncodingMask | src.flags&strEncodingMask
			} else {
				b := arg.Bytes()
				if reqCap > len(b) {
					buf := make([]byte, len(b), reqCap)
					copy(buf, b)
					mrb.strSetOwned(rs, buf)
				} else {
					mrb.strSetCopy(rs, b)
				}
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
		v := mrb.strValue(append([]byte(nil), self.str().bytes()...))
		v.basic().flags |= self.str().flags & strEncodingMask
		return v
	}
	mrb.DefineMethodRaw(sc, mrb.Intern("to_s"), Method{Func: strToS, Aspec: ArgsNone(), special: methodStrToS})
	mrb.DefineMethodRaw(sc, mrb.Intern("to_str"), Method{Func: strToS, Aspec: ArgsNone(), special: methodStrToS})
	mrb.DefineMethodV(sc, "inspect", func(mrb *MrbState, self Value) Value {
		if s := self.str(); s.flags&strEncodingMask != 0 {
			return mrb.StrNew(encInspect(s))
		}
		return mrb.StrNew(StrInspect(self.str().bytes()))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "dump", func(mrb *MrbState, self Value) Value {
		s := self.str()
		if strWide(s.flags) {
			// ASCII that says what it stands for (rb_str_dump)
			out := mrb.StrNew(quoteRubyString(s.bytes(), true, true) + `.dup.force_encoding("` + strEncName(s.flags) + `")`)
			out.str().flags |= strFlagBinary
			return out
		}
		out := mrb.StrNew(quoteRubyString(s.bytes(), true, s.flags&strEncodingMask != 0))
		out.str().flags |= s.flags & strEncodingMask
		return out
	}, ArgsNone())
	mrb.DefineMethodV(sc, "to_sym", func(mrb *MrbState, self Value) Value { return SymbolValue(mrb.InternBytes(self.str().bytes())) }, ArgsNone())
	mrb.DefineMethodV(sc, "intern", func(mrb *MrbState, self Value) Value { return SymbolValue(mrb.InternBytes(self.str().bytes())) }, ArgsNone())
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
			src := self.str().bytes()
			v := mrb.strValue(src[:len(src):len(src)])
			v.basic().flags |= strFlagShared | (self.str().flags & strEncodingMask)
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
		v := mrb.StrNewBytes(self.str().bytes())
		v.basic().classID = self.basic().classID // a frozen copy of the subclass instance
		v.basic().flags = self.basic().flags
		v.basic().frozen = true
		return v
	}, Aspec: ArgsNone(), special: methodStrUminus})
	mrb.DefineMethodV(sc, "size", strLength, ArgsNone())
	mrb.DefineMethodRaw(sc, mrb.Intern("bytesize"), Method{
		Func:  func(mrb *MrbState, self Value) Value { return IntValue(int64(len(self.str().bytes()))) },
		Aspec: ArgsNone(), special: methodStrBytesize,
	})
	mrb.DefineMethodV(sc, "+", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTString {
			var err error
			if o, err = mrb.convertType(o, MrbTTString, "String", "to_str"); err != nil {
				return mrb.RaiseError(err)
			}
		}
		enc, err := mrb.strCheck(self.str(), o.str())
		if err != nil {
			return mrb.RaiseError(err)
		}
		ab, ob := self.str().bytes(), o.str().bytes()
		out := make([]byte, len(ab)+len(ob))
		copy(out, ab)
		copy(out[len(ab):], ob)
		v := mrb.strValue(out)
		v.str().flags |= enc
		return v
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "*", func(mrb *MrbState, self Value) Value {
		n, err := mrb.implicitInt(mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if n < 0 {
			return mrb.Raise(mrb.argumentError, "negative argument")
		}
		if l := int64(len(self.str().bytes())); l > 0 && n > math.MaxInt64/l {
			return mrb.Raise(mrb.argumentError, "argument too big")
		} else if l*n > 1<<40 {
			return mrb.Raise(mrb.ClassGet("NoMemoryError"), "failed to allocate memory")
		}
		v := mrb.strValue(bytes.Repeat(self.str().bytes(), int(n)))
		v.str().flags |= self.str().flags & strEncodingMask
		return v
	}, ArgsReq(1))
	mrb.DefineMethodRaw(sc, mrb.Intern("<<"), Method{Func: strConcat, Aspec: ArgsReq(1), special: methodStrConcat})
	mrb.DefineMethodRaw(sc, mrb.Intern("concat"), Method{Func: strConcat, Aspec: ArgsAny(), special: methodStrConcat})
	mrb.DefineMethodRaw(sc, mrb.sym.eq, Method{Func: func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() == MrbTTString {
			return BoolValue(strEqual(self.str(), o.str()))
		}
		return mrb.eqOther(self, o, "to_str")
	}, Aspec: ArgsReq(1), special: methodStrEq})
	mrb.DefineMethodV(sc, "eql?", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		return BoolValue(o.Type() == MrbTTString && strEqual(self.str(), o.str()))
	}, ArgsReq(1))
	mrb.DefineMethodRaw(sc, mrb.Intern("<=>"), Method{Func: func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() != MrbTTString {
			return mrb.strCmpOther(self, o)
		}
		return IntValue(int64(strCompare(self.str(), o.str())))
	}, Aspec: ArgsReq(1), special: methodBuiltinCmp})
	mrb.DefineMethodV(sc, "hash", func(mrb *MrbState, self Value) Value {
		return IntValue(int64(strDigest(self.str())))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "upcase", func(mrb *MrbState, self Value) Value {
		if args := mrb.GetArgs(); len(args) > 0 {
			out, err := mrb.strCaseOpts(self, args, true)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.strValue(out)
		}
		if out, ok := asciiCaseBytes(self.str().bytes(), true); ok {
			return mrb.strValue(out)
		}
		return mrb.strValue(ucd.Map(self.str().bytes(), ucd.Upper))
	}, ArgsAny())
	mrb.DefineMethodV(sc, "downcase", func(mrb *MrbState, self Value) Value {
		if args := mrb.GetArgs(); len(args) > 0 {
			out, err := mrb.strCaseOpts(self, args, false)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return mrb.strValue(out)
		}
		if out, ok := asciiCaseBytes(self.str().bytes(), false); ok {
			return mrb.strValue(out)
		}
		return mrb.strValue(ucd.Map(self.str().bytes(), ucd.Lower))
	}, ArgsAny())
	mrb.DefineMethodV(sc, "upcase!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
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
		up := string(ucd.Map([]byte(orig), ucd.Upper))
		if up == orig {
			return nilValue
		}
		mrb.strSetOwned(rs, []byte(up))
		return self
	}, ArgsAny())
	mrb.DefineMethodV(sc, "downcase!", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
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
		lo := string(ucd.Map([]byte(orig), ucd.Lower))
		if lo == orig {
			return nilValue
		}
		mrb.strSetOwned(rs, []byte(lo))
		return self
	}, ArgsAny())
	mrb.DefineMethodV(sc, "chop", func(mrb *MrbState, self Value) Value {
		b := self.str().bytes()
		if len(b) == 0 {
			return mrb.StrNew("")
		}
		if len(b) >= 2 && b[len(b)-2] == '\r' && b[len(b)-1] == '\n' {
			return mrb.strDerive(self, b[:len(b)-2])
		}
		if self.str().flags&strEncodingMask != 0 {
			cs := mrb.strCharSpan(self)
			return mrb.strDerive(self, b[:cs.off(cs.n()-1)])
		}
		_, sz := utf8.DecodeLastRune(b)
		return mrb.StrNewBytes(b[:len(b)-sz])
	}, ArgsNone())
	mrb.DefineMethodV(sc, "to_f", func(mrb *MrbState, self Value) Value {
		return FloatValue(strToF(strView(self.str())))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "reverse", func(mrb *MrbState, self Value) Value {
		s := self.str()
		b := s.bytes()
		if strPlain7(s) || s.flags&strEncodingMask == strFlagBinary {
			out := make([]byte, len(b))
			for i, j := 0, len(b)-1; i <= j; i, j = i+1, j-1 {
				out[i], out[j] = b[j], b[i]
			}
			v := mrb.StrNewBytes(out)
			v.basic().flags |= s.flags & (strEncodingMask | strFlagCRMask)
			return v
		}
		cs := mrb.strCharSpan(self)
		out := make([]byte, 0, len(b))
		for i := cs.n() - 1; i >= 0; i-- {
			out = append(out, b[cs.off(i):cs.off(i+1)]...)
		}
		v := mrb.StrNewBytes(out)
		v.basic().flags |= s.flags & strEncodingMask
		return v
	}, ArgsNone())
	mrb.DefineMethodRaw(sc, mrb.Intern("empty?"), Method{Func: func(mrb *MrbState, self Value) Value { return BoolValue(len(self.str().bytes()) == 0) }, Aspec: ArgsNone(), special: methodStrEmptyP})
	mrb.DefineMethodV(sc, "include?", func(mrb *MrbState, self Value) Value {
		o := mrb.GetArgsFirst()
		if o.Type() == MrbTTString {
			if _, err := mrb.strCheck(self.str(), o.str()); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return BoolValue(bytes.Contains(self.str().bytes(), o.Bytes()))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "start_with?", func(mrb *MrbState, self Value) Value {
		for _, a := range mrb.GetArgs() {
			if a.Type() == MrbTTString {
				if _, err := mrb.strCheck(self.str(), a.str()); err != nil {
					return mrb.RaiseError(err)
				}
			}
			if bytes.HasPrefix(self.str().bytes(), a.Bytes()) {
				return trueValue
			}
		}
		return falseValue
	}, ArgsAny())
	mrb.DefineMethodV(sc, "end_with?", func(mrb *MrbState, self Value) Value {
		for _, a := range mrb.GetArgs() {
			if a.Type() == MrbTTString {
				if _, err := mrb.strCheck(self.str(), a.str()); err != nil {
					return mrb.RaiseError(err)
				}
			}
			if bytes.HasSuffix(self.str().bytes(), a.Bytes()) {
				return trueValue
			}
		}
		return falseValue
	}, ArgsAny())
	strStripImpl := func(left, right, bang bool) MrbFuncV {
		return func(mrb *MrbState, self Value) Value {
			if bang {
				if err := mrb.CheckFrozen(self); err != nil {
					return mrb.RaiseError(err)
				}
			}
			args := mrb.GetArgs()
			start, end, err := mrb.strStripBounds(self, args, left, right)
			if err != nil {
				return mrb.RaiseError(err)
			}
			orig := self.str().bytes()
			if bang {
				if start == 0 && end == len(orig) {
					return nilValue
				}
				mrb.strSetOwned(mrb.str(self), append([]byte(nil), orig[start:end]...))
				return self
			}
			return mrb.strDerive(self, orig[start:end])
		}
	}
	mrb.DefineMethodV(sc, "strip", strStripImpl(true, true, false), ArgsAny())
	mrb.DefineMethodV(sc, "strip!", strStripImpl(true, true, true), ArgsAny())
	mrb.DefineMethodV(sc, "lstrip", strStripImpl(true, false, false), ArgsAny())
	mrb.DefineMethodV(sc, "lstrip!", strStripImpl(true, false, true), ArgsAny())
	mrb.DefineMethodV(sc, "rstrip", strStripImpl(false, true, false), ArgsAny())
	mrb.DefineMethodV(sc, "rstrip!", strStripImpl(false, true, true), ArgsAny())
	strChompBytes := func(b []byte, hasSep bool, sep []byte) ([]byte, bool) {
		if !hasSep || string(sep) == "\n" { // "\n" takes any line end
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
		if len(args) > 0 && args[0].IsNil() {
			return mrb.strDerive(self, self.str().bytes())
		}
		hasSep := len(args) > 0 && !args[0].IsNil()
		var sep []byte
		if hasSep {
			sv, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if _, err := mrb.strCheck(self.str(), sv.str()); err != nil {
				return mrb.RaiseError(err)
			}
			sep = sv.str().bytes()
		}
		out, _ := strChompBytes(self.str().bytes(), hasSep, sep)
		return mrb.strDerive(self, out)
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "chomp!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		args := mrb.GetArgs()
		if len(args) > 0 && args[0].IsNil() {
			return nilValue
		}
		hasSep := len(args) > 0 && !args[0].IsNil()
		var sep []byte
		if hasSep {
			sv, err := mrb.convertType(args[0], MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if _, err := mrb.strCheck(self.str(), sv.str()); err != nil {
				return mrb.RaiseError(err)
			}
			sep = sv.str().bytes()
		}
		out, changed := strChompBytes(self.str().bytes(), hasSep, sep)
		if !changed {
			return nilValue
		}
		mrb.strSetOwned(mrb.str(self), append([]byte(nil), out...))
		return self
	}, ArgsOpt(1))
	splitLines := func(mrb *MrbState, self Value) ([]Value, error) {
		sep, chomp := "\n", false
		if kw := mrb.KeywordArgsValue(); kw.IsHash() {
			chomp = mrb.HashGet(kw, SymbolValue(mrb.Intern("chomp"))).Truthy()
		}
		s := self.String()
		if a := mrb.positionalArgs(); len(a) > 0 {
			if a[0].IsNil() {
				return []Value{mrb.strDerive(self, []byte(s))}, nil
			}
			v, err := mrb.convertType(a[0], MrbTTString, "String", "to_str")
			if err != nil {
				return nil, err
			}
			sep = v.String()
		}
		if s == "" {
			return nil, nil
		}
		para := sep == "" // paragraphs: two line ends or more end one
		var out []Value
		for len(s) > 0 {
			idx, end := strings.Index(s, sep), 0
			if para {
				idx, end = paragraphEnd(s)
			} else {
				end = idx + len(sep)
			}
			if idx < 0 {
				out = append(out, mrb.strDerive(self, []byte(s)))
				break
			}
			line := s[:end]
			if chomp {
				line = s[:idx]
				if sep == "\n" {
					line = strings.TrimSuffix(line, "\r")
				}
			}
			s = s[end:]
			if para {
				for lineEnd(s) > 0 {
					s = s[lineEnd(s):]
				}
			}
			out = append(out, mrb.strDerive(self, []byte(line)))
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
	}, ArgsOpt(1)|ArgsKey(1, false))
	mrb.DefineMethodV(sc, "each_line", func(mrb *MrbState, self Value) Value {
		lines, err := splitLines(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		blk := mrb.iterBlock()
		if blk.IsNil() {
			v, err := mrb.FuncallArgvKw(self, mrb.Intern("to_enum"), append([]Value{SymbolValue(mrb.Intern("each_line"))}, mrb.positionalArgs()...), mrb.KeywordArgsValue(), nil)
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
	}, ArgsOpt(1)|ArgsKey(1, false))
	mrb.DefineMethodV(sc, "%", func(mrb *MrbState, self Value) Value {
		arg := mrb.GetArgsFirst()
		if arg.Type() >= MrbTTObject && arg.Type() != MrbTTString && arg.Type() != MrbTTArray && arg.Type() != MrbTTHash {
			v := mrb.tryConvert(arg, MrbTTArray, "Array", "to_ary")
			if mrb.exc != nil {
				return nilValue
			}
			if !v.IsNil() {
				arg = v
			}
		}
		var fargs []Value
		var one [1]Value
		if arg.Type() == MrbTTArray {
			fargs = slices.Clone(arg.ary().slice()) // #to_s may change it
		} else {
			one[0] = arg
			fargs = one[:]
		}
		v, err := mrb.formatValues(self, fargs)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "delete_prefix", func(mrb *MrbState, self Value) Value {
		pre, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
		if err == nil {
			_, err = mrb.strCheck(self.str(), pre.str())
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.strDerive(self, bytes.TrimPrefix(self.str().bytes(), pre.str().bytes()))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "delete_prefix!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		pre, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
		if err == nil {
			_, err = mrb.strCheck(self.str(), pre.str())
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !bytes.HasPrefix(self.str().bytes(), pre.str().bytes()) {
			return nilValue
		}
		rs := mrb.str(self)
		mrb.strSetOwned(rs, append([]byte(nil), mrb.strBytes(rs)[pre.str().len():]...))
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "delete_suffix", func(mrb *MrbState, self Value) Value {
		suf, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
		if err == nil {
			_, err = mrb.strCheck(self.str(), suf.str())
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.strDerive(self, bytes.TrimSuffix(self.str().bytes(), suf.str().bytes()))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "delete_suffix!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		suf, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
		if err == nil {
			_, err = mrb.strCheck(self.str(), suf.str())
		}
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !bytes.HasSuffix(self.str().bytes(), suf.str().bytes()) {
			return nilValue
		}
		rs := mrb.str(self)
		rb := mrb.strBytes(rs)
		mrb.strSetOwned(rs, append([]byte(nil), rb[:len(rb)-suf.str().len()]...))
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
		sa, sb := self.str(), other.str()
		if _, ok := strCompat(sa, sb); !ok {
			return nilValue
		}
		if strPlain7(sa) && strPlain7(sb) {
			ba, bb := sa.bytes(), sb.bytes()
			n := len(ba)
			if len(bb) < n {
				n = len(bb)
			}
			for i := 0; i < n; i++ {
				ca, cb := ba[i], bb[i]
				if ca >= 'A' && ca <= 'Z' {
					ca += 'a' - 'A'
				}
				if cb >= 'A' && cb <= 'Z' {
					cb += 'a' - 'A'
				}
				if ca != cb {
					if ca < cb {
						return IntValue(-1)
					}
					return IntValue(1)
				}
			}
			if len(ba) < len(bb) {
				return IntValue(-1)
			}
			if len(ba) > len(bb) {
				return IntValue(1)
			}
			return IntValue(0)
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
		if _, ok := strCompat(self.str(), other.str()); !ok {
			return nilValue
		}
		return BoolValue(bytes.Equal(ucd.Map(self.str().bytes(), ucd.Fold), ucd.Map(other.str().bytes(), ucd.Fold)))
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "ascii_only?", func(mrb *MrbState, self Value) Value {
		return BoolValue(!strWide(self.str().flags) && strASCII(self.str()))
	}, ArgsNone())
	mrb.DefineMethodV(sc, "valid_encoding?", func(mrb *MrbState, self Value) Value {
		if flags := self.str().flags; strWide(flags) {
			return BoolValue(wideValid(self.str().bytes(), flags))
		}
		if StrBinary(self) {
			return trueValue
		}
		if flags := self.str().flags; flags&strFlagUSASCII != 0 {
			return BoolValue(strASCII(self.str()))
		}
		if flags := self.str().flags; flags&strJapaneseMask != 0 {
			return BoolValue(japaneseValid(self.str().bytes(), flags))
		}
		if enc := mrb.GetIV(self, "@__enc"); !enc.IsNil() {
			name := enc.String()
			switch name {
			case "ASCII-8BIT", "BINARY":
				return trueValue
			case "US-ASCII":
				for _, c := range self.str().bytes() {
					if c >= 0x80 {
						return falseValue
					}
				}
				return trueValue
			}
		}
		return BoolValue(mrb.StrCoderange(self) != StrBroken)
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
			if !bv.IsInt() {
				return mrb.Raise(mrb.rangeError, "bignum too big to convert into 'long'")
			}
			base = bv.Int64()
			if base < 0 || base == 1 || base > 36 {
				return mrb.Raisef(mrb.argumentError, "invalid radix %d", base)
			}
		}
		return mrb.strToInum(strView(self.str()), int(base))
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "hex", func(mrb *MrbState, self Value) Value {
		s := strings.TrimLeft(strView(self.str()), " \t\r\n\f\v")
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
			return mrb.IntValue(n)
		}
		if n, ok := new(big.Int).SetString(digits, 16); ok {
			return mrb.bigValue(n)
		}
		return IntValue(0)
	}, ArgsNone())
	aref := func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if len(a) == 1 && a[0].Type() == MrbTTString {
			if _, err := mrb.strCheck(self.str(), a[0].str()); err != nil {
				return mrb.RaiseError(err)
			}
		}
		if len(a) == 2 && !(a[0].IsInt() && a[1].IsInt()) || len(a) == 1 && !a[0].IsInt() && a[0].Type() != MrbTTRange && a[0].Type() != MrbTTString {
			ix := make([]Value, len(a))
			for i, v := range a {
				n, err := mrb.implicitInt(v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				ix[i] = IntValue(n)
			}
			a = ix
		}
		if StrBinary(self) && !strWide(self.str().flags) {
			b := self.str().bytes()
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
				if bytes.Contains(b, a[0].str().bytes()) {
					return mrb.strDerive(a[0], a[0].str().bytes())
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
		s := self.str()
		b := s.bytes()
		if strPlain7(s) && len(a) >= 1 && a[0].IsInt() && (len(a) == 1 || a[1].IsInt()) {
			nc := len(b)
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
			return mrb.strDerive(self, b[i:i+n])
		}
		cs := mrb.strCharSpan(self)
		nc := cs.n()
		sub := func(beg, end int) Value { return mrb.strDerive(self, b[cs.off(beg):cs.off(end)]) }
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
				return mrb.strDerive(self, nil)
			}
			if end > nc {
				end = nc
			}
			return sub(beg, end)
		}
		if len(a) == 1 && a[0].Type() == MrbTTString {
			if bytes.Contains(b, a[0].str().bytes()) {
				return mrb.strDerive(a[0], a[0].str().bytes())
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
	// capitalized is self capitalized, with the options of upcase and downcase
	capitalized := func(mrb *MrbState, self Value) (string, error) {
		s, args := self.String(), mrb.GetArgs()
		if len(args) == 0 {
			return string(ucd.Capitalize([]byte(s))), nil
		}
		low, err := mrb.strCaseOpts(self, args, false)
		if err != nil || len(low) == 0 {
			return "", err
		}
		_, n := utf8.DecodeRune(low)
		first, err := mrb.strCaseOpts(mrb.strDerive(self, low[:n]), args, true)
		return string(first) + string(low[n:]), err
	}
	mrb.DefineMethodV(sc, "capitalize", func(mrb *MrbState, self Value) Value {
		s, err := capitalized(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return mrb.StrNew(s)
	}, ArgsAny())
	mrb.DefineMethodV(sc, "capitalize!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		next, err := capitalized(mrb, self)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if next == self.String() {
			return nilValue
		}
		mrb.strSetOwned(mrb.str(self), []byte(next))
		return self
	}, ArgsAny())
	mrb.DefineMethodV(sc, "count", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) == 0 {
			return mrb.Raise(mrb.argumentError, "wrong number of arguments (given 0, expected 1+)")
		}
		match, err := strBuildMatcherFor(mrb, self, args)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if err := mrb.strCheckValid(self, args); err != nil {
			return mrb.RaiseError(err)
		}
		var n int64
		for _, r := range self.String() {
			if match(r) {
				n++
			}
		}
		return IntValue(n)
	}, ArgsAny())
	mrb.DefineMethodV(sc, "ord", func(mrb *MrbState, self Value) Value {
		b := self.str().bytes()
		if len(b) == 0 {
			return mrb.Raise(mrb.argumentError, "empty string")
		}
		if flags := self.str().flags; flags&strEncodingMask != 0 {
			r, _, st := encDecode(b, flags)
			if st == encInvalid {
				return mrb.Raisef(mrb.argumentError, "invalid byte sequence in %s", strEncName(flags))
			}
			if strWide(flags) && st == encOK {
				return IntValue(int64(r))
			}
			c := 0
			for _, x := range b[:mrb.strCharSpan(self).off(1)] {
				c = c<<8 | int(x)
			}
			return IntValue(int64(c))
		}
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			return mrb.Raise(mrb.argumentError, "invalid byte sequence in UTF-8")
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
		out, _, err := strTranslate(mrb, self.String(), fromS.String(), toS.String())
		if err != nil {
			return mrb.RaiseError(err)
		}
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
		out, changed, err := strTranslate(mrb, self.String(), fromS.String(), toS.String())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !changed {
			return nilValue
		}
		mrb.strSetOwned(mrb.str(self), []byte(out))
		return self
	}, ArgsReq(2))
	mrb.DefineMethodV(sc, "freeze", func(mrb *MrbState, self Value) Value { self.basic().frozen = true; return self }, ArgsNone())
	mrb.DefineMethodV(sc, "dup", func(mrb *MrbState, self Value) Value {
		if b := self.basic(); b.classID != classIDOf(mrb.stringClass) || b.hasGenericIV {
			return objDup(mrb, self) // a subclass's or one with ivars: Kernel#dup
		}
		rs := mrb.str(self)
		rb := mrb.strBytes(rs)
		if len(rb) >= 256 && rs.bufIdx != 0 {
			v := mrb.strValue(rb[:len(rb):len(rb)])
			v.basic().flags = (rs.flags &^ strFlagSpan) | strFlagShared
			rs.flags |= strFlagShared
			return v
		}
		v := mrb.StrNewBytes(rb)
		v.basic().flags = rs.flags &^ (strFlagShared | strFlagSpan) // the encoding
		return v
	}, ArgsNone())
	mrb.DefineMethodV(sc, "b", func(mrb *MrbState, self Value) Value {
		src := mrb.str(self)
		sb := mrb.strBytes(src)
		if len(sb) < 256 || src.bufIdx == 0 {
			v := mrb.StrNewBytes(sb)
			v.basic().flags |= strFlagBinary
			return v
		}
		// a longer one shares the bytes until either String is written to
		v := mrb.strValue(sb[:len(sb):len(sb)])
		v.basic().flags |= strFlagBinary | strFlagShared
		src.flags |= strFlagShared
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
	utf16Enc := encObj("UTF-16", false)
	utf32Enc := encObj("UTF-32", false)
	encCls.Const("UTF_16", utf16Enc)
	encCls.Const("UTF_32BE", utf32BEEnc)
	encCls.Const("UTF_32LE", utf32LEEnc)
	encCls.Const("UTF_32", utf32Enc)
	encCls.Const("ISO_8859_1", iso88591Enc)
	encCls.Const("Windows_1252", win1252Enc)
	encCls.Const("ISO_2022_JP", iso2022JpEnc)
	encCls.Const("EUC_JP", eucJpEnc)
	encCls.Const("Shift_JIS", sjisEnc)
	encCls.Const("SHIFT_JIS", sjisEnc)
	encCls.Const("SJIS", sjisEnc)
	encCls.Const("CP932", windows31JEnc)
	encCls.Const("Windows_31J", windows31JEnc)
	encCls.Const("WINDOWS_31J", windows31JEnc)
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
		case "ISO-2022-JP", "UTF-7", "UTF-16", "UTF-32":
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
		case "UTF-16BE":
			return utf16BEEnc
		case "UTF-16":
			return utf16Enc
		case "UTF-16LE":
			return utf16LEEnc
		case "UTF-32BE":
			return utf32BEEnc
		case "UTF-32":
			return utf32Enc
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
	encCls.DefineClassMethod("list", func(mrb *MrbState, _ Value) MrbValue {
		out := []Value{utf8Enc, binEnc, usAsciiEnc, gb18030Enc, utf16BEEnc, utf16LEEnc, utf16Enc, utf32BEEnc, utf32LEEnc, utf32Enc,
			iso2022JpEnc, eucJpEnc, sjisEnc, windows31JEnc, utf7Enc}
		return mrb.aryValue(append(out, sbObjs...))
	}, ArgsNone())
	// encAliases are the names of an encoding besides its own
	encAliases := func(name string) []string {
		switch name {
		case "UTF-8":
			return []string{"CP65001"}
		case "ASCII-8BIT":
			return []string{"BINARY"}
		case "US-ASCII":
			return []string{"ASCII"}
		case "EUC-JP":
			return []string{"eucJP"}
		case "Windows-31J":
			return []string{"CP932", "csWindows31J", "SJIS", "PCK"}
		}
		if i, ok := sbByName[strings.ToUpper(name)]; ok {
			return sbEncodings[i].aliases
		}
		return nil
	}
	encCls.DefineMethod("names", func(mrb *MrbState, self Value) MrbValue {
		name := mrb.GetIV(self, "@name").String()
		names := append([]string{name}, encAliases(name)...)
		if self == encFind("locale") {
			names = append(names, "locale", "external", "filesystem")
		}
		return mrb.Value(names)
	}, ArgsNone())
	encCls.DefineClassMethod("aliases", func(mrb *MrbState, _ Value) MrbValue {
		h := mrb.HashNew()
		names := []string{"UTF-8", "ASCII-8BIT", "US-ASCII", "EUC-JP", "Windows-31J"}
		for _, e := range sbEncodings {
			names = append(names, e.name)
		}
		for _, n := range names {
			for _, a := range encAliases(n) {
				mrb.HashSet(h, mrb.StrNew(a), mrb.StrNew(n))
			}
		}
		mrb.HashSet(h, mrb.StrNew("locale"), mrb.StrNew("UTF-8"))
		return h
	}, ArgsNone())
	var encodingFlag func(mrb *MrbState, arg Value) uint32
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
		mrb.defaultExtFlags = encodingFlag(mrb, defaultExt)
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
	wideObjs := []Value{utf16BEEnc, utf16LEEnc, utf32BEEnc, utf32LEEnc, utf16Enc, utf32Enc}
	flagsEnc := func(flags uint32) Value {
		if i, ok := wideIndex(flags); ok {
			return wideObjs[i]
		}
		if i, ok := sbIndex(flags); ok {
			return sbObjs[i]
		}
		switch flags & strEncodingMask {
		case strFlagBinary:
			return binEnc
		case strFlagUSASCII:
			return usAsciiEnc
		case strFlagShiftJIS:
			return sjisEnc
		case strFlagWindows31J:
			return windows31JEnc
		case strFlagEUCJP:
			return eucJpEnc
		default:
			return utf8Enc
		}
	}
	mrb.DefineMethodV(sc, "encoding", func(mrb *MrbState, self Value) Value {
		return flagsEnc(self.str().flags)
	}, ArgsNone())
	// compatible?(a, b): the encoding a and b can be joined in, or nil;
	// a Symbol or Regexp counts by its text, an Encoding only as itself
	encCls.DefineClassMethodV("compatible?", func(mrb *MrbState, _ Value) Value {
		a, b := mrb.GetArgs2()
		text := func(v Value) (bytes []byte, flags uint32, ok bool) {
			switch {
			case v.Type() == MrbTTString:
				s := mrb.str(v)
				return mrb.strBytes(s), s.flags, true
			case v.IsSym():
				return []byte(mrb.Name(v.Sym())), 0, true
			}
			if s := mrb.GetIV(v, "@source"); s.Type() == MrbTTString {
				rs := mrb.str(s)
				return mrb.strBytes(rs), rs.flags, true
			}
			return nil, 0, false
		}
		if xb, xf, ok1 := text(a); ok1 {
			if yb, yf, ok2 := text(b); ok2 {
				if enc, ok := strCompatBytes(xf, xb, yf, yb); ok {
					return flagsEnc(enc)
				}
				return nilValue
			}
		}
		enc := func(v Value) Value {
			if v.Type() == MrbTTObject && mrb.IsKindOf(v, encCls) {
				return v
			}
			if _, f, ok := text(v); ok {
				return flagsEnc(f)
			}
			return nilValue
		}
		if x, y := enc(a), enc(b); x == y {
			return x
		}
		return nilValue
	}, ArgsReq(2))
	encodingFlag = func(mrb *MrbState, arg Value) uint32 {
		if arg.Type() == MrbTTObject {
			switch arg {
			case utf8Enc:
				return 0
			case usAsciiEnc:
				return strFlagUSASCII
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
			name = strUnsafeKey(arg.str().bytes())
		} else {
			name = arg.String()
		}
		switch {
		case strings.EqualFold(name, "ASCII-8BIT"), strings.EqualFold(name, "BINARY"):
			return strFlagBinary
		case strings.EqualFold(name, "UTF-8"):
			return 0
		case strings.EqualFold(name, "US-ASCII"), strings.EqualFold(name, "ASCII"):
			return strFlagUSASCII
		case strings.EqualFold(name, "SHIFT_JIS"):
			return strFlagShiftJIS
		case strings.EqualFold(name, "WINDOWS-31J"), strings.EqualFold(name, "CP932"), strings.EqualFold(name, "SJIS"):
			return strFlagWindows31J
		case strings.EqualFold(name, "EUC-JP"), strings.EqualFold(name, "EUCJP"):
			return strFlagEUCJP
		}
		if f := wideFlags(name); f != 0 {
			return f
		}
		return sbFlags(name)
	}
	// encodingArg is an encoding a method is given: its flags, name, and
	// whether there is one
	type encodingName struct {
		flags uint32
		name  string
	}
	encodingNames := map[string]encodingName{} // as programs spell them
	encodingArg := func(mrb *MrbState, arg Value) (flags uint32, name string, ok bool) {
		if arg.Type() == MrbTTObject {
			switch arg {
			case utf8Enc:
				return 0, "UTF-8", true
			case binEnc:
				return strFlagBinary, "ASCII-8BIT", true
			}
			name = mrb.GetIV(arg, "@name").String()
			return encodingFlag(mrb, arg), name, true
		}
		if arg.Type() != MrbTTString {
			sv, err := mrb.convertType(arg, MrbTTString, "String", "to_str")
			if err != nil {
				mrb.RaiseError(err)
				return 0, "", false
			}
			arg = sv
		}
		if n, ok := encodingNames[strUnsafeKey(arg.str().bytes())]; ok {
			return n.flags, n.name, true
		}
		spelled := arg.String()
		e := encFind(spelled)
		if e.IsNil() {
			return 0, spelled, false
		}
		n := encodingName{encodingFlag(mrb, e), mrb.GetIV(e, "@name").String()}
		if len(encodingNames) < 64 {
			encodingNames[spelled] = n
		}
		return n.flags, n.name, true
	}
	mrb.DefineMethodRaw(sc, mrb.Intern("force_encoding"), Method{Func: func(mrb *MrbState, self Value) Value {
		arg := mrb.GetArgsFirst()
		flags := uint32(0)
		if arg.Type() == MrbTTObject {
			flags = encodingFlag(mrb, arg)
		} else {
			f, name, ok := encodingArg(mrb, arg)
			if !ok {
				if mrb.exc != nil {
					return nilValue
				}
				return mrb.Raisef(mrb.argumentError, "unknown encoding name - %s", name)
			}
			flags = f
		}
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		self.str().flags = self.str().flags&^(strEncodingMask|strFlagCRMask) | flags
		return self
	}, Aspec: ArgsReq(1), special: methodStrForceEncoding})
	// a literal's encoding tag (prism.go)
	mrb.AliasMethod(sc, mrb.Intern("__oruby_tag_literal"), mrb.Intern("force_encoding"))
	mrb.DefineMethodV(sc, "undump", func(mrb *MrbState, self Value) Value {
		s := self.str()
		if strWide(s.flags) {
			return mrb.Raisef(mrb.ClassGetUnder(mrb.EncodingClass(), "CompatibilityError"),
				"ASCII incompatible encoding: %s", strEncName(s.flags))
		}
		b, isUTF8, encName, named, err := strUndump(s.bytes())
		if err != nil {
			return mrb.Raise(mrb.ClassGet("RuntimeError"), err.Error())
		}
		enc := s.flags & strEncodingMask
		if isUTF8 {
			enc = 0
		}
		if named {
			var ok bool
			if enc, _, ok = encodingArg(mrb, mrb.StrNew(encName)); !ok {
				if mrb.exc != nil {
					return nilValue
				}
				return mrb.Raise(mrb.ClassGet("RuntimeError"), "dumped string has unknown encoding name")
			}
		}
		out := mrb.strValue(b)
		out.str().flags |= enc
		return out
	}, ArgsNone())
	// encode(dst = default, src = self's, **opts)
	strApplyEnc := func(mrb *MrbState, dst Value) Value {
		args := mrb.positionalArgs()
		opts := mrb.KeywordArgsValue()
		if n := len(args); n > 0 && args[n-1].Type() == MrbTTHash {
			opts, args = args[n-1], args[:n-1]
		}
		s := dst.str()
		var srcArg, dstArg Value = nilValue, nilValue
		if len(args) > 0 {
			dstArg = args[0]
		}
		if len(args) > 1 {
			srcArg = args[1]
		}
		t := transcoding{src: s.flags & strEncodingMask}
		srcName, dstName, srcOK, dstOK := "", "", true, true
		if !srcArg.IsNil() {
			t.src, srcName, srcOK = encodingArg(mrb, srcArg)
		}
		t.dst = t.src
		if !dstArg.IsNil() {
			t.dst, dstName, dstOK = encodingArg(mrb, dstArg)
			t.ascii = dstName == "US-ASCII"
		}
		if !srcOK || !dstOK {
			if mrb.exc != nil {
				return nilValue
			}
			if srcArg.IsNil() {
				srcName = strEncName(t.src)
			}
			return mrb.Raisef(mrb.ClassGetUnder(encCls, "ConverterNotFoundError"),
				"code converter not found (%s to %s)", srcName, dstName)
		}
		var ok bool
		if t.o, ok = mrb.encodeOptions(opts); !ok {
			return nilValue
		}
		if t.src == t.dst && !t.o.decorated && !(t.ascii && t.src == 0) {
			s.flags = s.flags&^(strEncodingMask|strFlagCRMask) | t.dst
			// MRI scrubs a string encoded to its own encoding only with
			// invalid: :replace
			if t.src == 0 && t.o.invalidReplace && !utf8.Valid(s.bytes()) {
				rep := []byte("\uFFFD")
				if t.o.hasReplace {
					rep = t.o.replace
				}
				mrb.strSetOwned(s, scrubUTF8(mrb.strBytes(s), rep))
				s.flags &^= strFlagCRMask
			}
			return dst
		}
		if !t.o.decorated && !strWide(t.src) && !strWide(t.dst) && strASCII(s) {
			s.flags = s.flags&^(strEncodingMask|strFlagCRMask) | t.dst // the same bytes
			return dst
		}
		out, ok := mrb.strTranscode(mrb.strBytes(s), t)
		if !ok {
			return nilValue
		}
		mrb.strSetOwned(s, out)
		s.flags = s.flags&^(strEncodingMask|strFlagShared|strFlagCRMask) | t.dst
		return dst
	}
	mrb.DefineMethodV(sc, "encode", func(mrb *MrbState, self Value) Value {
		dup := mrb.StrNewBytes(self.str().bytes())
		dup.basic().flags = self.basic().flags & strEncodingMask
		return strApplyEnc(mrb, dup)
	}, ArgsAny())
	mrb.DefineMethodV(sc, "encode!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		mrb.strEnsureUnshared(mrb.str(self))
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
			repl = sv.str().bytes()
			if !StrBinary(sv) && !utf8.Valid(repl) {
				return mrb.Raise(mrb.argumentError, "replacement must be valid byte sequence")
			}
			hasRepl = true
		} else if blk.IsNil() {
			repl = []byte("\uFFFD")
			hasRepl = true
		}

		b := self.str().bytes()
		if StrBinary(self) || utf8.Valid(b) {
			if inplace {
				return self
			}
			dup := mrb.StrNewBytes(b)
			dup.basic().flags |= self.basic().flags & strEncodingMask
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
				out = append(out, sv.str().bytes()...)
			}
			i++
		}
		if inplace {
			mrb.strSetOwned(mrb.str(self), out)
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
		b := self.str().bytes()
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
		cs := mrb.strCharSpan(self)
		for i, n := 0, cs.n(); i < n; i++ {
			if _, err := mrb.Yield(blk, mrb.strDerive(self, cs.b[cs.off(i):cs.off(i+1)])); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone())
	mrb.DefineMethodV(sc, "chars", func(mrb *MrbState, self Value) Value {
		cs := mrb.strCharSpan(self)
		out := make([]Value, cs.n())
		for i := range out {
			out[i] = mrb.strDerive(self, cs.b[cs.off(i):cs.off(i+1)])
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
		b := self.str().bytes()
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
		rs := mrb.str(self)
		c := byte(args[1].Int64() & 0xff)
		i := orig
		if i < 0 {
			i += rs.len()
		}
		if i < 0 || i >= rs.len() {
			return mrb.Raisef(mrb.indexError, "index %d out of string", orig)
		}
		ascii := strIsCRASCII(rs) && c < 0x80
		mrb.strMutableBytes(rs)[i] = c
		if ascii {
			rs.flags |= strCRASCII
		}
		return args[1]
	}, ArgsReq(2))
	mrb.DefineMethodV(sc, "byteslice", strByteslice, ArgsArg(1, 1))
	mrb.DefineMethodV(sc, "bytesplice", strBytesplice, ArgsArg(2, 3))
	// __oruby_raw_bytesplice(pos, len, str): bytes replaced wherever the
	// characters are, whatever the encodings (stringio.rb)
	mrb.DefineMethodV(sc, "__oruby_raw_bytesplice", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		if len(a) != 3 || !a[0].IsInt() || !a[1].IsInt() || a[2].Type() != MrbTTString {
			return mrb.Raise(mrb.argumentError, "position, length and String expected")
		}
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		rs, add := mrb.str(self), mrb.strBytes(a[2].str())
		pos, n := int(a[0].Int()), int(a[1].Int())
		rb := mrb.strBytes(rs)
		if pos < 0 || n < 0 || pos+n > len(rb) {
			return mrb.Raise(mrb.indexError, "out of string")
		}
		switch {
		case pos == len(rb):
			mrb.strAppendBytesSmart(rs, add)
		case n == len(add):
			copy(mrb.strMutableBytes(rs)[pos:], add)
		default:
			mrb.strSetOwned(rs, append(append(append(make([]byte, 0, len(rb)-n+len(add)), rb[:pos]...), add...), rb[pos+n:]...))
		}
		return self
	}, ArgsReq(3))
	mrb.DefineMethodV(sc, "replace", func(mrb *MrbState, self Value) Value {
		if self.basic().frozen {
			return mrb.RaiseError(mrb.frozenErr(self))
		}
		o, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		rs, os := mrb.str(self), mrb.str(o)
		rs.flags = rs.flags&^strEncodingMask | os.flags&strEncodingMask
		if o.basic().frozen && os.bufIdx != 0 {
			wasShared := rs.flags&strFlagShared != 0
			ob := mrb.strBufs[os.bufIdx]
			if rs.bufIdx == 0 {
				rs.bufIdx = mrb.allocStrBuf(ob[:len(ob):len(ob)])
			} else {
				_ = wasShared
				mrb.strBufs[rs.bufIdx] = ob[:len(ob):len(ob)]
			}
			rs.slen = uint32(len(ob))
			rs.flags &^= strFlagSpan | strFlagCRMask
			rs.flags |= strFlagShared
			os.flags |= strFlagShared
		} else {
			mrb.strSetCopy(rs, mrb.strBytes(os))
		}
		return self
	}, ArgsReq(1))
	mrb.DefineMethodV(sc, "__sub_replace", strSubReplace, ArgsReq(3))
}

func strIndex(mrb *MrbState, self Value, byBytes bool) Value {
	a := mrb.GetArgs()
	if a[0].Type() != MrbTTString {
		s, err := mrb.convertType(a[0], MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		a = append([]Value{s}, a[1:]...)
	}
	if _, err := mrb.strCheck(self.str(), a[0].str()); err != nil {
		return mrb.RaiseError(err)
	}
	sub := a[0].str().bytes()
	b := self.str().bytes()
	off := 0
	if len(a) > 1 {
		off = int(a[1].Int())
	}
	if byBytes || strPlain7(self.str()) {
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
	cs := mrb.strCharSpan(self)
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
	b := self.str().bytes()
	toIdx := func(v Value) (int, bool) {
		if v.IsInt() {
			return int(v.Int()), true
		}
		iv, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
		if err != nil {
			mrb.RaiseError(err)
			return 0, false
		}
		if iv.Type() == MrbTTBigInt {
			mrb.Raisef(mrb.rangeError, "bignum too big to convert into `long'")
			return 0, false
		}
		return int(iv.Int()), true
	}
	if len(a) == 1 && a[0].Type() == MrbTTRange {
		r := a[0].rng()
		beg, ok := toIdx(r.beg)
		if !ok {
			return nilValue
		}
		if beg < 0 {
			beg += len(b)
		}
		if beg < 0 || beg > len(b) {
			return nilValue
		}
		if r.end.IsNil() {
			v, _ := mrb.StrByteSubseq(self, beg, len(b)-beg)
			return v
		}
		end, ok := toIdx(r.end)
		if !ok {
			return nilValue
		}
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
		v, _ := mrb.StrByteSubseq(self, beg, end-beg)
		return v
	}
	i, ok := toIdx(a[0])
	if !ok {
		return nilValue
	}
	if i < 0 {
		i += len(b)
	}
	n := 1
	if len(a) > 1 {
		n, ok = toIdx(a[1])
		if !ok {
			return nilValue
		}
	}
	if i < 0 || i > len(b) || n < 0 || (len(a) == 1 && i == len(b)) {
		return nilValue
	}
	if i+n > len(b) {
		n = len(b) - i
	}
	v, _ := mrb.StrByteSubseq(self, i, n)
	return v
}

func strSubReplace(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	if a[0].Type() != MrbTTString || a[1].Type() != MrbTTString {
		return mrb.Raise(mrb.typeError, "no implicit conversion into String")
	}
	rep, pat := a[0].str().bytes(), a[1].str().bytes()
	found := int(a[2].Int())
	b := self.str().bytes()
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
		return mrb.RaiseError(mrb.frozenErr(self))
	}
	a := mrb.GetArgs()
	val, err := mrb.convertType(a[len(a)-1], MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	rep := val.str().bytes()
	b := self.str().bytes()
	cs := mrb.strCharSpan(self)
	nc := cs.n()
	enc, err := mrb.strCheck(self.str(), val.str())
	if err != nil {
		return mrb.RaiseError(err)
	}
	setEnc := func() { self.str().flags = self.str().flags&^strEncodingMask | enc }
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
		sub := a[0].str().bytes()
		idx := bytes.Index(b, sub)
		if idx < 0 {
			return mrb.Raise(mrb.indexError, "string not matched")
		}
		mrb.strSetOwned(mrb.str(self), append(append(append([]byte(nil), b[:idx]...), rep...), b[idx+len(sub):]...))
		self.str().flags &^= strFlagCRMask
		setEnc()
		return val
	default:
		return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Integer", mrb.typeNameForError(a[0]))
	}
	bb, eb := cs.off(beg), cs.off(end)
	if s := mrb.str(self); eb-bb == len(rep) {
		keepOffs := cs.offs
		ascii := keepOffs == nil && len(b) >= strSpanMin && s.flags&strEncodingMask == 0 && bytesASCII(rep)
		_, repChar := utf8.DecodeRune(rep)
		sameChar := keepOffs != nil && end-beg == 1 && len(rep) > 0 && len(b) >= strSpanMin && s.flags&strEncodingMask == enc &&
			((enc == 0 && repChar == len(rep)) || (enc == strFlagBinary && len(rep) == 1))
		copy(mrb.strMutableBytes(s)[bb:eb], rep)
		s.flags &^= strFlagCRMask
		if ascii && enc == 0 {
			s.flags |= strCRASCII
		} else if sameChar {
			mrb.keepCharSpan(s, keepOffs)
		}
	} else {
		mrb.strSetOwned(s, append(append(append(make([]byte, 0, len(b)-(eb-bb)+len(rep)), b[:bb]...), rep...), b[eb:]...))
	}
	setEnc()
	return val
}

func strRindex(mrb *MrbState, self Value) Value {
	a := mrb.GetArgs()
	if a[0].Type() != MrbTTString {
		s, err := mrb.convertType(a[0], MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		a = append([]Value{s}, a[1:]...)
	}
	if _, err := mrb.strCheck(self.str(), a[0].str()); err != nil {
		return mrb.RaiseError(err)
	}
	sub := a[0].str().bytes()
	b := self.str().bytes()
	if strPlain7(self.str()) {
		off := len(b)
		if len(a) > 1 {
			off = int(a[1].Int())
			if off < 0 {
				off += len(b)
			}
			if off < 0 {
				return nilValue
			}
			if off > len(b) {
				off = len(b)
			}
		}
		if len(sub) == 0 {
			return IntValue(int64(off))
		}
		end := off + len(sub)
		if end > len(b) {
			end = len(b)
		}
		idx := bytes.LastIndex(b[:end], sub)
		if idx < 0 || idx > off {
			return nilValue
		}
		return IntValue(int64(idx))
	}
	cs := mrb.strCharSpan(self)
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
	// digits is the end of the digits from i; an underscore counts between two
	digit := func(i int) bool { return i < len(s) && s[i] >= '0' && s[i] <= '9' }
	digits := func(i int) int {
		for digit(i) || i < len(s) && s[i] == '_' && i > 0 && digit(i-1) && digit(i+1) {
			i++
		}
		return i
	}
	start := 0
	if s != "" && (s[0] == '+' || s[0] == '-') {
		start = 1
	}
	i := digits(start)
	whole := i > start
	if i < len(s) && s[i] == '.' && digit(i+1) {
		i = digits(i + 1)
	} else if !whole {
		return 0
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if digit(j) {
			i = digits(j)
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
		pad = pv.str().bytes()
		if len(pad) == 0 {
			return mrb.Raise(mrb.argumentError, "zero width padding")
		}
	}
	b := self.str().bytes()
	n := width - len(b)
	if !strASCII(self.str()) {
		n = width - mrb.strCharSpan(self).n()
	}
	if n <= 0 {
		return mrb.strDerive(self, b)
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
		if strWide(s.flags) {
			return IntValue(int64(mrb.strCharSpan(self).n()))
		}
		return IntValue(int64(len(s.bytes())))
	}
	if s.flags&strFlagUSASCII != 0 {
		return IntValue(int64(len(s.bytes())))
	}
	if s.flags&strJapaneseMask != 0 {
		if len(s.bytes()) >= strSpanMin {
			return IntValue(int64(mrb.strCharSpan(self).n()))
		}
		n := int64(0)
		for b := s.bytes(); len(b) > 0; n++ {
			b = b[max(1, japaneseCharWidth(b, s.flags)):]
		}
		return IntValue(n)
	}
	if s.flags&strFlagCRMask == strCRASCII {
		return IntValue(int64(len(s.bytes())))
	}
	if len(s.bytes()) >= strSpanMin {
		return IntValue(int64(mrb.strCharSpan(self).n()))
	}
	return IntValue(int64(utf8.RuneCount(s.bytes())))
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
	args := mrb.GetArgs()
	rs := mrb.str(self)
	if len(args) == 1 && args[0].Type() == MrbTTString {
		if err := mrb.strTake(rs, args[0].str()); err != nil {
			return mrb.RaiseError(err)
		}
		mrb.strAppendBytesSmart(rs, mrb.strBytes(args[0].str()))
		return self
	}
	var origSelf []byte
	for _, o := range args {
		if o == self {
			origSelf = bytes.Clone(mrb.strBytes(rs)) // s.concat(s, s) appends s as it was
			break
		}
	}
	for _, o := range args {
		switch o.Type() {
		case MrbTTString:
			b := mrb.strBytes(o.str())
			if o == self {
				b = origSelf
			}
			if err := mrb.strTake(rs, o.str()); err != nil {
				return mrb.RaiseError(err)
			}
			mrb.strAppendBytesSmart(rs, b)
		case MrbTTInteger:
			c := o.Int()
			enc := rs.flags & strEncodingMask
			if enc == strFlagBinary || charmapOf(enc) != nil {
				if c < 0 || c > 255 {
					return mrb.Raisef(mrb.rangeError, "%d out of char range", c)
				}
				mrb.strAppendByte(rs, byte(c))
				break
			}
			if c < 0 || c > utf8.MaxRune {
				return mrb.Raisef(mrb.rangeError, "%d out of char range", c)
			}
			if strWide(enc) {
				var tmp [8]byte
				ob, _ := encAppend(tmp[:0], rune(c), enc)
				mrb.strAppendBytes(rs, ob)
				break
			}
			var tmp [4]byte
			ob := utf8.AppendRune(tmp[:0], rune(c))
			mrb.strAppendBytes(rs, ob)
		default:
			sv, err := mrb.convertType(o, MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			if err := mrb.strTake(rs, sv.str()); err != nil {
				return mrb.RaiseError(err)
			}
			mrb.strAppendBytesSmart(rs, mrb.strBytes(sv.str()))
		}
	}
	return self
}

func strPartition(mrb *MrbState, self Value) Value {
	sepV, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	if _, err := mrb.strCheck(self.str(), sepV.str()); err != nil {
		return mrb.RaiseError(err)
	}
	b := self.str().bytes()
	sep := sepV.str().bytes()
	idx := bytes.Index(b, sep)
	if idx < 0 {
		return mrb.AryNewFromValues(mrb.strDerive(self, b), mrb.strDerive(self, nil), mrb.strDerive(self, nil))
	}
	return mrb.AryNewFromValues(
		mrb.strDerive(self, b[:idx]),
		mrb.strDerive(sepV, sep),
		mrb.strDerive(self, b[idx+len(sep):]),
	)
}

func strRpartition(mrb *MrbState, self Value) Value {
	sepV, err := mrb.convertType(mrb.GetArgsFirst(), MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	if _, err := mrb.strCheck(self.str(), sepV.str()); err != nil {
		return mrb.RaiseError(err)
	}
	b := self.str().bytes()
	sep := sepV.str().bytes()
	idx := bytes.LastIndex(b, sep)
	if idx < 0 {
		return mrb.AryNewFromValues(mrb.strDerive(self, nil), mrb.strDerive(self, nil), mrb.strDerive(self, b))
	}
	return mrb.AryNewFromValues(
		mrb.strDerive(self, b[:idx]),
		mrb.strDerive(sepV, sep),
		mrb.strDerive(self, b[idx+len(sep):]),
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

// strDigest is String#hash: of the bytes, and of the encoding where the
// bytes alone do not tell.
func strDigest(s *RString) uint64 {
	var h uint64 = 14695981039346656037
	for _, c := range s.bytes() {
		h ^= uint64(c)
		h *= 1099511628211
	}
	if strOdd(s) {
		h ^= uint64(s.flags & strEncodingMask)
		h *= 1099511628211
	}
	return h >> 2
}

type strSelector struct {
	neg    bool
	chars  []rune
	ranges [][2]rune
}

func (s *strSelector) matches(r rune) bool {
	inSet := false
	for _, c := range s.chars {
		if r == c {
			inSet = true
			break
		}
	}
	if !inSet {
		for _, rg := range s.ranges {
			if r >= rg[0] && r <= rg[1] {
				inSet = true
				break
			}
		}
	}
	if s.neg {
		return !inSet
	}
	return inSet
}

func parseStrSelector(mrb *MrbState, sel string) (strSelector, error) {
	var out strSelector
	runes := []rune(sel)
	if len(runes) > 1 && runes[0] == '^' {
		out.neg = true
		runes = runes[1:]
	}
	nextTok := func(i int) (r rune, escaped bool, next int) {
		if runes[i] == '\\' && i+1 < len(runes) {
			return runes[i+1], true, i + 2
		}
		return runes[i], false, i + 1
	}
	for i := 0; i < len(runes); {
		c1, _, n1 := nextTok(i)
		if n1 < len(runes) && runes[n1] == '-' && n1+1 < len(runes) {
			c2, _, n2 := nextTok(n1 + 1)
			if c1 > c2 {
				return strSelector{}, mrb.errorf(mrb.argumentError, "invalid range \"%c-%c\" in string transliteration", c1, c2)
			}
			out.ranges = append(out.ranges, [2]rune{c1, c2})
			i = n2
		} else {
			out.chars = append(out.chars, c1)
			i = n1
		}
	}
	return out, nil
}

func strBuildMatcher(mrb *MrbState, args []Value) (func(rune) bool, error) {
	return strBuildMatcherFor(mrb, nilValue, args)
}

func strBuildMatcherFor(mrb *MrbState, self Value, args []Value) (func(rune) bool, error) {
	sels := make([]strSelector, len(args))
	for i, a := range args {
		sv, err := mrb.convertType(a, MrbTTString, "String", "to_str")
		if err != nil {
			return nil, err
		}
		if !self.IsNil() {
			if _, err := mrb.strCheck(self.str(), sv.str()); err != nil {
				return nil, err
			}
		}
		parsed, err := parseStrSelector(mrb, sv.String())
		if err != nil {
			return nil, err
		}
		sels[i] = parsed
	}
	return func(r rune) bool {
		for i := range sels {
			if !sels[i].matches(r) {
				return false
			}
		}
		return true
	}, nil
}

func isAsciiStripByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f' || c == 0
}

func (mrb *MrbState) strStripBounds(self Value, args []Value, left, right bool) (int, int, error) {
	b := self.str().bytes()
	start, end := 0, len(b)
	binary := StrBinary(self)
	if len(args) == 0 {
		if left {
			for start < end && isAsciiStripByte(b[start]) {
				start++
			}
			if start < end && !binary && b[start] >= 0x80 {
				if r, sz := utf8.DecodeRune(b[start:end]); r == utf8.RuneError && sz == 1 {
					return 0, 0, mrb.errorf(mrb.argumentError, "invalid byte sequence in UTF-8")
				}
			}
		}
		if right {
			// a String broken anywhere, as Ruby (rstrip_offset)
			if !binary && !utf8.Valid(b) {
				return 0, 0, mrb.errorf(mrb.ClassGetUnder(mrb.EncodingClass(), "CompatibilityError"), "invalid byte sequence in UTF-8")
			}
			for end > start && isAsciiStripByte(b[end-1]) {
				end--
			}
		}
		return start, end, nil
	}
	match, err := strBuildMatcherFor(mrb, self, args)
	if err != nil {
		return 0, 0, err
	}
	if binary {
		if left {
			for start < end && match(rune(b[start])) {
				start++
			}
		}
		if right {
			for end > start && match(rune(b[end-1])) {
				end--
			}
		}
		return start, end, nil
	}
	if left {
		for start < end {
			r, sz := utf8.DecodeRune(b[start:end])
			if r == utf8.RuneError && sz == 1 {
				return 0, 0, mrb.errorf(mrb.argumentError, "invalid byte sequence in UTF-8")
			}
			if !match(r) {
				break
			}
			start += sz
		}
	}
	if right {
		if !utf8.Valid(b) {
			return 0, 0, mrb.errorf(mrb.ClassGetUnder(mrb.EncodingClass(), "CompatibilityError"), "invalid byte sequence in UTF-8")
		}
		for end > start {
			r, sz := utf8.DecodeLastRune(b[start:end])
			if !match(r) {
				break
			}
			end -= sz
		}
	}
	return start, end, nil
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
	if len(args) == 1 && args[0].Type() == MrbTTString {
		s, sel := self.str(), args[0].str()
		if strPlain7(s) && strPlain7(sel) {
			sb := sel.bytes()
			simple := true
			var mask [2]uint64
			for _, c := range sb {
				if c == '^' || c == '-' || c == '\\' {
					simple = false
					break
				}
				mask[c>>6] |= 1 << (c & 63)
			}
			if simple {
				b := s.bytes()
				var out []byte
				for i, c := range b {
					if c < 128 && (mask[c>>6]&(1<<(c&63))) != 0 {
						if out == nil {
							out = make([]byte, i, len(b))
							copy(out, b[:i])
						}
					} else if out != nil {
						out = append(out, c)
					}
				}
				if out == nil {
					return mrb.strDerive(self, b)
				}
				return mrb.strDerive(self, out)
			}
		}
	}
	matchAll, err := strBuildMatcher(mrb, args)
	if err == nil {
		err = mrb.strCheckValid(self, args)
	}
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
	if err == nil {
		err = mrb.strCheckValid(self, args)
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	out, changed := strDeleteRun(self.String(), matchAll)
	if !changed {
		return nilValue
	}
	mrb.strSetOwned(mrb.str(self), []byte(out))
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

// strCheckValid is what count, delete and squeeze ask first: an error for a
// broken self or selector. (A binary String comes here converted.)
func (mrb *MrbState) strCheckValid(self Value, args []Value) error {
	ok := utf8.Valid(self.str().bytes())
	for _, a := range args {
		ok = ok && (a.Type() != MrbTTString || utf8.Valid(a.str().bytes()))
	}
	if !ok {
		return mrb.errorf(mrb.argumentError, "invalid byte sequence in UTF-8")
	}
	return nil
}

func strSqueeze(mrb *MrbState, self Value) Value {
	args := mrb.GetArgs()
	s := self.str()
	if strPlain7(s) {
		b := s.bytes()
		if len(args) == 0 {
			var out []byte
			for i := 1; i < len(b); i++ {
				if b[i] == b[i-1] {
					if out == nil {
						out = make([]byte, i, len(b))
						copy(out, b[:i])
					}
				} else if out != nil {
					out = append(out, b[i])
				}
			}
			if out == nil {
				return mrb.strDerive(self, b)
			}
			return mrb.strDerive(self, out)
		}
		if len(args) == 1 && args[0].Type() == MrbTTString && strPlain7(args[0].str()) {
			sb := args[0].str().bytes()
			simple := true
			var mask [2]uint64
			for _, c := range sb {
				if c == '^' || c == '-' || c == '\\' {
					simple = false
					break
				}
				mask[c>>6] |= 1 << (c & 63)
			}
			if simple {
				var out []byte
				for i := 1; i < len(b); i++ {
					c := b[i]
					if c == b[i-1] && c < 128 && (mask[c>>6]&(1<<(c&63))) != 0 {
						if out == nil {
							out = make([]byte, i, len(b))
							copy(out, b[:i])
						}
					} else if out != nil {
						out = append(out, c)
					}
				}
				if out == nil {
					return mrb.strDerive(self, b)
				}
				return mrb.strDerive(self, out)
			}
		}
	}
	if err := mrb.strCheckValid(self, args); err != nil {
		return mrb.RaiseError(err)
	}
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
	if err := mrb.strCheckValid(self, args); err != nil {
		return mrb.RaiseError(err)
	}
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
	mrb.strSetOwned(mrb.str(self), []byte(out))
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
	rs := mrb.str(self)
	for _, a := range args {
		sv, err := mrb.convertType(a, MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if err := mrb.strTake(rs, sv.str()); err != nil {
			return mrb.RaiseError(err)
		}
		prefix = append(prefix, mrb.strBytes(sv.str())...)
	}
	mrb.strSetOwned(rs, append(prefix, mrb.strBytes(rs)...))
	return self
}

type trRange struct {
	lo, hi rune
	offset int64
}

type trSeq struct {
	ranges []trRange
	total  int64
}

func parseTrSeq(mrb *MrbState, s string) (trSeq, error) {
	var seq trSeq
	rs := []rune(s)
	nextTok := func(i int) (rune, int) {
		if rs[i] == '\\' && i+1 < len(rs) {
			return rs[i+1], i + 2
		}
		return rs[i], i + 1
	}
	for i := 0; i < len(rs); {
		lo, n1 := nextTok(i)
		if n1 < len(rs) && rs[n1] == '-' && n1+1 < len(rs) {
			hi, n2 := nextTok(n1 + 1)
			if lo > hi {
				return trSeq{}, mrb.errorf(mrb.argumentError, "invalid range \"%c-%c\" in string transliteration", lo, hi)
			}
			seq.ranges = append(seq.ranges, trRange{lo: lo, hi: hi, offset: seq.total})
			seq.total += int64(hi-lo) + 1
			i = n2
		} else {
			seq.ranges = append(seq.ranges, trRange{lo: lo, hi: lo, offset: seq.total})
			seq.total++
			i = n1
		}
	}
	return seq, nil
}

func (s trSeq) indexOf(r rune) (int64, bool) {
	for i := len(s.ranges) - 1; i >= 0; i-- {
		rg := s.ranges[i]
		if r >= rg.lo && r <= rg.hi {
			return rg.offset + int64(r-rg.lo), true
		}
	}
	return -1, false
}

func (s trSeq) runeAt(idx int64) rune {
	if idx >= s.total {
		idx = s.total - 1
	}
	for _, rg := range s.ranges {
		n := int64(rg.hi-rg.lo) + 1
		if idx < n {
			return rg.lo + rune(idx)
		}
		idx -= n
	}
	return s.ranges[len(s.ranges)-1].hi
}

func (s trSeq) last() rune {
	return s.ranges[len(s.ranges)-1].hi
}

func strTranslate(mrb *MrbState, s, fromStr, toStr string) (string, bool, error) {
	return strTranslateSqueeze(mrb, s, fromStr, toStr, false)
}

// strTranslateSqueeze is tr, or with squeeze tr_s: a run of one translated
// character becomes one.
func strTranslateSqueeze(mrb *MrbState, s, fromStr, toStr string, squeeze bool) (string, bool, error) {
	if !utf8.ValidString(s) || fromStr != "" && (!utf8.ValidString(fromStr) || !utf8.ValidString(toStr)) {
		return "", false, mrb.errorf(mrb.argumentError, "invalid byte sequence in UTF-8")
	}
	if fromStr == "" {
		return s, false, nil
	}
	negate := false
	if len(fromStr) > 1 && fromStr[0] == '^' {
		negate = true
		fromStr = fromStr[1:]
	}
	from, err := parseTrSeq(mrb, fromStr)
	if err != nil {
		return "", false, err
	}
	to, err := parseTrSeq(mrb, toStr)
	if err != nil {
		return "", false, err
	}

	var sb strings.Builder
	sb.Grow(len(s))
	changed := false
	if negate {
		var repl rune
		hasRepl := to.total > 0
		if hasRepl {
			repl = to.last()
		}
		lastTr := false
		for _, r := range s {
			if _, ok := from.indexOf(r); !ok {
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
		return sb.String(), changed, nil
	}

	var last rune
	lastTr := false
	for _, r := range s {
		if idx, ok := from.indexOf(r); ok {
			if to.total == 0 {
				changed = true
				continue
			}
			nr := to.runeAt(idx)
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
	return sb.String(), changed, nil
}

// strBytesplice is String#bytesplice(index, length, str [, str_index,
// str_length]) or (range, str [, str_range]): the bytes replaced in place.
// The offsets must be in range and, outside a binary String, on character
// boundaries, of self and of str. The result keeps self's encoding, or takes
// str's when self is ASCII only.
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
		if beg, length, err = rangeBegLen(a[0], len(self.str().bytes())); err != nil {
			return mrb.RaiseError(err)
		}
		if val, err = toStr(a[1]); err != nil {
			return mrb.RaiseError(err)
		}
		vlen = len(val.str().bytes())
		if n == 3 {
			if vbeg, vlen, err = rangeBegLen(a[2], len(val.str().bytes())); err != nil {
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
			vlen = len(val.str().bytes())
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
		size := len(s.bytes())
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
				if off < size && s.bytes()[off]&0xc0 == 0x80 {
					return 0, 0, mrb.errorf(mrb.indexError, "offset %d does not land on character boundary", off)
				}
			}
		}
		return beg, length, nil
	}
	rs, vs := mrb.str(self), mrb.str(val)
	if beg, length, err = check(rs, beg, length); err != nil {
		return mrb.RaiseError(err)
	}
	if vbeg, vlen, err = check(vs, vbeg, vlen); err != nil {
		return mrb.RaiseError(err)
	}
	if err := mrb.CheckFrozen(self); err != nil {
		return mrb.RaiseError(err)
	}
	if err := mrb.strTake(rs, vs); err != nil {
		return mrb.RaiseError(err)
	}
	rb, vb := mrb.strBytes(rs), mrb.strBytes(vs)
	out := make([]byte, 0, len(rb)-length+vlen)
	out = append(append(append(out, rb[:beg]...), vb[vbeg:vbeg+vlen]...), rb[beg+length:]...)
	mrb.strSetOwned(rs, out)
	return self
}

// strCmpOther is String#<=> with a non-String o (rb_str_cmp_m): o.to_str
// when that gives a String, otherwise -(o <=> self) when o answers one.
func (mrb *MrbState) strCmpOther(self, o Value) Value {
	toStr := mrb.Intern("to_str")
	if t, ok, err := mrb.CheckFuncall(o, toStr); ok || err != nil {
		if err != nil {
			return mrb.RaiseError(err)
		}
		if t.Type() == MrbTTString {
			return IntValue(int64(bytes.Compare(self.str().bytes(), t.str().bytes())))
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
	b := rs.bytes()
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
	b = stateMrbs[rs.val>>52].strMutableBytes(rs)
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

// lineEnd is the length of the line end ("\n" or "\r\n") s begins with, or 0.
func lineEnd(s string) int {
	if strings.HasPrefix(s, "\n") {
		return 1
	}
	if strings.HasPrefix(s, "\r\n") {
		return 2
	}
	return 0
}

// paragraphEnd finds the two line ends that end the first paragraph of s:
// where they begin and end, or -1.
func paragraphEnd(s string) (begin, end int) {
	for i := 0; i < len(s); i++ {
		if n := lineEnd(s[i:]); n > 0 {
			if m := lineEnd(s[i+n:]); m > 0 {
				return i, i + n + m
			}
		}
	}
	return -1, 0
}
