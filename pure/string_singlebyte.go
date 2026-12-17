// Single-byte encodings (Windows-125x, ISO-8859-x, IBM code pages, KOI8)
// and String#encode between them and UTF-8.
// Port of: enc/*.c single-byte tables, transcode.c (str_transcode0,
// rb_econv_convert's invalid/undef handling)

package pure

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// A single-byte string keeps the binary flag, so every byte is one
// character as for ASCII-8BIT, plus which encoding it is.
const (
	strFlagSingleByte uint32 = 1 << 11
	strSBShift               = 12
	strSBIndexMask    uint32 = 0x3F << strSBShift
)

type sbEncoding struct {
	name    string   // MRI's Encoding#name
	aliases []string // other names Encoding.find takes
	consts  []string // Encoding:: constants besides the name's own
	cm      *charmap.Charmap
}

var sbEncodings = []sbEncoding{
	{"ISO-8859-1", []string{"ISO8859-1", "LATIN1"}, []string{"ISO8859_1"}, charmap.ISO8859_1},
	{"ISO-8859-2", []string{"ISO8859-2"}, []string{"ISO8859_2"}, charmap.ISO8859_2},
	{"ISO-8859-3", []string{"ISO8859-3"}, []string{"ISO8859_3"}, charmap.ISO8859_3},
	{"ISO-8859-4", []string{"ISO8859-4"}, []string{"ISO8859_4"}, charmap.ISO8859_4},
	{"ISO-8859-5", []string{"ISO8859-5"}, []string{"ISO8859_5"}, charmap.ISO8859_5},
	{"ISO-8859-6", []string{"ISO8859-6"}, []string{"ISO8859_6"}, charmap.ISO8859_6},
	{"ISO-8859-7", []string{"ISO8859-7"}, []string{"ISO8859_7"}, charmap.ISO8859_7},
	{"ISO-8859-8", []string{"ISO8859-8"}, []string{"ISO8859_8"}, charmap.ISO8859_8},
	{"ISO-8859-9", []string{"ISO8859-9"}, []string{"ISO8859_9"}, charmap.ISO8859_9},
	{"ISO-8859-10", []string{"ISO8859-10"}, []string{"ISO8859_10"}, charmap.ISO8859_10},
	{"ISO-8859-13", []string{"ISO8859-13"}, []string{"ISO8859_13"}, charmap.ISO8859_13},
	{"ISO-8859-14", []string{"ISO8859-14"}, []string{"ISO8859_14"}, charmap.ISO8859_14},
	{"ISO-8859-15", []string{"ISO8859-15"}, []string{"ISO8859_15"}, charmap.ISO8859_15},
	{"ISO-8859-16", []string{"ISO8859-16"}, []string{"ISO8859_16"}, charmap.ISO8859_16},
	{"Windows-874", []string{"CP874"}, []string{"CP874"}, charmap.Windows874},
	{"Windows-1250", []string{"CP1250"}, []string{"CP1250"}, charmap.Windows1250},
	{"Windows-1251", []string{"CP1251"}, []string{"CP1251"}, charmap.Windows1251},
	{"Windows-1252", []string{"CP1252"}, []string{"CP1252"}, charmap.Windows1252},
	{"Windows-1253", []string{"CP1253"}, []string{"CP1253"}, charmap.Windows1253},
	{"Windows-1254", []string{"CP1254"}, []string{"CP1254"}, charmap.Windows1254},
	{"Windows-1255", []string{"CP1255"}, []string{"CP1255"}, charmap.Windows1255},
	{"Windows-1256", []string{"CP1256"}, []string{"CP1256"}, charmap.Windows1256},
	{"Windows-1257", []string{"CP1257"}, []string{"CP1257"}, charmap.Windows1257},
	{"Windows-1258", []string{"CP1258"}, []string{"CP1258"}, charmap.Windows1258},
	{"IBM437", []string{"CP437"}, []string{"CP437"}, charmap.CodePage437},
	{"IBM850", []string{"CP850"}, []string{"CP850"}, charmap.CodePage850},
	{"IBM852", []string{"CP852"}, []string{"CP852"}, charmap.CodePage852},
	{"IBM855", []string{"CP855"}, []string{"CP855"}, charmap.CodePage855},
	{"IBM860", []string{"CP860"}, []string{"CP860"}, charmap.CodePage860},
	{"IBM862", []string{"CP862"}, []string{"CP862"}, charmap.CodePage862},
	{"IBM863", []string{"CP863"}, []string{"CP863"}, charmap.CodePage863},
	{"IBM865", []string{"CP865"}, []string{"CP865"}, charmap.CodePage865},
	{"IBM866", []string{"CP866"}, []string{"CP866"}, charmap.CodePage866},
	{"KOI8-R", []string{"CP878"}, []string{"CP878"}, charmap.KOI8R},
	{"KOI8-U", nil, nil, charmap.KOI8U},
	{"macRoman", nil, nil, charmap.Macintosh},
	{"macCyrillic", nil, nil, charmap.MacintoshCyrillic},
}

var sbByName = func() map[string]int {
	m := map[string]int{}
	for i, e := range sbEncodings {
		m[strings.ToUpper(e.name)] = i
		for _, a := range e.aliases {
			m[strings.ToUpper(a)] = i
		}
	}
	return m
}()

// sbFlags returns the string flags of single-byte encoding name, or 0.
func sbFlags(name string) uint32 {
	i, ok := sbByName[strings.ToUpper(name)]
	if !ok {
		return 0
	}
	return strFlagBinary | strFlagSingleByte | uint32(i)<<strSBShift
}

func sbIndex(flags uint32) (int, bool) {
	if flags&strFlagSingleByte == 0 {
		return 0, false
	}
	return int(flags&strSBIndexMask) >> strSBShift, true
}

// transcodeName is the name transcoding errors give an encoding: MRI's
// transcoder names, upper case.
func transcodeName(flags uint32) string {
	if i, ok := sbIndex(flags); ok {
		return strings.ToUpper(sbEncodings[i].name)
	}
	if flags&strFlagBinary != 0 {
		return "ASCII-8BIT"
	}
	return "UTF-8"
}

// encodeOpts are String#encode's invalid:, undef:, replace: and fallback:.
type encodeOpts struct {
	invalidReplace bool
	undefReplace   bool
	replace        []byte
	hasReplace     bool
	fallback       Value
}

func (mrb *MrbState) encodeOptions(opts Value) encodeOpts {
	var o encodeOpts
	o.fallback = nilValue
	if opts.Type() != MrbTTHash {
		return o
	}
	h := opts.hash()
	isReplace := func(key string) bool {
		v, _ := h.get(mrb, SymbolValue(mrb.Intern(key)))
		return v.IsSym() && mrb.Name(v.Sym()) == "replace"
	}
	o.invalidReplace = isReplace("invalid")
	o.undefReplace = isReplace("undef")
	if v, _ := h.get(mrb, SymbolValue(mrb.Intern("replace"))); v.Type() == MrbTTString {
		o.replace, o.hasReplace = v.str().b, true
	}
	if v, _ := h.get(mrb, SymbolValue(mrb.Intern("fallback"))); !v.IsNil() {
		o.fallback = v
	}
	return o
}

// sbTranscode converts b from encoding flags src to dst, where one side is
// single-byte and the other single-byte or UTF-8. ok is false when it
// raised (mrb.exc is set).
func (mrb *MrbState) sbTranscode(b []byte, src, dst uint32, o encodeOpts) ([]byte, bool) {
	si, srcSB := sbIndex(src)
	di, dstSB := sbIndex(dst)
	var srcCM, dstCM *charmap.Charmap
	if srcSB {
		srcCM = sbEncodings[si].cm
	}
	if dstSB {
		dstCM = sbEncodings[di].cm
	}
	srcName, dstName := transcodeName(src), transcodeName(dst)
	encErr := func(class, msg string) ([]byte, bool) {
		mrb.Raise(mrb.ClassGetUnder(mrb.EncodingClass(), class), msg)
		return nil, false
	}
	// replacement written in the target encoding: "\uFFFD" for UTF-8,
	// "?" otherwise, as MRI's rb_econv_set_replacement default
	replacement := func() []byte {
		if !o.hasReplace {
			if dstSB {
				return []byte("?")
			}
			return []byte("\uFFFD")
		}
		if !dstSB {
			return o.replace
		}
		out := make([]byte, 0, len(o.replace))
		for _, r := range string(o.replace) {
			if r < 0x80 {
				out = append(out, byte(r))
			} else if c, ok := dstCM.EncodeRune(r); ok {
				out = append(out, c)
			} else {
				out = append(out, '?')
			}
		}
		return out
	}
	fallback := func(key string) ([]byte, bool, bool) {
		if o.fallback.IsNil() {
			return nil, false, true
		}
		k := mrb.StrNew(key)
		var v Value
		var err error
		if o.fallback.Type() == MrbTTHash {
			v = mrb.HashGet(o.fallback, k)
		} else if mrb.RespondTo(o.fallback, mrb.Intern("call")) {
			v, err = mrb.Funcall(o.fallback, "call", k)
		} else {
			v, err = mrb.Funcall(o.fallback, "[]", k)
		}
		if err != nil {
			mrb.RaiseError(err)
			return nil, false, false
		}
		if v.IsNil() {
			return nil, false, true
		}
		if v.Type() != MrbTTString {
			mrb.Raise(mrb.typeError, "no implicit conversion into String")
			return nil, false, false
		}
		return v.str().b, true, true
	}
	out := make([]byte, 0, len(b)+len(b)/4)
	for i := 0; i < len(b); {
		var r rune
		size := 1
		c := b[i]
		switch {
		case c < 0x80:
			r = rune(c)
		case srcSB:
			r = srcCM.DecodeByte(c)
			if r == utf8.RuneError {
				if rep, ok, cont := fallback(string(b[i : i+1])); !cont {
					return nil, false
				} else if ok {
					out = append(out, rep...)
				} else if o.undefReplace {
					out = append(out, replacement()...)
				} else {
					return encErr("UndefinedConversionError",
						fmt.Sprintf("\"\\x%02X\" from %s to %s", c, srcName, viaUTF8(dstName, dstSB)))
				}
				i++
				continue
			}
		default:
			r, size = utf8.DecodeRune(b[i:])
			if r == utf8.RuneError && size <= 1 {
				if o.invalidReplace {
					out = append(out, replacement()...)
					i++
					continue
				}
				return encErr("InvalidByteSequenceError", fmt.Sprintf("\"\\x%02X\" on %s", c, srcName))
			}
		}
		i += size
		if r < 0x80 || !dstSB {
			out = utf8.AppendRune(out, r)
			continue
		}
		if e, ok := dstCM.EncodeRune(r); ok {
			out = append(out, e)
			continue
		}
		if rep, ok, cont := fallback(string(r)); !cont {
			return nil, false
		} else if ok {
			out = append(out, rep...)
		} else if o.undefReplace {
			out = append(out, replacement()...)
		} else if srcSB {
			return encErr("UndefinedConversionError",
				fmt.Sprintf("U+%04X to %s in conversion from %s to UTF-8 to %s", r, dstName, srcName, dstName))
		} else {
			return encErr("UndefinedConversionError", fmt.Sprintf("U+%04X from UTF-8 to %s", r, dstName))
		}
	}
	return out, true
}

// viaUTF8 names the target of a failed single-byte decode: MRI's message
// for a single-byte to single-byte conversion stops at UTF-8.
func viaUTF8(dstName string, dstSB bool) string {
	if dstSB {
		return "UTF-8"
	}
	return dstName
}

// scrubUTF8 replaces each invalid byte of b, for encode to its own UTF-8
// with invalid: :replace.
func scrubUTF8(b, rep []byte) []byte {
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); {
		r, size := utf8.DecodeRune(b[i:])
		if r == utf8.RuneError && size <= 1 {
			out = append(out, rep...)
			i++
			continue
		}
		out = append(out, b[i:i+size]...)
		i += size
	}
	return out
}

// strResultEnc is the encoding flags of a String made from x's and y's
// bytes: theirs when they agree, else the one that is not ASCII only, as
// rb_enc_compatible picks it (pure raises no incompatibility: x's wins).
func strResultEnc(x, y *RString) uint32 {
	xe, ye := x.flags&strEncodingMask, y.flags&strEncodingMask
	if xe == ye {
		return xe
	}
	if bytesASCII(y.b) {
		return xe
	}
	if bytesASCII(x.b) {
		return ye
	}
	return xe
}

func bytesASCII(b []byte) bool {
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}
