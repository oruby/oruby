// String methods mruby's core lacks or the port had left out: bytes,
// codepoints, clear, insert, chr, oct, chop!, reverse!, sum, dedup,
// append_as_bytes, tr_s, grapheme clusters and Unicode normalization.
// Port of: string.c of MRI 4.1 (rb_str_bytes, rb_str_insert, rb_str_oct,
// rb_str_sum, rb_str_append_as_bytes, rb_str_tr_s, rb_str_grapheme_clusters),
// lib/unicode_normalize/normalize.rb

package pure

import (
	"math/big"
	"strconv"
	"unicode/utf8"

	"github.com/oruby/oruby/gem/regexp/mrbre"
	"golang.org/x/text/unicode/norm"
)

func (mrb *MrbState) initStringExtra(sc *RClass) {
	// each byte as an Integer; with a block, yields them and returns self
	mrb.DefineMethodV(sc, "bytes", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		b := self.str().bytes()
		if blk.IsNil() {
			out := make([]Value, len(b))
			for i, c := range b {
				out[i] = IntValue(int64(c))
			}
			return mrb.aryValue(out)
		}
		for i := 0; i < len(self.str().bytes()); i++ {
			if _, err := mrb.Yield(blk, IntValue(int64(self.str().bytes()[i]))); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone()|ArgsBlock())

	codepoints := func(mrb *MrbState, self Value) ([]Value, bool) {
		b := self.str().bytes()
		if flags := self.str().flags; strWide(flags) {
			var out []Value
			for len(b) > 0 {
				r, n, st := encDecode(b, flags)
				if st != encOK {
					mrb.Raisef(mrb.argumentError, "invalid byte sequence in %s", strEncName(flags))
					return nil, false
				}
				out = append(out, IntValue(int64(r)))
				b = b[n:]
			}
			return out, true
		}
		if StrBinary(self) {
			out := make([]Value, len(b))
			for i, c := range b {
				out[i] = IntValue(int64(c))
			}
			return out, true
		}
		out := make([]Value, 0, len(b))
		for i := 0; i < len(b); {
			r, size := utf8.DecodeRune(b[i:])
			if r == utf8.RuneError && size <= 1 {
				mrb.Raise(mrb.argumentError, "invalid byte sequence in UTF-8")
				return nil, false
			}
			out = append(out, IntValue(int64(r)))
			i += size
		}
		return out, true
	}
	mrb.DefineMethodV(sc, "codepoints", func(mrb *MrbState, self Value) Value {
		cps, ok := codepoints(mrb, self)
		if !ok {
			return nilValue
		}
		blk := mrb.iterBlock()
		if blk.IsNil() {
			return mrb.aryValue(cps)
		}
		for _, cp := range cps {
			if _, err := mrb.Yield(blk, cp); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone()|ArgsBlock())
	mrb.DefineMethodV(sc, "each_codepoint", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each_codepoint")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		cps, ok := codepoints(mrb, self)
		if !ok {
			return nilValue
		}
		for _, cp := range cps {
			if _, err := mrb.Yield(blk, cp); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone()|ArgsBlock())

	mrb.DefineMethodV(sc, "clear", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		mrb.strClear(mrb.str(self))
		return self
	}, ArgsNone())

	// insert(index, other): before the character at index; a negative
	// index counts from the end, -1 appending
	mrb.DefineMethodV(sc, "insert", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		idxV, otherV := mrb.GetArgs2()
		if !idxV.IsInt() {
			return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Integer", mrb.typeNameForError(idxV))
		}
		other, err := mrb.convertType(otherV, MrbTTString, "String", "to_str")
		if err != nil {
			return mrb.RaiseError(err)
		}
		cs := mrb.strCharSpan(self)
		n := cs.n()
		orig := int(idxV.Int64())
		idx := orig
		if idx < 0 {
			idx += n + 1
		}
		if idx < 0 || idx > n {
			return mrb.Raisef(mrb.indexError, "index %d out of string", orig)
		}
		rs := mrb.str(self)
		if err := mrb.strTake(rs, other.str()); err != nil {
			return mrb.RaiseError(err)
		}
		at := cs.off(idx)
		rb := mrb.strBytes(rs)
		ob := mrb.strBytes(other.str())
		out := make([]byte, 0, len(rb)+len(ob))
		out = append(out, rb[:at]...)
		out = append(out, ob...)
		out = append(out, rb[at:]...)
		mrb.strSetOwned(rs, out)
		return self
	}, ArgsReq(2))

	mrb.DefineMethodV(sc, "chr", func(mrb *MrbState, self Value) Value {
		cs := mrb.strCharSpan(self)
		v := mrb.StrNewBytes(nil)
		if cs.n() > 0 {
			v = mrb.StrNewBytes(self.str().bytes()[:cs.off(1)])
		}
		v.basic().flags |= self.str().flags & strEncodingMask
		return v
	}, ArgsNone())

	// oct: base 8 unless a 0x, 0b, 0o or 0d prefix says otherwise
	mrb.DefineMethodV(sc, "oct", func(mrb *MrbState, self Value) Value {
		return mrb.strToInum(self.String(), -8)
	}, ArgsNone())

	mrb.DefineMethodV(sc, "chop!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		rs := mrb.str(self)
		b := mrb.strBytes(rs)
		if len(b) == 0 {
			return nilValue
		}
		cut := 1
		switch {
		case len(b) >= 2 && b[len(b)-2] == '\r' && b[len(b)-1] == '\n':
			cut = 2
		case !StrBinary(self):
			_, cut = utf8.DecodeLastRune(b)
		}
		mrb.strEnsureUnshared(rs)
		if rs.bufIdx == 0 {
			rs.slen = uint32(len(b) - cut)
		} else {
			mrb.strBufs[rs.bufIdx] = mrb.strBufs[rs.bufIdx][:len(b)-cut]
			rs.slen = uint32(len(b) - cut)
		}
		return self
	}, ArgsNone())

	mrb.DefineMethodV(sc, "reverse!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		cs := mrb.strCharSpan(self)
		rs := mrb.str(self)
		b := mrb.strBytes(rs)
		out := make([]byte, 0, len(b))
		for i := cs.n() - 1; i >= 0; i-- {
			out = append(out, b[cs.off(i):cs.off(i+1)]...)
		}
		mrb.strSetOwned(rs, out)
		return self
	}, ArgsNone())

	// sum(bits = 16): the bytes' sum modulo 2**bits (no modulo for bits <= 0)
	mrb.DefineMethodV(sc, "sum", func(mrb *MrbState, self Value) Value {
		bits := int64(16)
		if args := mrb.GetArgs(); len(args) > 0 {
			if !args[0].IsInt() {
				return mrb.Raisef(mrb.typeError, "no implicit conversion of %s into Integer", mrb.typeNameForError(args[0]))
			}
			bits = args[0].Int64()
		}
		var sum uint64
		for _, c := range self.str().bytes() {
			sum += uint64(c)
		}
		if bits > 0 && bits < 64 {
			sum &= 1<<uint(bits) - 1
		}
		return IntValue(int64(sum))
	}, ArgsOpt(1))

	mrb.DefineMethodV(sc, "dedup", func(mrb *MrbState, self Value) Value {
		v, err := mrb.Funcall(self, "-@")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsNone())

	// append_as_bytes(*objs): Strings' bytes and Integers' low byte, the
	// encoding unchanged
	mrb.DefineMethodV(sc, "append_as_bytes", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		args := mrb.GetArgs()
		var add []byte
		for _, a := range args {
			switch {
			case a.Type() == MrbTTString:
				add = append(add, mrb.strBytes(a.str())...)
			case a.IsInt():
				add = append(add, byte(a.Int64()))
			default:
				return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected String or Integer)", mrb.typeNameForError(a))
			}
		}
		mrb.strAppendBytes(mrb.str(self), add)
		return self
	}, ArgsRest())

	trS := func(mrb *MrbState, self Value, bang bool) Value {
		if bang {
			if err := mrb.CheckFrozen(self); err != nil {
				return mrb.RaiseError(err)
			}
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
		out, changed, err := strTranslateSqueeze(mrb, self.String(), fromS.String(), toS.String(), true)
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !bang {
			return mrb.StrNew(out)
		}
		if !changed {
			return nilValue
		}
		mrb.strSetOwned(mrb.str(self), []byte(out))
		return self
	}
	mrb.DefineMethodV(sc, "tr_s", func(mrb *MrbState, self Value) Value { return trS(mrb, self, false) }, ArgsReq(2))
	mrb.DefineMethodV(sc, "tr_s!", func(mrb *MrbState, self Value) Value { return trS(mrb, self, true) }, ArgsReq(2))

	mrb.DefineMethodV(sc, "grapheme_clusters", func(mrb *MrbState, self Value) Value {
		cl := graphemeClusters(self)
		out := make([]Value, len(cl))
		for i, c := range cl {
			out[i] = mrb.StrNewBytes(c)
			out[i].basic().flags |= self.str().flags & strEncodingMask
		}
		blk := mrb.iterBlock()
		if blk.IsNil() {
			return mrb.aryValue(out)
		}
		for _, c := range out {
			if _, err := mrb.Yield(blk, c); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone()|ArgsBlock())
	mrb.DefineMethodV(sc, "each_grapheme_cluster", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.IsNil() {
			v, err := mrb.Funcall(self, "to_enum", SymbolValue(mrb.Intern("each_grapheme_cluster")))
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		for _, c := range graphemeClusters(self) {
			v := mrb.StrNewBytes(c)
			v.basic().flags |= self.str().flags & strEncodingMask
			if _, err := mrb.Yield(blk, v); err != nil {
				return mrb.RaiseError(err)
			}
		}
		return self
	}, ArgsNone()|ArgsBlock())

	normForm := func(mrb *MrbState, self Value) (norm.Form, bool) {
		if StrBinary(self) || self.str().flags&strJapaneseMask != 0 {
			enc, _ := mrb.Funcall(self, "encoding")
			mrb.Raisef(mrb.ClassGetUnder(mrb.EncodingClass(), "CompatibilityError"),
				"Unicode Normalization not appropriate for %s", mrb.String(enc))
			return 0, false
		}
		form := "nfc"
		if args := mrb.GetArgs(); len(args) > 0 {
			if !args[0].IsSym() {
				desc, _ := mrb.Inspect(args[0])
				mrb.Raise(mrb.argumentError, "Invalid normalization form "+desc+".")
				return 0, false
			}
			form = mrb.Name(args[0].Sym())
		}
		switch form {
		case "nfc":
			return norm.NFC, true
		case "nfd":
			return norm.NFD, true
		case "nfkc":
			return norm.NFKC, true
		case "nfkd":
			return norm.NFKD, true
		}
		mrb.Raise(mrb.argumentError, "Invalid normalization form "+form+".")
		return 0, false
	}
	mrb.DefineMethodV(sc, "unicode_normalize", func(mrb *MrbState, self Value) Value {
		f, ok := normForm(mrb, self)
		if !ok {
			return nilValue
		}
		return mrb.StrNewBytes(f.Bytes(self.str().bytes()))
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "unicode_normalize!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		f, ok := normForm(mrb, self)
		if !ok {
			return nilValue
		}
		rs := mrb.str(self)
		mrb.strSetOwned(rs, f.Bytes(mrb.strBytes(rs)))
		return self
	}, ArgsOpt(1))
	mrb.DefineMethodV(sc, "unicode_normalized?", func(mrb *MrbState, self Value) Value {
		f, ok := normForm(mrb, self)
		if !ok {
			return nilValue
		}
		return BoolValue(f.IsNormal(self.str().bytes()))
	}, ArgsOpt(1))
}

// graphemeClusters splits s into extended grapheme clusters. A binary string
// is one per byte.
func graphemeClusters(s Value) [][]byte {
	b := s.str().bytes()
	var out [][]byte
	for len(b) > 0 {
		n := 1
		if !StrBinary(s) {
			n = mrbre.GraphemeLen(b)
		}
		out = append(out, b[:n:n])
		b = b[n:]
	}
	return out
}

// strToInum parses an Integer as String#to_i(base) does, without raising on
// junk: leading whitespace, a sign, the base's prefix (0x, 0b, 0o, 0d; with
// base <= 0 the prefix picks the base, -base or 10 without one, a lone
// leading 0 meaning 8), then digits with single underscores between them.
// Port of: bignum.c (rb_int_parse_cstr with badcheck false)
func (mrb *MrbState) strToInum(s string, base int) Value {
	i := 0
	for i < len(s) && (s[i] == ' ' || (s[i] >= '\t' && s[i] <= '\r')) {
		i++
	}
	neg := false
	if i < len(s) && (s[i] == '-' || s[i] == '+') {
		neg = s[i] == '-'
		i++
	}
	prefix := func(c byte) bool {
		if i+1 < len(s) && s[i] == '0' && s[i+1]|0x20 == c {
			i += 2
			return true
		}
		return false
	}
	switch {
	case base <= 0:
		def := -base
		if def == 0 {
			def = 10
		}
		switch {
		case prefix('x'):
			base = 16
		case prefix('b'):
			base = 2
		case prefix('o'):
			base = 8
		case prefix('d'):
			base = 10
		case i+1 < len(s) && s[i] == '0':
			base = 8
		default:
			base = def
		}
	case base == 16:
		prefix('x')
	case base == 2:
		prefix('b')
	case base == 8:
		prefix('o')
	case base == 10:
		prefix('d')
	}
	digit := func(c byte) int {
		switch {
		case c >= '0' && c <= '9':
			return int(c - '0')
		case c|0x20 >= 'a' && c|0x20 <= 'z':
			return int(c|0x20-'a') + 10
		}
		return 99
	}
	var n int64
	var z *big.Int
	var bigDigits []byte
	underscore := true // a leading underscore ends the number
	for ; i < len(s); i++ {
		c := s[i]
		if c == '_' {
			if underscore {
				break
			}
			underscore = true
			continue
		}
		d := digit(c)
		if d >= base {
			break
		}
		underscore = false
		if bigDigits != nil {
			bigDigits = append(bigDigits, c)
			continue
		}
		if n <= (fixnumMax-int64(d))/int64(base) {
			n = n*int64(base) + int64(d)
			continue
		}
		// Switch to divide-and-conquer parsing once int64 would overflow.
		bigDigits = append(strconv.AppendInt(make([]byte, 0, len(s)-i+24), n, base), c)
	}
	if bigDigits != nil {
		var ok bool
		z, ok = parseBigIntString(string(bigDigits), base)
		if !ok {
			return IntValue(0)
		}
	}
	if z == nil {
		if neg {
			n = -n
		}
		return IntValue(n)
	}
	if neg {
		z.Neg(z)
	}
	return mrb.bigValue(z)
}
