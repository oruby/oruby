// RString.
// Port of: src/string.c, include/mruby/string.h

package pure

import (
	"fmt"
	"strings"
	"unicode/utf8"
	"unsafe"
)

const (
	strFlagBinary  = 16
	strFlagShared  = 32
	strFlagSpan    = 1 << 20 // mrb.strSpans knows its characters
	strFlagCRShift = 21
	strFlagCRMask  = 3 << strFlagCRShift
	strCRASCII     = 1 << strFlagCRShift
	strCRValid     = 2 << strFlagCRShift
	strCRBroken    = 3 << strFlagCRShift

	StrASCII  = 1
	StrValid  = 2
	StrBroken = 3
	StrBytes  = 4
)

// StrBinary reports whether s has the binary encoding flag.
func StrBinary(s Value) bool {
	return s.Type() == MrbTTString && s.str().flags&strFlagBinary != 0
}

// StrEncoded reports whether a String uses byte or Japanese encoding.
func StrEncoded(s Value) bool {
	return s.Type() == MrbTTString && s.str().flags&strEncodingMask != 0
}

// StrCoderange returns the coderange of s (StrASCII, StrValid, StrBroken, or StrBytes).
func (mrb *MrbState) StrCoderange(v Value) int {
	if v.Type() != MrbTTString {
		return StrBytes
	}
	s := v.str()
	if cr := s.flags & strFlagCRMask; cr != 0 {
		switch cr {
		case strCRASCII:
			return StrASCII
		case strCRValid:
			if s.flags&strEncodingMask != 0 {
				return StrBytes
			}
			return StrValid
		default:
			return StrBroken
		}
	}
	if s.flags&strEncodingMask != 0 {
		if s.flags&strFlagUSASCII != 0 {
			if bytesASCII(s.b) {
				s.flags |= strCRASCII
				return StrASCII
			}
			s.flags |= strCRBroken
			return StrBroken
		}
		if s.flags&strJapaneseMask != 0 && !japaneseValid(s.b, s.flags) {
			s.flags |= strCRBroken
			return StrBroken
		}
		s.flags |= strCRValid
		return StrBytes
	}
	switch {
	case bytesASCII(s.b):
		s.flags |= strCRASCII
		return StrASCII
	case utf8.Valid(s.b):
		s.flags |= strCRValid
		return StrValid
	}
	s.flags |= strCRBroken
	return StrBroken
}

// RString is a String: mutable bytes plus flags (struct RString). Encoding
// is UTF-8 unless the binary flag is set.
type RString struct {
	RBasic
	b []byte
}

func (s *RString) Value() Value { return objValue(&s.RBasic) }

// StrNew makes a String (mrb_str_new_cstr).
func (mrb *MrbState) StrNew(str string) Value {
	s := mrb.allocStr()
	if len(str) == 0 {
		s.b = s.b[:0]
	} else {
		s.b = append(s.b[:0], str...)
	}
	s.tt = MrbTTString
	s.setClass(mrb.stringClass)
	return mrb.registerObj(&s.RBasic)
}

// StrNewFrozen makes a frozen String.
func (mrb *MrbState) StrNewFrozen(s string) Value { return mrb.StrNew(s).Freeze() }

// StrNewUSASCII makes a String (mrb_str_new_cstr).
func (mrb *MrbState) StrNewUSASCII(s string) Value { return mrb.StrNew(s) }

func cloneBytes(src []byte) []byte {
	if len(src) == 0 {
		return nil
	}
	b := make([]byte, len(src))
	copy(b, src)
	return b
}

// StrNewBytes makes a String from a copy of b (mrb_str_new).
func (mrb *MrbState) StrNewBytes(b []byte) Value {
	s := mrb.allocStr()
	if len(b) == 0 {
		s.b = s.b[:0]
	} else {
		s.b = append(s.b[:0], b...)
	}
	s.tt = MrbTTString
	s.setClass(mrb.stringClass)
	return mrb.registerObj(&s.RBasic)
}

func (mrb *MrbState) strUminusOK() bool {
	if mrb.stringClass.serial != mrb.strUminusSerial {
		m, _ := mrb.FindMethod(mrb.stringClass, mrb.sym.uminus)
		mrb.strUminusBuiltin = m.special == methodStrUminus
		mrb.strUminusSerial = mrb.stringClass.serial
	}
	return mrb.strUminusBuiltin
}

// fstringLiteral is the state's frozen String for a frozen literal's bytes
// (MRI's fstring table), or false when String#-@ is not the builtin.
func (mrb *MrbState) fstringLiteral(b []byte) (Value, bool) {
	if !mrb.strUminusOK() {
		return nilValue, false
	}
	if v, ok := mrb.fstrings[string(b)]; ok {
		return v, true
	}
	return mrb.fstring(string(b)), true
}

// fstring is the state's one frozen String with content s (MRI's fstring
// table): frozen literals, Symbol#name, Module#name. Only names and
// literals go in, so it stays bounded by the program.
func (mrb *MrbState) fstring(s string) Value {
	if v, ok := mrb.fstrings[s]; ok {
		return v
	}
	if mrb.fstrings == nil {
		mrb.fstrings = make(map[string]Value)
	}
	// a String interned at run time with this content becomes the one
	if v, ok := mrb.weakFstrings[s]; ok {
		delete(mrb.weakFstrings, s)
		mrb.fstrings[s] = v
		mrb.pinNursery(v)
		return v
	}
	v := mrb.StrNew(s)
	v.basic().frozen = true
	mrb.fstrings[s] = v
	mrb.pinNursery(v)
	return v
}

// internString is String#-@ of a plain String: the state's one frozen
// String with that content. Literals and names stay in fstrings; other
// strings are held weakly (weakFstrings), so interning strings made at run
// time does not keep them alive.
func (mrb *MrbState) internString(self Value) Value {
	b := self.str().b
	if v, ok := mrb.fstrings[string(b)]; ok { // no copy for a lookup
		return v
	}
	if v, ok := mrb.weakFstrings[string(b)]; ok {
		return v
	}
	key := string(b)
	v := self
	if !self.basic().frozen {
		v = mrb.StrNewBytes(self.str().b)
		v.basic().frozen = true
	}
	if mrb.weakFstrings == nil {
		mrb.weakFstrings = make(map[string]Value)
	}
	mrb.weakFstrings[key] = v
	if mrb.nurseryStart != 0 {
		mrb.nurseryWeakFstrings = append(mrb.nurseryWeakFstrings, key)
	}
	return v
}

// StrNewOwned makes a String taking ownership of b without copying.
func (mrb *MrbState) StrNewOwned(b []byte) Value {
	return mrb.strValue(b)
}

// StrNewBinaryOwned makes an ASCII-8BIT String taking ownership of b.
func (mrb *MrbState) StrNewBinaryOwned(b []byte) Value {
	v := mrb.strValue(b)
	v.str().flags |= strFlagBinary
	return v
}

func (mrb *MrbState) allocStr() *RString {
	if n := len(mrb.freeStrs); n > 0 {
		s := mrb.freeStrs[n-1]
		mrb.freeStrs[n-1] = nil
		mrb.freeStrs = mrb.freeStrs[:n-1]
		return s
	}
	return &RString{}
}

// strValue makes a String owning b.
func (mrb *MrbState) strValue(b []byte) Value {
	s := mrb.allocStr()
	s.b = b
	s.tt = MrbTTString
	s.setClass(mrb.stringClass)
	return mrb.registerObj(&s.RBasic)
}

// StrInspect quotes a string as String#inspect does.
func StrInspect(b []byte) string {
	return quoteRubyString(b, false, false)
}

// noPrint: control, private use and noncharacters, which #inspect escapes.
func noPrint(r rune) bool {
	return r < 0xa0 || r == 0x2028 || r == 0x2029 || r >= 0xe000 && r <= 0xf8ff || r >= 0xf0000 ||
		r&0xfffe == 0xfffe || r >= 0xfdd0 && r <= 0xfdef
}

func quoteRubyString(b []byte, dump, binary bool) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if binary {
			r, n = rune(b[0]), 1
		}
		c := b[0]
		b = b[n:]
		switch r {
		case '"', '\\':
			sb.WriteByte('\\')
			sb.WriteRune(r)
		case '\n':
			sb.WriteString(`\n`)
		case '\t':
			sb.WriteString(`\t`)
		case '\r':
			sb.WriteString(`\r`)
		case '\f':
			sb.WriteString(`\f`)
		case '\v':
			sb.WriteString(`\v`)
		case '\a':
			sb.WriteString(`\a`)
		case '\b':
			sb.WriteString(`\b`)
		case 0x1b:
			sb.WriteString(`\e`)
		case '#':
			if len(b) > 0 && (b[0] == '{' || b[0] == '$' || b[0] == '@') {
				sb.WriteString(`\#`)
			} else {
				sb.WriteByte('#')
			}
		default:
			switch {
			case r == utf8.RuneError && n == 1, binary && c >= 0x80:
				fmt.Fprintf(&sb, "\\x%02X", c)
			case r < 0x20, r == 0x7f:
				if binary || dump {
					fmt.Fprintf(&sb, "\\x%02X", c)
				} else {
					fmt.Fprintf(&sb, "\\u%04X", c)
				}
			case !dump && r > 0x7e && noPrint(r):
				if r > 0xffff {
					fmt.Fprintf(&sb, "\\u{%X}", r)
				} else {
					fmt.Fprintf(&sb, "\\u%04X", r)
				}
			case dump && r > 0xffff:
				fmt.Fprintf(&sb, "\\u{%X}", r)
			case dump && r > 0x7f:
				fmt.Fprintf(&sb, "\\u%04X", r)
			default:
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// ensureUnshared comes before every write to s's bytes in place.
func (s *RString) ensureUnshared() {
	s.flags &^= strFlagSpan | strFlagCRMask
	if s.flags&strFlagShared != 0 {
		s.b = cloneBytes(s.b)
		s.flags &^= strFlagShared
	}
}

func (mrb *MrbState) StrCatBytes(s Value, b []byte) Value {
	if s.Type() == MrbTTString {
		rs := s.str()
		rs.ensureUnshared()
		rs.b = append(rs.b, b...)
	}
	return s
}

func (mrb *MrbState) StrCatCstr(s Value, str string) Value {
	if s.Type() == MrbTTString {
		rs := s.str()
		rs.ensureUnshared()
		rs.b = append(rs.b, str...)
	}
	return s
}

func (mrb *MrbState) StrResize(s Value, n int) Value {
	if s.Type() == MrbTTString {
		rs := s.str()
		rs.flags &^= strFlagSpan | strFlagCRMask
		if n < len(rs.b) {
			// a shared buffer keeps no room past n, so an append cannot
			// write over the bytes the other String still has
			if rs.flags&strFlagShared != 0 {
				rs.b = rs.b[:n:n]
			} else {
				rs.b = rs.b[:n]
			}
		} else if n > len(rs.b) {
			grow := make([]byte, n)
			copy(grow, rs.b)
			rs.b = grow
			rs.flags &^= strFlagShared
		}
	}
	return s
}

// pathValue converts a path argument as MRI's rb_get_path does: #to_path
// first (a Pathname), then implicitly to a String.
func (mrb *MrbState) pathValue(v Value) (Value, error) {
	if v.Type() != MrbTTString && mrb.RespondTo(v, mrb.Intern("to_path")) {
		pv, err := mrb.Funcall(v, "to_path")
		if err != nil {
			return nilValue, err
		}
		v = pv
	}
	return mrb.convertType(v, MrbTTString, "String", "to_str")
}

func (mrb *MrbState) FSPath(v Value) (string, error) {
	if v.Type() != MrbTTString && mrb.RespondTo(v, mrb.Intern("to_path")) {
		pv, err := mrb.Funcall(v, "to_path")
		if err != nil {
			return "", err
		}
		v = pv
	}
	sv, err := mrb.convertType(v, MrbTTString, "String", "to_str")
	if err != nil {
		return "", err
	}
	s := sv.String()
	if strings.IndexByte(s, 0) >= 0 {
		return "", EArgumentError("path name contains null byte")
	}
	return s, nil
}

// StrSnapshot returns String v's bytes as a Go string the caller may keep
// (a MatchData's subject, $~), without a copy: a String not frozen is
// marked shared, so its next write in place copies first (ensureUnshared)
// and an append, the view ending at len, cannot reach the bytes kept; the
// nursery does not recycle a shared buffer. ok is false for a non-String.
func StrSnapshot(v Value) (string, bool) {
	if v.Type() != MrbTTString {
		return "", false
	}
	rs := v.str()
	if len(rs.b) == 0 {
		return "", true
	}
	if !v.basic().frozen {
		rs.flags |= strFlagShared
	}
	return unsafe.String(&rs.b[0], len(rs.b)), true
}

// StrByteSubseq returns length bytes of str from byte offset beg, preserving
// str's encoding. A slice of 256 bytes or more shares storage copy-on-write
// with str; a shorter one is copied, so that appending to str (a scanner
// fed with <<) does not copy all of str after each slice.
func (mrb *MrbState) StrByteSubseq(str MrbValue, beg, length int) (Value, error) {
	v := str.Value()
	if !v.IsString() {
		return nilValue, ETypeError("expected String, got %v", mrb.TypeName(v))
	}
	rs := v.str()
	n := len(rs.b)
	if beg < 0 || length < 0 || beg+length > n {
		return nilValue, EIndexError("byte range %d...%d outside string of %d bytes", beg, beg+length, n)
	}
	var out Value
	if length == 0 {
		out = mrb.strValue(nil)
		out.basic().flags |= rs.flags & strEncodingMask
		return out, nil
	}
	// Copy short slices so callers that keep appending to str (e.g.
	// StringScanner#<< followed by #scan) do not trigger ensureUnshared on
	// every append. Longer slices share storage copy-on-write (as String#b).
	if length < 256 {
		out = mrb.StrNewBytes(rs.b[beg : beg+length])
		out.basic().flags |= rs.flags & strEncodingMask
		return out, nil
	}
	out = mrb.strValue(rs.b[beg : beg+length : beg+length])
	out.basic().flags |= strFlagShared | (rs.flags & strEncodingMask)
	if !rs.frozen {
		rs.flags |= strFlagShared
	}
	return out, nil
}
