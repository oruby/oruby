// Which Strings can be compared and joined, by their encodings.
// Port of: encoding.c (enc_compatible_latter), string.c (rb_str_comparable,
// rb_str_hash) of MRI 4.1.

package pure

import (
	"bytes"
	"fmt"
	"unicode"
	"unicode/utf8"
	"unsafe"
)

// strOdd reports whether s is one whose bytes alone do not tell which String
// it is: an encoding other than UTF-8, and not ASCII only.
func strOdd(s *RString) bool {
	return s.flags&strEncodingMask != 0 && !strPlain7(s)
}

// strPlain7 reports whether s has only ASCII characters in an encoding that
// writes them as ASCII (or is empty).
func strPlain7(s *RString) bool {
	return len(s.b) == 0 || !strWide(s.flags) && bytesASCII(s.b)
}

// strEqual is String#== of two Strings: the same bytes, and encodings in
// which they mean the same (rb_str_comparable).
func strEqual(x, y *RString) bool {
	return string(x.b) == string(y.b) &&
		((x.flags^y.flags)&strEncodingMask == 0 || strPlain7(x) && strPlain7(y))
}

// strCompare is String#<=> of two Strings: by bytes, then by encoding
// (rb_str_cmp).
func strCompare(x, y *RString) int {
	c := bytes.Compare(x.b, y.b)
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

// strCompat is the encoding of a String made of x's and y's characters, x's
// first; ok is false when there is none (rb_enc_compatible).
func strCompat(x, y *RString) (enc uint32, ok bool) {
	xe, ye := x.flags&strEncodingMask, y.flags&strEncodingMask
	switch {
	case xe == ye, len(y.b) == 0:
		return xe, true
	case len(x.b) == 0:
		if !strWide(xe) && strPlain7(y) {
			return xe, true
		}
		return ye, true
	case strPlain7(y) && !strWide(xe):
		return xe, true
	case strPlain7(x) && !strWide(ye):
		return ye, true
	}
	return 0, false
}

// strEncLabel is the encoding's name as MRI's messages write it.
func strEncLabel(flags uint32) string {
	if flags&strEncodingMask == strFlagBinary {
		return "BINARY (ASCII-8BIT)"
	}
	return strEncName(flags)
}

func (mrb *MrbState) strCompatErr(x, y *RString) error {
	return mrb.errorf(mrb.ClassGetUnder(mrb.EncodingClass(), "CompatibilityError"),
		"incompatible character encodings: %s and %s", strEncLabel(x.flags), strEncLabel(y.flags))
}

// strCheck is strCompat, raising Encoding::CompatibilityError (rb_enc_check).
func (mrb *MrbState) strCheck(x, y *RString) (uint32, error) {
	enc, ok := strCompat(x, y)
	if !ok {
		return 0, mrb.strCompatErr(x, y)
	}
	return enc, nil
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
		rs := self.str()
		if len(rs.b) > 0 {
			base := uintptr(unsafe.Pointer(unsafe.SliceData(rs.b)))
			ptr := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
			end := base + uintptr(len(rs.b))
			if ptr >= base && ptr < end && uintptr(len(b)) <= end-ptr {
				v := mrb.strValue(b[:len(b):len(b)])
				v.str().flags |= strFlagShared | (rs.flags & strEncodingMask)
				if !rs.frozen {
					rs.flags |= strFlagShared
				}
				return v
			}
		}
	}
	v := mrb.StrNewBytes(b)
	v.str().flags |= self.str().flags & strEncodingMask
	return v
}

// strCatValue is a step of an interpolation (OP_STRCAT): dst << v.to_s.
func (mrb *MrbState) strCatValue(dst *RString, v Value) error {
	if v.Type() == MrbTTString {
		s := v.str()
		if err := mrb.strTake(dst, s); err != nil {
			return err
		}
		dst.b = append(dst.b, s.b...)
		return nil
	}
	s, enc, err := mrb.objAsStringEnc(v)
	if err != nil {
		return err
	}
	if (dst.flags^enc)&strEncodingMask != 0 {
		if err := mrb.strTake(dst, &RString{RBasic: RBasic{flags: enc}, b: s}); err != nil {
			return err
		}
	}
	dst.b = append(dst.b, s...)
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
	for i, a := range args {
		if a.Type() != MrbTTString {
			continue
		}
		e, err := mrb.strCheck(rs, a.str())
		if err != nil {
			return mrb.RaiseError(err)
		}
		enc = e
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
		rs.b = strFromRunes(tmp.str().b, enc)
		rs.flags = rs.flags&^(strEncodingMask|strFlagShared|strFlagCRMask) | enc
		return self
	}
	if r.Type() != MrbTTString {
		return r
	}
	v := mrb.strValue(strFromRunes(r.str().b, enc))
	v.str().flags |= enc
	return v
}

// strToRunes is s's characters in UTF-8.
func strToRunes(s *RString) []byte {
	if s.flags&strEncodingMask == 0 || !strWide(s.flags) && bytesASCII(s.b) {
		return cloneBytes(s.b)
	}
	out := make([]byte, 0, len(s.b)+len(s.b)/2)
	for b := s.b; len(b) > 0; {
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
	if !strWide(s.flags) && bytesASCII(s.b) {
		return quoteRubyString(s.b, false, !strWide(s.flags))
	}
	const hex = "0123456789ABCDEF"
	out := []byte{'"'}
	raw := func(c byte) { out = append(out, '\\', 'x', hex[c>>4], hex[c&15]) }
	for b := s.b; len(b) > 0; {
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
func (mrb *MrbState) strJoinTake(acc, s *RString) error {
	if err := mrb.strTake(acc, s); err != nil {
		return err
	}
	if len(acc.b) == 0 || bytesASCII(acc.b) && !strPlain7(s) {
		acc.b = s.b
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
		dst, src := sv.str(), &RString{RBasic: RBasic{flags: from}, b: text}
		enc := dst.flags & strEncodingMask
		add := src.b
		if from == strFlagBinary && strWide(enc) && strPlain7(src) {
			from = 0 // ASCII, which a wide encoding writes in another way
		}
		if len(add) == 0 {
			return IntValue(0)
		}
		if from != enc && from != strFlagBinary && enc != strFlagBinary && (!strPlain7(src) || strWide(enc)) {
			if enc == strFlagUSASCII && !strWide(from) {
				dst.flags = dst.flags&^(strEncodingMask|strFlagCRMask) | from
			} else {
				b, ok := mrb.strTranscode(src.b, transcoding{src: from, dst: enc})
				if !ok {
					mrb.exc = nil
					return mrb.RaiseError(mrb.strCompatErr(&RString{RBasic: RBasic{flags: enc}}, src))
				}
				add = b
			}
		}
		pos := len(dst.b)
		if !mrb.IVGet(self, symAppend).Truthy() {
			pos = int(mrb.IVGet(self, symPos).Int())
		}
		dst.ensureUnshared()
		if gap := pos - len(dst.b); gap > 0 {
			dst.b = append(dst.b, make([]byte, gap)...)
		}
		if len(add) > 0 && len(dst.b) > 0 && &add[0] == &dst.b[0] {
			add = append([]byte(nil), add...)
		}
		if n := copy(dst.b[pos:], add); n < len(add) {
			dst.b = appendBytesSmart(dst.b, add[n:])
		}
		_ = mrb.IVSet(self, symPos, IntValue(int64(pos+len(add))))
		return IntValue(int64(len(add)))
	}, ArgsReq(1))
}
