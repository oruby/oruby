// Which Strings can be compared and joined, by their encodings.
// Port of: encoding.c (enc_compatible_latter), string.c (rb_str_comparable,
// rb_str_hash) of MRI 4.1.

package pure

import (
	"bytes"
	"fmt"
	"reflect"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// strOdd reports whether s is one whose bytes alone do not tell which String
// it is: an encoding other than UTF-8, and not ASCII only.
func strOdd(s *RString) bool {
	return s.flags&strEncodingMask != 0 && !strPlain7(s)
}

// strPlain7Bytes reports whether b has only ASCII characters in an encoding
// that writes them as ASCII (or is empty).
func strPlain7Bytes(flags uint32, b []byte) bool {
	return len(b) == 0 || !strWide(flags) && bytesASCII(b)
}

// strPlain7 reports whether s has only ASCII characters in an encoding that
// writes them as ASCII (or is empty).
func strPlain7(s *RString) bool {
	return s.slen == 0 || !strWide(s.flags) && strASCII(s)
}

// strView is s's bytes as a Go string without a copy: only for code that
// neither keeps it nor runs Ruby code.
func strView(s *RString) string {
	b := s.bytes()
	return unsafe.String(unsafe.SliceData(b), len(b))
}

// strASCII reports whether all of s's bytes are ASCII. The answer is kept in
// s's coderange flags, which every write takes off, so that indexing a long
// String does not read all of it each time.
func strASCII(s *RString) bool {
	switch s.flags & strFlagCRMask {
	case strCRASCII:
		return true
	case strCRBroken:
		return false
	case strCRValid:
		if s.flags&strEncodingMask == 0 {
			return false
		}
		// StrCoderange does not look for ASCII in other encodings
	}
	b := s.bytes()
	if bytesASCII(b) {
		s.flags = s.flags&^strFlagCRMask | strCRASCII
		return true
	}
	if len(b) >= strSpanMin && s.flags&strEncodingMask == 0 {
		if utf8.Valid(b) {
			s.flags |= strCRValid
		} else {
			s.flags |= strCRBroken
		}
	}
	return false
}

// strEqual is String#== of two Strings: the same bytes, and encodings in
// which they mean the same (rb_str_comparable).
func strEqual(x, y *RString) bool {
	return x.slen == y.slen && string(x.bytes()) == string(y.bytes()) &&
		((x.flags^y.flags)&strEncodingMask == 0 || strPlain7(x) && strPlain7(y))
}

// strCompare is String#<=> of two Strings: by bytes, then by encoding
// (rb_str_cmp).
func strCompare(x, y *RString) int {
	c := bytes.Compare(x.bytes(), y.bytes())
	if c != 0 || strEqual(x, y) {
		return c
	}
	if strEncOrder(x.flags) > strEncOrder(y.flags) {
		return 1
	}
	return -1
}

// strEncOrder orders encodings as MRI's indexes do for the first three.
func strEncOrder(flags uint32) uint32 {
	switch e := flags & strEncodingMask; e {
	case strFlagBinary:
		return 0
	case 0:
		return 1
	default:
		return e
	}
}

// strCompatBytes is the encoding of a String made of (xf, xb) and (yf, yb),
// x's first; ok is false when there is none (rb_enc_compatible).
func strCompatBytes(xf uint32, xb []byte, yf uint32, yb []byte) (enc uint32, ok bool) {
	xe, ye := xf&strEncodingMask, yf&strEncodingMask
	switch {
	case xe == ye, len(yb) == 0:
		return xe, true
	case len(xb) == 0:
		if !strWide(xe) && strPlain7Bytes(yf, yb) {
			return xe, true
		}
		return ye, true
	case strPlain7Bytes(yf, yb) && !strWide(xe):
		return xe, true
	case strPlain7Bytes(xf, xb) && !strWide(ye):
		return ye, true
	}
	return 0, false
}

// strCompat is the encoding of a String made of x's and y's characters, x's
// first; ok is false when there is none (rb_enc_compatible).
func strCompat(x, y *RString) (enc uint32, ok bool) {
	return strCompatBytes(x.flags, x.bytes(), y.flags, y.bytes())
}

// strEncLabel is the encoding's name as MRI's messages write it.
func strEncLabel(flags uint32) string {
	if flags&strEncodingMask == strFlagBinary {
		return "BINARY (ASCII-8BIT)"
	}
	return strEncName(flags)
}

func (mrb *MrbState) strCompatErrFlags(xf, yf uint32) error {
	return mrb.errorf(mrb.ClassGetUnder(mrb.EncodingClass(), "CompatibilityError"),
		"incompatible character encodings: %s and %s", strEncLabel(xf), strEncLabel(yf))
}

func (mrb *MrbState) strCompatErr(x, y *RString) error {
	return mrb.strCompatErrFlags(x.flags, y.flags)
}

// strCheck is strCompat, raising Encoding::CompatibilityError (rb_enc_check).
func (mrb *MrbState) strCheck(x, y *RString) (uint32, error) {
	enc, ok := strCompat(x, y)
	if !ok {
		return 0, mrb.strCompatErr(x, y)
	}
	return enc, nil
}

// strTakeBytes gives dst the encoding it has once (flags, b) are put in it,
// or raises.
func (mrb *MrbState) strTakeBytes(dst *RString, flags uint32, b []byte) error {
	if (dst.flags^flags)&strEncodingMask == 0 {
		return nil
	}
	enc, ok := strCompatBytes(dst.flags, mrb.strBytes(dst), flags, b)
	if !ok {
		return mrb.strCompatErrFlags(dst.flags, flags)
	}
	dst.flags = dst.flags&^(strEncodingMask|strFlagCRMask) | enc
	return nil
}

// strTake gives dst the encoding it has once src's bytes are put in it, or
// raises. Most Strings are of one encoding: only others come here.
func (mrb *MrbState) strTake(dst, src *RString) error {
	if (dst.flags^src.flags)&strEncodingMask == 0 {
		return nil
	}
	enc, err := mrb.strCheck(dst, src)
	if err == nil {
		dst.flags = dst.flags&^(strEncodingMask|strFlagCRMask) | enc
	}
	return err
}

// strDerive makes a String of bytes taken from self, in self's encoding.
// Long subslices of self share storage copy-on-write with strFlagShared.
func (mrb *MrbState) strDerive(self Value, b []byte) Value {
	if len(b) >= 256 && self.Type() == MrbTTString {
		rs := mrb.str(self)
		rb := mrb.strBytes(rs)
		if len(rb) > 0 {
			base := uintptr(unsafe.Pointer(unsafe.SliceData(rb)))
			ptr := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
			end := base + uintptr(len(rb))
			if ptr >= base && ptr < end && uintptr(len(b)) <= end-ptr {
				v := mrb.strValue(b[:len(b):len(b)])
				v.str().flags |= strFlagShared | strDerivedFlags(rs)
				rs.flags |= strFlagShared
				return v
			}
		}
	}
	v := mrb.StrNewBytes(b)
	v.str().flags |= self.str().flags & strEncodingMask
	return v
}

func (mrb *MrbState) intToSOK() bool {
	if mrb.integerClass.serial != mrb.intToSSerial {
		m, _ := mrb.FindMethod(mrb.integerClass, mrb.sym.toS)
		mrb.intToSBuiltin = m.special == methodIntToS
		mrb.intToSSerial = mrb.integerClass.serial
	}
	return mrb.intToSBuiltin
}

// strCatValue is a step of an interpolation (OP_STRCAT): dst << v.to_s.
func (mrb *MrbState) strCatValue(dst *RString, v Value) error {
	if v.Type() == MrbTTString {
		s := mrb.str(v)
		if err := mrb.strTake(dst, s); err != nil {
			return err
		}
		mrb.strAppendBytes(dst, mrb.strBytes(s))
		return nil
	}
	if v.IsInt() && !strWide(dst.flags) && mrb.intToSOK() &&
		(!mrb.hasRefinements || len(mrb.c.CI().refinementScope()) == 0) {
		mrb.strAppendInt(dst, v.Int())
		return nil
	}
	s, enc, err := mrb.objAsStringEnc(v)
	if err != nil {
		return err
	}
	if (dst.flags^enc)&strEncodingMask != 0 {
		if err := mrb.strTakeBytes(dst, enc, s); err != nil {
			return err
		}
	}
	mrb.strAppendBytes(dst, s)
	return nil
}

// The String methods below know UTF-8 only. For another encoding they run on
// a UTF-8 String with the same characters, and the result is written back in
// the encoding. A byte that is no character of it travels as strByteRune+b,
// which has no case and is no space.
const strByteRune = 0x10FF00

var strEncodedMethods = []string{
	"upcase", "downcase", "capitalize", "swapcase", "ljust", "rjust", "center",
	"delete", "squeeze", "tr", "tr_s", "count",
}

func (mrb *MrbState) initStringEncoded(sc *RClass) {
	for _, name := range strEncodedMethods {
		mrb.wrapEncoded(sc, name, false)
		mrb.wrapEncoded(sc, name+"!", true)
	}
}

func (mrb *MrbState) wrapEncoded(sc *RClass, name string, bang bool) {
	mid := mrb.Intern(name)
	m, ok := sc.mt.get(mid)
	if !ok || m.Func == nil {
		return
	}
	plain := m.Func
	m.Func = func(mrb *MrbState, self Value) Value {
		if self.str().flags&strEncodingMask == 0 {
			odd := false
			for _, a := range mrb.GetArgs() {
				odd = odd || a.Type() == MrbTTString && a.str().flags&strEncodingMask != 0
			}
			if !odd {
				return plain(mrb, self)
			}
		}
		return mrb.strEncodedCall(self, name, bang)
	}
	mrb.DefineMethodRaw(sc, mid, m)
}

func (mrb *MrbState) strEncodedCall(self Value, name string, bang bool) Value {
	if bang {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
	}
	rs := self.str()
	enc := rs.flags & strEncodingMask
	args := append([]Value(nil), mrb.GetArgs()...)
	keepEnc := name == "squeeze" || name == "delete"
	for i, a := range args {
		if a.Type() != MrbTTString {
			continue
		}
		e, err := mrb.strCheck(rs, a.str())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !keepEnc {
			enc = e
		}
		args[i] = mrb.StrNewBytes(strToRunes(a.str()))
	}
	tmp := mrb.StrNewBytes(strToRunes(rs))
	r, err := mrb.Funcall(tmp, name, args...)
	if err != nil {
		return mrb.RaiseError(err)
	}
	if bang {
		if r.IsNil() {
			return r
		}
		rs.flags = rs.flags&^(strEncodingMask|strFlagShared|strFlagCRMask) | enc
		mrb.strSetOwned(rs, strFromRunes(mrb.strBytes(tmp.str()), enc))
		return self
	}
	if r.Type() != MrbTTString {
		return r
	}
	v := mrb.strValue(strFromRunes(mrb.strBytes(r.str()), enc))
	v.str().flags |= enc
	return v
}

// strToRunes is s's characters in UTF-8.
func strToRunes(s *RString) []byte {
	sb := s.bytes()
	if s.flags&strEncodingMask == 0 || !strWide(s.flags) && strASCII(s) {
		return cloneBytes(sb)
	}
	out := make([]byte, 0, len(sb)+len(sb)/2)
	for b := sb; len(b) > 0; {
		r, n, st := encDecode(b, s.flags)
		if st != encOK {
			for _, c := range b[:n] {
				out = utf8.AppendRune(out, strByteRune+rune(c))
			}
		} else {
			out = utf8.AppendRune(out, r)
		}
		b = b[n:]
	}
	return out
}

// strFromRunes undoes strToRunes for encoding enc.
func strFromRunes(b []byte, enc uint32) []byte {
	if enc == 0 {
		return cloneBytes(b)
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		r, n := utf8.DecodeRune(b[i:])
		i += n
		if r >= strByteRune && r <= strByteRune+0xff {
			out = append(out, byte(r-strByteRune))
			continue
		}
		if o, ok := encAppend(out, r, enc); ok {
			out = o
		} else if lo := unicode.ToLower(r); lo != r {
			// a case mapping that leaves the encoding (the Latin-1 y with
			// diaeresis): the character stays as it was
			out, _ = encAppend(out, lo, enc)
		} else {
			out = append(out, '?')
		}
	}
	return out
}

// encInspect is String#inspect of a String that is not UTF-8.
func encInspect(s *RString) string {
	sb := s.bytes()
	if !strWide(s.flags) && strASCII(s) {
		return quoteRubyString(sb, false, !strWide(s.flags))
	}
	const hex = "0123456789ABCDEF"
	out := []byte{'"'}
	raw := func(c byte) { out = append(out, '\\', 'x', hex[c>>4], hex[c&15]) }
	for b := sb; len(b) > 0; {
		r, n, st := encDecode(b, s.flags)
		switch {
		case st != encOK && strWide(s.flags):
			for _, c := range b[:n] {
				raw(c)
			}
		case st == encOK && r < 0x80:
			if r == '#' && len(b) > n {
				if r2, _, st := encDecode(b[n:], s.flags); st == encOK && (r2 == '{' || r2 == '$' || r2 == '@') {
					out = append(out, '\\')
				}
			}
			q := StrInspect([]byte{byte(r)})
			out = append(out, q[1:len(q)-1]...)
		case strWide(s.flags):
			if r > 0xffff {
				out = append(out, fmt.Sprintf(`\u{%X}`, r)...)
			} else {
				out = append(out, fmt.Sprintf(`\u%04X`, r)...)
			}
		case n == 1:
			raw(b[0])
		default:
			out = append(out, `\x{`...)
			for _, c := range b[:n] {
				out = append(out, hex[c>>4], hex[c&15])
			}
			out = append(out, '}')
		}
		b = b[n:]
	}
	return string(append(out, '"'))
}

// strJoinTake adds s to a join whose encoding so far is acc's: acc keeps
// only what the next step needs, one character that is not ASCII.
func (mrb *MrbState) strJoinTakeBytes(enc *uint32, sample *[]byte, flags uint32, b []byte) error {
	if (*enc^flags)&strEncodingMask != 0 {
		e, ok := strCompatBytes(*enc, *sample, flags, b)
		if !ok {
			return mrb.strCompatErrFlags(*enc, flags)
		}
		*enc = e
	}
	if len(*sample) == 0 || bytesASCII(*sample) && !strPlain7Bytes(flags, b) {
		*sample = b
	}
	return nil
}

// DefineStringIOWrite defines StringIO#__write, what stringio.rb's writers
// call, by MRI's rules (strio_write): what is written goes into the String's
// encoding, or is an Encoding::CompatibilityError; a String that is binary,
// or one binary bytes are written to, takes the bytes as they are.
func (mrb *MrbState) DefineStringIOWrite() {
	symString, symPos, symAppend := mrb.Intern("@string"), mrb.Intern("@pos"), mrb.Intern("@append")
	mrb.DefineMethodV(mrb.ClassGet("StringIO"), "__write", func(mrb *MrbState, self Value) Value {
		text, from, err := mrb.objAsStringEnc(mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		from &= strEncodingMask
		sv := mrb.IVGet(self, symString)
		if sv.Type() != MrbTTString {
			return IntValue(int64(len(text))) // the null device
		}
		if err := mrb.CheckFrozen(sv); err != nil {
			return mrb.RaiseError(err)
		}
		dst := mrb.str(sv)
		enc := dst.flags & strEncodingMask
		add := text
		if from == strFlagBinary && strWide(enc) && strPlain7Bytes(from, add) {
			from = 0 // ASCII, which a wide encoding writes in another way
		}
		if len(add) == 0 {
			return IntValue(0)
		}
		if from != enc && from != strFlagBinary && enc != strFlagBinary && (!strPlain7Bytes(from, add) || strWide(enc)) {
			if enc == strFlagUSASCII && !strWide(from) {
				dst.flags = dst.flags&^(strEncodingMask|strFlagCRMask) | from
			} else {
				b, ok := mrb.strTranscode(add, transcoding{src: from, dst: enc})
				if !ok {
					mrb.exc = nil
					return mrb.RaiseError(mrb.strCompatErrFlags(enc, from))
				}
				add = b
			}
		}
		pos := int(dst.slen)
		if !mrb.IVGet(self, symAppend).Truthy() {
			pos = int(mrb.IVGet(self, symPos).Int())
		}
		mrb.strWriteAt(dst, pos, add)
		_ = mrb.IVSet(self, symPos, IntValue(int64(pos+len(add))))
		return IntValue(int64(len(add)))
	}, ArgsReq(1))
}

// utf8CharLen returns the byte length of the UTF-8 character starting at pos,
// matching stringio.rb's __utf8_len (invalid/truncated bytes count as 1).
func utf8CharLen(b []byte, pos int) int {
	c := b[pos]
	if c < 0x80 {
		return 1
	}
	if c < 0xc2 || c > 0xf4 {
		return 1
	}
	size := len(b)
	if c < 0xe0 {
		if pos+2 <= size && (b[pos+1]&0xc0) == 0x80 {
			return 2
		}
		return 1
	}
	n := 4
	if c < 0xf0 {
		n = 3
	}
	if pos+n > size {
		return 1
	}
	b1 := b[pos+1]
	lo := byte(0x80)
	hi := byte(0xbf)
	switch c {
	case 0xe0:
		lo = 0xa0
	case 0xf0:
		lo = 0x90
	case 0xed:
		hi = 0x9f
	case 0xf4:
		hi = 0x8f
	}
	if b1 < lo || b1 > hi {
		return 1
	}
	if (b[pos+2]&0xc0) != 0x80 || (n == 4 && (b[pos+3]&0xc0) != 0x80) {
		return 1
	}
	return n
}

// DefineStringIOHelpers defines StringIO's fast-path line and ungetc helpers
// on the pure runtime.
func (mrb *MrbState) DefineStringIOHelpers() {
	cSIO := mrb.ClassGet("StringIO")
	symReadable := mrb.Intern("@readable")
	symString := mrb.Intern("@string")
	symPos := mrb.Intern("@pos")
	symLineno := mrb.Intern("@lineno")
	symEncoding := mrb.Intern("@encoding")

	mrb.DefineMethodV(cSIO, "__next_line", func(mrb *MrbState, self Value) Value {
		if !mrb.IVGet(self, symReadable).Truthy() || !mrb.IVGet(self, symEncoding).IsNil() {
			return falseValue
		}
		sv := mrb.IVGet(self, symString)
		if sv.Type() != MrbTTString {
			return falseValue
		}
		s := mrb.str(sv)
		enc := s.flags & strEncodingMask
		if strWide(enc) {
			return falseValue
		}
		pos := int(mrb.IVGet(self, symPos).Int())
		b := mrb.strBytes(s)
		size := len(b)
		if pos < 0 || pos >= size {
			return nilValue
		}
		args := mrb.GetArgs()
		chomp := args[0].Truthy()
		limVal := args[1]
		var stop, lineLen int
		if limVal.IsNil() {
			idx := bytes.IndexByte(b[pos:], '\n')
			if idx >= 0 {
				stop = pos + idx + 1
				if chomp {
					if idx > 0 && b[pos+idx-1] == '\r' {
						lineLen = idx - 1
					} else {
						lineLen = idx
					}
				} else {
					lineLen = idx + 1
				}
			} else {
				stop = size
				lineLen = stop - pos
			}
		} else if limVal.IsInt() && limVal.Int() > 0 {
			lim := int(limVal.Int())
			end := pos + lim
			if end > size {
				end = size
			}
			idx := bytes.IndexByte(b[pos:end], '\n')
			if idx >= 0 {
				stop = pos + idx + 1
				if chomp {
					if idx > 0 && b[pos+idx-1] == '\r' {
						lineLen = idx - 1
					} else {
						lineLen = idx
					}
				} else {
					lineLen = idx + 1
				}
			} else if end >= size {
				stop = size
				lineLen = stop - pos
			} else if enc == strFlagBinary || enc == strFlagUSASCII {
				stop = end
				lineLen = stop - pos
			} else if enc == 0 {
				cur := pos
				for cur < end {
					cur += utf8CharLen(b, cur)
				}
				if cur > size {
					cur = size
				}
				stop = cur
				lineLen = stop - pos
			} else {
				return falseValue
			}
		} else {
			return falseValue
		}
		line, _ := mrb.StrByteSubseq(sv, pos, lineLen)
		_ = mrb.IVSet(self, symPos, IntValue(int64(stop)))
		lineno := mrb.IVGet(self, symLineno).Int()
		_ = mrb.IVSet(self, symLineno, IntValue(lineno+1))
		return line
	}, ArgsReq(2))

	mrb.DefineMethodV(cSIO, "__read_all_lines", func(mrb *MrbState, self Value) Value {
		if !mrb.IVGet(self, symReadable).Truthy() || !mrb.IVGet(self, symEncoding).IsNil() {
			return falseValue
		}
		sv := mrb.IVGet(self, symString)
		if sv.Type() != MrbTTString {
			return falseValue
		}
		s := mrb.str(sv)
		if strWide(s.flags & strEncodingMask) {
			return falseValue
		}
		pos := int(mrb.IVGet(self, symPos).Int())
		b := mrb.strBytes(s)
		size := len(b)
		if pos < 0 {
			return falseValue
		}
		chomp := mrb.GetArgsFirst().Truthy()
		var lines []Value
		var n int64
		for pos < size {
			idx := bytes.IndexByte(b[pos:], '\n')
			var stop, lineLen int
			if idx >= 0 {
				stop = pos + idx + 1
				if chomp {
					if idx > 0 && b[pos+idx-1] == '\r' {
						lineLen = idx - 1
					} else {
						lineLen = idx
					}
				} else {
					lineLen = idx + 1
				}
			} else {
				stop = size
				lineLen = stop - pos
			}
			line, _ := mrb.StrByteSubseq(sv, pos, lineLen)
			lines = append(lines, line)
			pos = stop
			n++
		}
		_ = mrb.IVSet(self, symPos, IntValue(int64(pos)))
		if n > 0 {
			lineno := mrb.IVGet(self, symLineno).Int()
			_ = mrb.IVSet(self, symLineno, IntValue(lineno+n))
		}
		return mrb.AryNewFrom(lines)
	}, ArgsReq(1))

	symUngetcSlow := mrb.Intern("__ungetc_slow")
	mrb.DefineMethodV(cSIO, "ungetc", func(mrb *MrbState, self Value) Value {
		cv := mrb.GetArgsFirst()
		if mrb.IVGet(self, symReadable).Truthy() && mrb.IVGet(self, symEncoding).IsNil() && cv.Type() == MrbTTString {
			sv := mrb.IVGet(self, symString)
			if sv.Type() == MrbTTString && !ObjFrozen(sv) {
				src := mrb.str(cv)
				add := mrb.strBytes(src)
				if len(add) == 0 {
					return nilValue
				}
				dst := mrb.str(sv)
				pos := int(mrb.IVGet(self, symPos).Int())
				if len(add) <= pos && pos <= int(dst.slen) {
					srcEnc := src.flags & strEncodingMask
					dstEnc := dst.flags & strEncodingMask
					if srcEnc == dstEnc || dstEnc == strFlagBinary || (strPlain7(src) && !strWide(dstEnc)) {
						mrb.strEnsureUnshared(dst)
						db := mrb.strBytes(dst)
						if &add[0] == &db[0] {
							add = append([]byte(nil), add...)
						}
						newPos := pos - len(add)
						copy(db[newPos:pos], add)
						dst.flags &^= strFlagCRMask
						if dstEnc == strFlagUSASCII && !strPlain7(src) && !strWide(srcEnc) {
							dst.flags = dst.flags&^strEncodingMask | srcEnc
						}
						_ = mrb.IVSet(self, symPos, IntValue(int64(newPos)))
						return nilValue
					}
				}
			}
		}
		v, err := mrb.FuncallArgv(self, symUngetcSlow, []Value{cv}, nil)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}, ArgsReq(1))

	symWritable := mrb.Intern("@writable")
	symReadableMode := mrb.Intern("@readable_mode")
	symWritableMode := mrb.Intern("@writable_mode")
	symAppend := mrb.Intern("@append")
	symRS := mrb.Intern("$/")
	symORS := mrb.Intern("$\\")
	symLastLine := mrb.Intern("$_")
	var icReadable, icWritable, icString, icPos, icLineno, icEncoding, icAppend ivCache
	_ = icReadable
	_ = icWritable
	_ = icString
	_ = icPos
	_ = icLineno
	_ = icEncoding
	_ = icAppend

	// Save original Ruby methods for fallback on rare/edge cases.
	origMethod := func(name string) (Method, MrbSym) {
		sym := mrb.Intern(name)
		m, _ := cSIO.mt.get(sym)
		if m.Proc != nil {
			mrb.GCRegister(m.Proc.Value())
		}
		return m, sym
	}
	fallback := func(mrb *MrbState, self Value, m Method, sym MrbSym, args []Value, blk *RProc) Value {
		v, err := mrb.callFoundMethod(self, sym, m, cSIO, args, blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}
	fallbackKw := func(mrb *MrbState, self Value, m Method, sym MrbSym, args []Value, kw Value, blk *RProc) Value {
		v, err := mrb.callFoundMethodKw(self, sym, m, cSIO, args, kw, blk)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return v
	}

	origInit, symMInit := origMethod("initialize")
	mrb.DefineMethodV(cSIO, "initialize", func(mrb *MrbState, self Value) Value {
		args := mrb.positionalArgs()
		kw := mrb.KeywordArgsValue()
		blk := mrb.iterBlock()
		if !kw.IsHash() && blk.IsNil() && len(args) <= 2 && self.Type() == MrbTTObject {
			var sv Value
			ok := true
			if len(args) == 0 || args[0].IsNil() {
				sv = mrb.StrNew("")
				sv.str().flags |= mrb.defaultExtFlags
			} else if args[0].Type() == MrbTTString {
				sv = args[0]
			} else {
				ok = false
			}
			if ok {
				readable, writable, append, trunc := true, !ObjFrozen(sv), false, false
				if len(args) == 2 && !args[1].IsNil() {
					if args[1].Type() != MrbTTString {
						ok = false
					} else {
						switch string(mrb.strBytes(args[1].str())) {
						case "r":
							readable, writable = true, false
						case "r+":
							readable, writable = true, true
						case "w":
							readable, writable, trunc = false, true, true
						case "w+":
							readable, writable, trunc = true, true, true
						case "a":
							readable, writable, append = false, true, true
						case "a+":
							readable, writable, append = true, true, true
						default:
							ok = false
						}
					}
				}
				if ok && (!writable || !ObjFrozen(sv)) {
					if trunc {
						mrb.strClear(mrb.str(sv))
					}
					_ = mrb.IVSet(self, symString, sv)
					_ = mrb.IVSet(self, symPos, IntValue(0))
					_ = mrb.IVSet(self, symLineno, IntValue(0))
					_ = mrb.IVSet(self, symReadable, BoolValue(readable))
					_ = mrb.IVSet(self, symReadableMode, BoolValue(readable))
					_ = mrb.IVSet(self, symWritable, BoolValue(writable))
					_ = mrb.IVSet(self, symWritableMode, BoolValue(writable))
					_ = mrb.IVSet(self, symAppend, BoolValue(append))
					_ = mrb.IVSet(self, symEncoding, nilValue)
					return self
				}
			}
		}
		var bp *RProc
		if blk.Type() == MrbTTProc {
			bp = blk.proc()
		}
		return fallbackKw(mrb, self, origInit, symMInit, args, kw, bp)
	}, ArgsOpt(2)|ArgsKey(1, false))

	origWrite, symMWrite := origMethod("write")
	cSIOID := uint32(cSIO.val >> 8)
	var writeFn MrbFuncV
	var writeCheckSerial uint32
	var writeCheckOK bool
	var sioWritePtr uintptr
	sioWriteBuiltin := func(self Value) bool {
		if self.basic().classID != cSIOID {
			return false
		}
		if cSIO.serial != writeCheckSerial {
			m, owner := mrb.FindMethod(cSIO, symMWrite)
			writeCheckOK = owner == cSIO && m.Proc == nil && m.Func != nil && reflect.ValueOf(m.Func).Pointer() == sioWritePtr
			writeCheckSerial = cSIO.serial
		}
		return writeCheckOK
	}

	origPuts, symMPuts := origMethod("puts")
	mrb.DefineMethodV(cSIO, "puts", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) <= 1 && sioWriteBuiltin(self) && mrb.getIV(&icWritable, self, symWritable).Truthy() {
			sv := mrb.getIV(&icString, self, symString)
			if sv.Type() == MrbTTString && !ObjFrozen(sv) {
				var add []byte
				var srcFlags uint32
				var plain7 bool
				ok := false
				if len(args) == 0 {
					add = []byte{'\n'}
					plain7 = true
					ok = true
				} else if args[0].Type() == MrbTTString {
					src := mrb.str(args[0])
					add = mrb.strBytes(src)
					srcFlags = src.flags & strEncodingMask
					plain7 = strPlain7(src)
					ok = true
				}
				if ok {
					dst := mrb.str(sv)
					enc := dst.flags & strEncodingMask
					if enc == srcFlags || enc == strFlagBinary || srcFlags == strFlagBinary || (plain7 && !strWide(enc)) {
						pos := int(dst.slen)
						if !mrb.getIV(&icAppend, self, symAppend).Truthy() {
							pos = int(mrb.getIV(&icPos, self, symPos).Int())
						}
						if pos >= 0 {
							mrb.strWriteAt(dst, pos, add)
							pos += len(add)
							if len(add) == 0 || add[len(add)-1] != '\n' {
								mrb.strWriteAt(dst, pos, []byte{'\n'})
								pos++
							}
							dst.flags &^= strFlagCRMask
							if enc == strFlagUSASCII && !plain7 && !strWide(srcFlags) {
								dst.flags = dst.flags&^strEncodingMask | srcFlags
							}
							_ = mrb.setIV(&icPos, self, symPos, IntValue(int64(pos)))
							return nilValue
						}
					}
				}
			}
		}
		return fallback(mrb, self, origPuts, symMPuts, args, nil)
	}, ArgsRest())

	origPrint, symMPrint := origMethod("print")
	mrb.DefineMethodV(cSIO, "print", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) == 1 && args[0].Type() == MrbTTString && sioWriteBuiltin(self) && mrb.GVGet(symORS).IsNil() &&
			mrb.getIV(&icWritable, self, symWritable).Truthy() {
			sv := mrb.getIV(&icString, self, symString)
			if sv.Type() == MrbTTString && !ObjFrozen(sv) {
				dst, src := mrb.str(sv), mrb.str(args[0])
				enc, from := dst.flags&strEncodingMask, src.flags&strEncodingMask
				if src.slen == 0 {
					return nilValue
				}
				if enc == from || enc == strFlagBinary || from == strFlagBinary || (strPlain7(src) && !strWide(enc)) {
					pos := int(dst.slen)
					if !mrb.getIV(&icAppend, self, symAppend).Truthy() {
						pos = int(mrb.getIV(&icPos, self, symPos).Int())
					}
					if pos >= 0 {
						add := mrb.strBytes(src)
						mrb.strWriteAt(dst, pos, add)
						dst.flags &^= strFlagCRMask
						if enc == strFlagUSASCII && !strPlain7(src) && !strWide(from) {
							dst.flags = dst.flags&^strEncodingMask | from
						}
						_ = mrb.setIV(&icPos, self, symPos, IntValue(int64(pos+len(add))))
						return nilValue
					}
				}
			}
		}
		return fallback(mrb, self, origPrint, symMPrint, args, nil)
	}, ArgsRest())

	origPos, symMPos := origMethod("pos")
	mrb.DefineMethodV(cSIO, "pos", func(mrb *MrbState, self Value) Value {
		if mrb.getIV(&icReadable, self, symReadable).Truthy() || mrb.getIV(&icWritable, self, symWritable).Truthy() {
			return mrb.getIV(&icPos, self, symPos)
		}
		return fallback(mrb, self, origPos, symMPos, nil, nil)
	}, ArgsNone())
	mrb.AliasMethod(cSIO, mrb.Intern("tell"), symMPos)

	origPosEq, symMPosEq := origMethod("pos=")
	mrb.DefineMethodV(cSIO, "pos=", func(mrb *MrbState, self Value) Value {
		n := mrb.GetArgsFirst()
		if n.IsInt() && n.Int() >= 0 && (mrb.getIV(&icReadable, self, symReadable).Truthy() || mrb.getIV(&icWritable, self, symWritable).Truthy()) {
			_ = mrb.setIV(&icPos, self, symPos, n)
			return n
		}
		return fallback(mrb, self, origPosEq, symMPosEq, []Value{n}, nil)
	}, ArgsReq(1))

	origSeek, symMSeek := origMethod("seek")
	mrb.DefineMethodV(cSIO, "seek", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if (mrb.getIV(&icReadable, self, symReadable).Truthy() || mrb.getIV(&icWritable, self, symWritable).Truthy()) && len(args) >= 1 && args[0].IsInt() {
			whence := int64(0)
			if len(args) >= 2 {
				if !args[1].IsInt() {
					return fallback(mrb, self, origSeek, symMSeek, args, nil)
				}
				whence = args[1].Int()
			}
			var base int64
			switch whence {
			case 0:
				base = 0
			case 1:
				base = mrb.getIV(&icPos, self, symPos).Int()
			case 2:
				sv := mrb.getIV(&icString, self, symString)
				if sv.Type() != MrbTTString {
					return fallback(mrb, self, origSeek, symMSeek, args, nil)
				}
				base = int64(mrb.str(sv).slen)
			default:
				return fallback(mrb, self, origSeek, symMSeek, args, nil)
			}
			n := base + args[0].Int()
			if n >= 0 {
				_ = mrb.setIV(&icPos, self, symPos, IntValue(n))
				return IntValue(0)
			}
		}
		return fallback(mrb, self, origSeek, symMSeek, args, nil)
	}, ArgsArg(1, 1))

	origGetbyte, symMGetbyte := origMethod("getbyte")
	mrb.DefineMethodV(cSIO, "getbyte", func(mrb *MrbState, self Value) Value {
		if mrb.getIV(&icReadable, self, symReadable).Truthy() {
			sv := mrb.getIV(&icString, self, symString)
			if sv.Type() == MrbTTString {
				pos := int(mrb.getIV(&icPos, self, symPos).Int())
				b := sv.str().bytes()
				if pos >= len(b) {
					return nilValue
				}
				if pos >= 0 {
					_ = mrb.setIV(&icPos, self, symPos, IntValue(int64(pos+1)))
					return IntValue(int64(b[pos]))
				}
			}
		}
		return fallback(mrb, self, origGetbyte, symMGetbyte, nil, nil)
	}, ArgsNone())

	origGetc, symMGetc := origMethod("getc")
	mrb.DefineMethodV(cSIO, "getc", func(mrb *MrbState, self Value) Value {
		if mrb.getIV(&icReadable, self, symReadable).Truthy() && mrb.getIV(&icEncoding, self, symEncoding).IsNil() {
			sv := mrb.getIV(&icString, self, symString)
			if sv.Type() == MrbTTString {
				s := sv.str()
				enc := s.flags & strEncodingMask
				if enc == 0 || enc == strFlagBinary || enc == strFlagUSASCII {
					pos := int(mrb.getIV(&icPos, self, symPos).Int())
					b := mrb.strBytes(s)
					if pos >= len(b) {
						return nilValue
					}
					if pos >= 0 {
						clen := 1
						if enc == 0 && b[pos] >= 0x80 {
							clen = utf8CharLen(b, pos)
						}
						ch, _ := mrb.StrByteSubseq(sv, pos, clen)
						_ = mrb.setIV(&icPos, self, symPos, IntValue(int64(pos+clen)))
						return ch
					}
				}
			}
		}
		return fallback(mrb, self, origGetc, symMGetc, nil, nil)
	}, ArgsNone())

	origRead, symMRead := origMethod("read")
	mrb.DefineMethodV(cSIO, "read", func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) <= 1 && mrb.getIV(&icReadable, self, symReadable).Truthy() && mrb.getIV(&icEncoding, self, symEncoding).IsNil() {
			sv := mrb.getIV(&icString, self, symString)
			if sv.Type() == MrbTTString {
				pos := int(mrb.getIV(&icPos, self, symPos).Int())
				b := mrb.strBytes(mrb.str(sv))
				size := len(b)
				if pos >= 0 {
					if len(args) == 0 || args[0].IsNil() {
						if pos >= size {
							out := mrb.StrNew("")
							out.str().flags = out.str().flags&^strEncodingMask | (sv.str().flags & strEncodingMask)
							return out
						}
						out, _ := mrb.StrByteSubseq(sv, pos, size-pos)
						_ = mrb.setIV(&icPos, self, symPos, IntValue(int64(size)))
						return out
					}
					if args[0].IsInt() {
						n := int(args[0].Int())
						if n == 0 {
							out := mrb.StrNewBinaryOwned(nil)
							return out
						}
						if n > 0 {
							if pos >= size {
								return nilValue
							}
							take := size - pos
							if n < take {
								take = n
							}
							out := mrb.StrNewBinaryOwned(append([]byte(nil), b[pos:pos+take]...))
							_ = mrb.setIV(&icPos, self, symPos, IntValue(int64(pos+take)))
							return out
						}
					}
				}
			}
		}
		return fallback(mrb, self, origRead, symMRead, args, nil)
	}, ArgsOpt(2))

	origGets, symMGets := origMethod("gets")
	mrb.DefineMethodV(cSIO, "gets", func(mrb *MrbState, self Value) Value {
		args := mrb.positionalArgs()
		kw := mrb.KeywordArgsValue()
		if len(args) == 0 && !kw.IsHash() &&
			mrb.getIV(&icReadable, self, symReadable).Truthy() && mrb.getIV(&icEncoding, self, symEncoding).IsNil() {
			rs := mrb.GVGet(symRS)
			if rs.Type() == MrbTTString && rs.str().slen == 1 && mrb.strBytes(rs.str())[0] == '\n' {
				sv := mrb.getIV(&icString, self, symString)
				if sv.Type() == MrbTTString && !strWide(sv.str().flags&strEncodingMask) {
					pos := int(mrb.getIV(&icPos, self, symPos).Int())
					b := mrb.strBytes(mrb.str(sv))
					size := len(b)
					if pos >= size {
						_ = mrb.gvAssign(symLastLine, nilValue)
						return nilValue
					}
					if pos >= 0 {
						idx := bytes.IndexByte(b[pos:], '\n')
						var stop, lineLen int
						if idx >= 0 {
							stop = pos + idx + 1
							lineLen = idx + 1
						} else {
							stop = size
							lineLen = stop - pos
						}
						line, _ := mrb.StrByteSubseq(sv, pos, lineLen)
						_ = mrb.setIV(&icPos, self, symPos, IntValue(int64(stop)))
						lineno := mrb.getIV(&icLineno, self, symLineno).Int()
						_ = mrb.setIV(&icLineno, self, symLineno, IntValue(lineno+1))
						_ = mrb.gvAssign(symLastLine, line)
						return line
					}
				}
			}
		}
		return fallbackKw(mrb, self, origGets, symMGets, args, kw, nil)
	}, ArgsOpt(2)|ArgsKey(1, false))

	writeFn = func(mrb *MrbState, self Value) Value {
		args := mrb.GetArgs()
		if len(args) == 1 && args[0].Type() == MrbTTString && mrb.getIV(&icWritable, self, symWritable).Truthy() {
			sv := mrb.getIV(&icString, self, symString)
			if sv.Type() == MrbTTString && !ObjFrozen(sv) {
				dst, src := mrb.str(sv), mrb.str(args[0])
				enc, from := dst.flags&strEncodingMask, src.flags&strEncodingMask
				if src.slen == 0 {
					return IntValue(0)
				}
				if enc == from || enc == strFlagBinary || from == strFlagBinary || (strPlain7(src) && !strWide(enc)) {
					pos := int(dst.slen)
					if !mrb.getIV(&icAppend, self, symAppend).Truthy() {
						pos = int(mrb.getIV(&icPos, self, symPos).Int())
					}
					if pos >= 0 {
						add := mrb.strBytes(src)
						mrb.strWriteAt(dst, pos, add)
						dst.flags &^= strFlagCRMask
						if enc == strFlagUSASCII && !strPlain7(src) && !strWide(from) {
							dst.flags = dst.flags&^strEncodingMask | from
						}
						_ = mrb.setIV(&icPos, self, symPos, IntValue(int64(pos+len(add))))
						return IntValue(int64(len(add)))
					}
				}
			}
		}
		return fallback(mrb, self, origWrite, symMWrite, args, nil)
	}
	sioWritePtr = reflect.ValueOf(writeFn).Pointer()
	mrb.DefineMethodV(cSIO, "write", writeFn, ArgsRest())

	origEachByte, symMEachByte := origMethod("each_byte")
	mrb.DefineMethodV(cSIO, "each_byte", func(mrb *MrbState, self Value) Value {
		blk := mrb.iterBlock()
		if blk.Type() == MrbTTProc && mrb.IVGet(self, symReadable).Truthy() {
			sv := mrb.IVGet(self, symString)
			if sv.Type() == MrbTTString {
				pos := int(mrb.IVGet(self, symPos).Int())
				if pos >= 0 {
					if br, ok := mrb.newBlockRunner(blk); ok {
						if err := br.run(func() error {
							for mrb.IVGet(self, symReadable).Truthy() {
								curSV := mrb.IVGet(self, symString)
								if curSV.Type() != MrbTTString {
									break
								}
								b := mrb.strBytes(mrb.str(curSV))
								p := int(mrb.IVGet(self, symPos).Int())
								if p < 0 || p >= len(b) {
									break
								}
								_ = mrb.IVSet(self, symPos, IntValue(int64(p+1)))
								if _, err := br.call1(IntValue(int64(b[p]))); err != nil {
									return err
								}
							}
							return nil
						}); err != nil {
							return mrb.RaiseError(err)
						}
						if !mrb.IVGet(self, symReadable).Truthy() {
							var bp *RProc
							if blk.Type() == MrbTTProc {
								bp = blk.proc()
							}
							return fallback(mrb, self, origEachByte, symMEachByte, nil, bp)
						}
						return self
					}
				}
			}
		}
		var bp *RProc
		if blk.Type() == MrbTTProc {
			bp = blk.proc()
		}
		return fallback(mrb, self, origEachByte, symMEachByte, nil, bp)
	}, ArgsNone())

	origEachLine, symMEachLine := origMethod("each_line")
	mrb.DefineMethodV(cSIO, "each_line", func(mrb *MrbState, self Value) Value {
		args := mrb.positionalArgs()
		kw := mrb.KeywordArgsValue()
		blk := mrb.iterBlock()
		if len(args) == 0 && !kw.IsHash() && blk.Type() == MrbTTProc &&
			mrb.IVGet(self, symReadable).Truthy() && mrb.IVGet(self, symEncoding).IsNil() {
			rs := mrb.GVGet(symRS)
			if rs.Type() == MrbTTString && rs.str().slen == 1 && mrb.strBytes(rs.str())[0] == '\n' {
				if br, ok := mrb.newBlockRunner(blk); ok {
					if err := br.run(func() error {
						for mrb.IVGet(self, symEncoding).IsNil() {
							sv := mrb.IVGet(self, symString)
							if sv.Type() != MrbTTString || strWide(sv.str().flags&strEncodingMask) {
								break
							}
							pos := int(mrb.IVGet(self, symPos).Int())
							b := mrb.strBytes(mrb.str(sv))
							if pos < 0 || pos >= len(b) {
								break
							}
							idx := bytes.IndexByte(b[pos:], '\n')
							var stop, lineLen int
							if idx >= 0 {
								stop = pos + idx + 1
								lineLen = idx + 1
							} else {
								stop = len(b)
								lineLen = stop - pos
							}
							line, _ := mrb.StrByteSubseq(sv, pos, lineLen)
							_ = mrb.IVSet(self, symPos, IntValue(int64(stop)))
							lineno := mrb.IVGet(self, symLineno).Int()
							_ = mrb.IVSet(self, symLineno, IntValue(lineno+1))
							if _, err := br.call1(line); err != nil {
								return err
							}
						}
						return nil
					}); err != nil {
						return mrb.RaiseError(err)
					}
					sv := mrb.IVGet(self, symString)
					if sv.Type() == MrbTTString {
						pos := int(mrb.IVGet(self, symPos).Int())
						if pos >= 0 && pos < int(mrb.str(sv).slen) && (!mrb.IVGet(self, symEncoding).IsNil() || strWide(sv.str().flags&strEncodingMask)) {
							var bp *RProc
							if blk.Type() == MrbTTProc {
								bp = blk.proc()
							}
							return fallbackKw(mrb, self, origEachLine, symMEachLine, args, kw, bp)
						}
					}
					return self
				}
			}
		}
		var bp *RProc
		if blk.Type() == MrbTTProc {
			bp = blk.proc()
		}
		return fallbackKw(mrb, self, origEachLine, symMEachLine, args, kw, bp)
	}, ArgsOpt(2)|ArgsKey(1, false))
	mrb.AliasMethod(cSIO, mrb.Intern("each"), mrb.Intern("each_line"))
}
