// String#encode: characters of one encoding written in another.
// Port of: transcode.c (str_transcode0, rb_econv_convert's invalid/undef
// handling, make_econv_exception), enc/trans/utf_16_32.trans.

package pure

import (
	"fmt"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// UTF-16 and UTF-32 take the indexes after sbEncodings's. Like those they
// keep the binary flag, so code that knows nothing of them works on bytes.
const (
	wide16BE = iota
	wide16LE
	wide32BE
	wide32LE
	wide16 // with a byte order mark; a dummy encoding
	wide32
)

var wideNames = [...]string{"UTF-16BE", "UTF-16LE", "UTF-32BE", "UTF-32LE", "UTF-16", "UTF-32"}

func wideFlags(name string) uint32 {
	for i, n := range wideNames {
		if strings.EqualFold(n, name) {
			return strFlagBinary | strFlagSingleByte | uint32(len(sbEncodings)+i)<<strSBShift
		}
	}
	return 0
}

// wideIndex is which UTF-16 or UTF-32 flags name.
func wideIndex(flags uint32) (int, bool) {
	i, ok := sbIndex(flags)
	return i - len(sbEncodings), ok && i >= len(sbEncodings)
}

func strWide(flags uint32) bool {
	_, ok := wideIndex(flags)
	return ok
}

// strEncName is Encoding#name of flags.
func strEncName(flags uint32) string {
	if i, ok := wideIndex(flags); ok {
		return wideNames[i]
	}
	if i, ok := sbIndex(flags); ok {
		return sbEncodings[i].name
	}
	switch flags & strEncodingMask {
	case strFlagBinary:
		return "ASCII-8BIT"
	case strFlagUSASCII:
		return "US-ASCII"
	case strFlagShiftJIS:
		return "Shift_JIS"
	case strFlagWindows31J:
		return "Windows-31J"
	case strFlagEUCJP:
		return "EUC-JP"
	}
	return "UTF-8"
}

func charmapOf(flags uint32) *charmap.Charmap {
	if i, ok := sbIndex(flags); ok && i < len(sbEncodings) {
		return sbEncodings[i].cm
	}
	return nil
}

// What encDecode found at the start of its bytes.
const (
	encOK         = iota
	encUndef      // a byte that is no character of the encoding
	encInvalid    // a sequence that cannot be
	encIncomplete // the bytes end inside a character
)

// encDecode reads the character at the start of b (not empty): the rune and
// its length, or the length of what is wrong there.
func encDecode(b []byte, flags uint32) (r rune, n, st int) {
	if w, ok := wideIndex(flags); ok {
		return wideDecode(b, w)
	}
	c := b[0]
	if c < 0x80 {
		return rune(c), 1, encOK
	}
	if cm := charmapOf(flags); cm != nil {
		if r := cm.DecodeByte(c); r != utf8.RuneError {
			return r, 1, encOK
		}
		return 0, 1, encUndef
	}
	if flags&strFlagBinary != 0 {
		return 0, 1, encUndef
	}
	if flags&strJapaneseMask != 0 {
		n := japaneseCharWidth(b, flags)
		if n == 0 {
			return 0, 1, encInvalid
		}
		u, err := japaneseCodec(flags).NewDecoder().Bytes(b[:n])
		if r, _ := utf8.DecodeRune(u); err == nil && r != utf8.RuneError {
			return r, n, encOK
		}
		return 0, n, encUndef
	}
	r, n = utf8.DecodeRune(b)
	if r != utf8.RuneError || n > 1 {
		return r, n, encOK
	}
	// the longest start of a character, then what cannot follow it
	need, lo, hi := 0, byte(0x80), byte(0xbf)
	switch {
	case c >= 0xc2 && c <= 0xdf:
		need = 1
	case c >= 0xe0 && c <= 0xef:
		need = 2
		if c == 0xe0 {
			lo = 0xa0
		} else if c == 0xed {
			hi = 0x9f
		}
	case c >= 0xf0 && c <= 0xf4:
		need = 3
		if c == 0xf0 {
			lo = 0x90
		} else if c == 0xf4 {
			hi = 0x8f
		}
	default:
		return 0, 1, encInvalid
	}
	n = 1
	for ; n <= need; n++ {
		if n == len(b) {
			return 0, n, encIncomplete
		}
		if b[n] < lo || b[n] > hi {
			break
		}
		lo, hi = 0x80, 0xbf
	}
	return 0, n, encInvalid
}

func wideDecode(b []byte, w int) (r rune, n, st int) {
	unit := func(i int) rune { return rune(b[i])<<8 | rune(b[i+1]) }
	switch w {
	case wide16LE:
		unit = func(i int) rune { return rune(b[i+1])<<8 | rune(b[i]) }
		fallthrough
	case wide16BE, wide16:
		if len(b) < 2 {
			return 0, len(b), encIncomplete
		}
		r = unit(0)
		switch {
		case r < 0xd800 || r > 0xdfff:
			return r, 2, encOK
		case r >= 0xdc00:
			return 0, 2, encInvalid
		case len(b) < 4:
			return 0, len(b), encIncomplete
		}
		if r = utf16.DecodeRune(r, unit(2)); r == utf8.RuneError {
			return 0, 2, encInvalid
		}
		return r, 4, encOK
	}
	if len(b) < 4 {
		return 0, len(b), encIncomplete
	}
	u := uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	if w == wide32LE {
		u = uint32(b[3])<<24 | uint32(b[2])<<16 | uint32(b[1])<<8 | uint32(b[0])
	}
	if u > utf8.MaxRune || u >= 0xd800 && u <= 0xdfff {
		return 0, 4, encInvalid
	}
	return rune(u), 4, encOK
}

// encAppend writes r in an encoding; ok is false when it has no such
// character.
func encAppend(out []byte, r rune, flags uint32) ([]byte, bool) {
	if w, ok := wideIndex(flags); ok {
		switch w {
		case wide32BE, wide32:
			return append(out, byte(r>>24), byte(r>>16), byte(r>>8), byte(r)), true
		case wide32LE:
			return append(out, byte(r), byte(r>>8), byte(r>>16), byte(r>>24)), true
		}
		us := utf16.AppendRune(nil, r)
		for _, u := range us {
			if w == wide16LE {
				out = append(out, byte(u), byte(u>>8))
			} else {
				out = append(out, byte(u>>8), byte(u))
			}
		}
		return out, true
	}
	if r < 0x80 {
		return append(out, byte(r)), true
	}
	if cm := charmapOf(flags); cm != nil {
		c, ok := cm.EncodeRune(r)
		if !ok {
			return out, false
		}
		return append(out, c), true
	}
	if flags&strFlagBinary != 0 {
		return out, false
	}
	if flags&strJapaneseMask != 0 {
		b, err := japaneseCodec(flags).NewEncoder().Bytes([]byte(string(r)))
		if err != nil {
			return out, false
		}
		return append(out, b...), true
	}
	return utf8.AppendRune(out, r), true
}

// wideValid reports whether every character of b is one.
func wideValid(b []byte, flags uint32) bool {
	for len(b) > 0 {
		_, n, st := encDecode(b, flags)
		if st != encOK {
			return false
		}
		b = b[n:]
	}
	return true
}

// transcoding is one String#encode.
type transcoding struct {
	src, dst uint32
	ascii    bool // dst is US-ASCII, which pure's Strings are not marked as
	o        encodeOpts
}

// encErrName is an encoding as MRI's converters call it in their errors.
func encErrName(flags uint32) string {
	name := strEncName(flags)
	if flags&strFlagBinary == 0 && flags&strJapaneseMask != 0 {
		return name
	}
	return strings.ToUpper(name)
}

// direct: MRI converts between EUC-JP and Shift_JIS without UTF-8 in between.
func (t *transcoding) direct() bool {
	src, dst := t.src&strEncodingMask, t.dst&strEncodingMask
	return !t.ascii && (src == strFlagEUCJP && dst == strFlagShiftJIS || src == strFlagShiftJIS && dst == strFlagEUCJP)
}

func (t *transcoding) names() (src, dst string) {
	src, dst = encErrName(t.src), encErrName(t.dst)
	if t.ascii {
		dst = "US-ASCII"
	}
	return src, dst
}

func (t *transcoding) put(out []byte, r rune) ([]byte, bool) {
	if t.ascii && r >= 0x80 {
		return out, false
	}
	return encAppend(out, r, t.dst)
}

func (t *transcoding) unicodeDst() bool {
	return !t.ascii && (t.dst&strEncodingMask == 0 || strWide(t.dst))
}

// quoteBytes is b in a transcoding error.
func quoteBytes(b []byte) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for _, c := range b {
		if c >= 0x20 && c < 0x7f {
			if c == '"' || c == '\\' {
				sb.WriteByte('\\')
			}
			sb.WriteByte(c)
		} else {
			fmt.Fprintf(&sb, `\x%02X`, c)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// strTranscode converts b; ok is false when it raised (mrb.exc is set).
func (mrb *MrbState) strTranscode(b []byte, t transcoding) (res []byte, ok bool) {
	o := &t.o
	srcName, dstName := t.names()
	raise := func(class, msg string) ([]byte, bool) {
		mrb.Raise(mrb.ClassGetUnder(mrb.EncodingClass(), class), msg)
		return nil, false
	}
	out := make([]byte, 0, len(b)+len(b)/4)
	src := t.src
	if w, wide := wideIndex(src); wide && w >= wide16 {
		// the byte order mark says which one it is
		be, le, bom := wideFlags("UTF-16BE"), wideFlags("UTF-16LE"), 2
		if w == wide32 {
			be, le, bom = wideFlags("UTF-32BE"), wideFlags("UTF-32LE"), 4
		}
		switch r := rune(0); {
		case len(b) == 0:
		case len(b) >= bom:
			if r, _, _ = encDecode(b, be); r == 0xfeff {
				src, b = be, b[bom:]
			} else if r, _, _ = encDecode(b, le); r == 0xfeff {
				src, b = le, b[bom:]
			} else {
				return raise("InvalidByteSequenceError", quoteBytes(b[:bom])+" on "+srcName)
			}
		default:
			return raise("InvalidByteSequenceError", "incomplete "+quoteBytes(b)+" on "+srcName)
		}
	}
	if w, wide := wideIndex(t.dst); wide && w >= wide16 && len(b) > 0 {
		out, _ = encAppend(out, 0xfeff, t.dst)
	}
	// what replaces a character: "\uFFFD" in a Unicode encoding, else "?"
	var rep []byte
	replacement := func() []byte {
		if rep != nil {
			return rep
		}
		rep = []byte{}
		text, enc := []byte("?"), uint32(0)
		if o.hasReplace {
			text, enc = o.replace, o.replaceEnc
		} else if t.unicodeDst() {
			text = []byte("\uFFFD")
		}
		for len(text) > 0 {
			r, n, st := encDecode(text, enc)
			ok := st == encOK
			if ok {
				rep, ok = t.put(rep, r)
			}
			if !ok {
				rep, _ = t.put(rep, '?')
			}
			text = text[n:]
		}
		return rep
	}
	// fallback: asks for a replacement of the character key
	fallback := func(key Value) (found, ok bool) {
		if o.fallback.IsNil() {
			return false, true
		}
		var v Value
		var err error
		switch {
		case o.fallback.Type() == MrbTTHash:
			v = mrb.HashGet(o.fallback, key)
		case mrb.RespondTo(o.fallback, mrb.Intern("call")):
			v, err = mrb.Funcall(o.fallback, "call", key)
		default:
			v, err = mrb.Funcall(o.fallback, "[]", key)
		}
		if err != nil {
			mrb.RaiseError(err)
			return false, false
		}
		if v.IsNil() {
			return false, true
		}
		if v.Type() != MrbTTString {
			mrb.Raise(mrb.typeError, "no implicit conversion into String")
			return false, false
		}
		s := v.str()
		for text := s.bytes(); len(text) > 0; {
			r, n, st := encDecode(text, s.flags)
			ok := st == encOK
			if ok {
				out, ok = t.put(out, r)
			}
			if !ok {
				mrb.Raise(mrb.argumentError, "too big fallback string")
				return false, false
			}
			text = text[n:]
		}
		return true, true
	}
	ascii := func(s string) {
		for _, r := range s {
			out, _ = t.put(out, r)
		}
	}
	if o.xml == xmlAttr {
		ascii(`"`)
	}
	for len(b) > 0 {
		r, n, st := encDecode(b, src)
		switch st {
		case encInvalid, encIncomplete:
			if o.invalidReplace {
				out = append(out, replacement()...)
				b = b[n:]
				continue
			}
			name := encErrName(src)
			if st == encIncomplete {
				return raise("InvalidByteSequenceError", "incomplete "+quoteBytes(b[:n])+" on "+name)
			}
			msg := quoteBytes(b[:n])
			if w, wide := wideIndex(src); wide && w <= wide16LE {
				if hi := b[w] < 0xdc; hi { // a high surrogate, and no low one
					next := 1
					if w == wide16LE {
						next = 2
					}
					msg += " followed by " + quoteBytes(b[n:n+next])
				}
			} else if !wide && src&strEncodingMask == 0 && n < len(b) && b[0] >= 0xc2 && b[0] <= 0xf4 {
				msg += " followed by " + quoteBytes(b[n:n+1])
			}
			return raise("InvalidByteSequenceError", msg+" on "+name)
		case encUndef:
			found, ok := false, true
			if !o.fallback.IsNil() {
				key := mrb.StrNewBytes(b[:n])
				key.str().flags |= src & strEncodingMask
				found, ok = fallback(key)
			}
			switch {
			case !ok:
				return nil, false
			case found:
			case o.undefReplace:
				out = append(out, replacement()...)
			case t.dst&strEncodingMask == 0 && !t.ascii:
				return raise("UndefinedConversionError", fmt.Sprintf("%s from %s to UTF-8", quoteBytes(b[:n]), srcName))
			case t.direct():
				return raise("UndefinedConversionError", quoteBytes(b[:n])+" from "+srcName+" to "+dstName)
			default:
				return raise("UndefinedConversionError", fmt.Sprintf("%s to UTF-8 in conversion from %s to UTF-8 to %s",
					quoteBytes(b[:n]), srcName, dstName))
			}
			b = b[n:]
			continue
		}
		char := b[:n]
		b = b[n:]
		if r < 0x80 && o.decorated {
			switch {
			case o.xml != 0 && r == '&':
				ascii("&amp;")
				continue
			case o.xml != 0 && r == '<':
				ascii("&lt;")
				continue
			case o.xml != 0 && r == '>':
				ascii("&gt;")
				continue
			case o.xml == xmlAttr && r == '"':
				ascii("&quot;")
				continue
			case r == '\n' && o.newline == nlCRLF:
				ascii("\r\n")
				continue
			case r == '\n' && o.newline == nlCR:
				ascii("\r")
				continue
			case r == '\r' && o.newline == nlUniversal:
				if len(b) > 0 {
					if r2, n2, st2 := encDecode(b, src); st2 == encOK && r2 == '\n' {
						b = b[n2:]
					}
				}
				ascii("\n")
				continue
			}
		}
		if out, ok = t.put(out, r); ok {
			continue
		}
		found := false
		if !o.fallback.IsNil() {
			key := mrb.StrNew(string(r))
			if found, ok = fallback(key); !ok {
				return nil, false
			}
		}
		switch {
		case found:
		case o.xml != 0:
			ascii(fmt.Sprintf("&#x%X;", r))
		case o.undefReplace:
			out = append(out, replacement()...)
		case t.src&strEncodingMask == 0:
			return raise("UndefinedConversionError", fmt.Sprintf("U+%04X from UTF-8 to %s", r, dstName))
		case t.direct():
			return raise("UndefinedConversionError", quoteBytes(char)+" from "+srcName+" to "+dstName)
		default:
			return raise("UndefinedConversionError",
				fmt.Sprintf("U+%04X to %s in conversion from %s to UTF-8 to %s", r, dstName, srcName, dstName))
		}
	}
	if o.xml == xmlAttr {
		ascii(`"`)
	}
	return out, true
}
