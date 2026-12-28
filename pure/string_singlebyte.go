// Single-byte encodings (Windows-125x, ISO-8859-x, IBM code pages, KOI8)
// and String#encode between them and UTF-8.
// Port of: enc/*.c single-byte tables, transcode.c (str_transcode0,
// rb_econv_convert's invalid/undef handling)

package pure

import (
	"encoding/binary"
	"strings"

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

// encodeOpts are String#encode's options.
type encodeOpts struct {
	invalidReplace bool
	undefReplace   bool
	replace        []byte
	replaceEnc     uint32 // replace's encoding flags
	hasReplace     bool
	fallback       Value
	xml            uint8 // xmlText, xmlAttr
	newline        uint8 // nlUniversal, nlCRLF, nlCR
	decorated      bool  // xml or newline given
}

const (
	xmlText = iota + 1
	xmlAttr
)

const (
	nlUniversal = iota + 1
	nlCRLF
	nlCR
)

// encodeOptions reads them; ok is false when it raised.
func (mrb *MrbState) encodeOptions(opts Value) (o encodeOpts, ok bool) {
	o.fallback = nilValue
	if opts.Type() != MrbTTHash {
		return o, true
	}
	h := opts.hash()
	bad := func(msg string, v Value) (encodeOpts, bool) {
		if v.IsSym() {
			msg += ": " + mrb.Name(v.Sym())
		}
		mrb.Raise(mrb.argumentError, msg)
		return o, false
	}
	isReplace := func(key string) (set, ok bool) {
		v, _ := h.get(mrb, SymbolValue(mrb.Intern(key)))
		set = v.IsSym() && mrb.Name(v.Sym()) == "replace"
		return set, set || v.IsNil()
	}
	if o.invalidReplace, ok = isReplace("invalid"); !ok {
		return bad("unknown value for invalid character option", nilValue)
	}
	if o.undefReplace, ok = isReplace("undef"); !ok {
		return bad("unknown value for undefined character option", nilValue)
	}
	if v, _ := h.get(mrb, SymbolValue(mrb.Intern("replace"))); v.Type() == MrbTTString {
		o.replace, o.replaceEnc, o.hasReplace = v.str().bytes(), v.str().flags&strEncodingMask, true
	}
	if v, _ := h.get(mrb, SymbolValue(mrb.Intern("fallback"))); !v.IsNil() {
		o.fallback = v
	}
	opt := func(key string) Value {
		v, _ := h.get(mrb, SymbolValue(mrb.Intern(key)))
		return v
	}
	if v := opt("xml"); v.IsSym() {
		switch mrb.Name(v.Sym()) {
		case "text":
			o.xml = xmlText
		case "attr":
			o.xml = xmlAttr
		default:
			return bad("unexpected value for xml option", v)
		}
	} else if !v.IsNil() {
		return bad("unexpected value for xml option", v)
	}
	if v := opt("newline"); v.IsSym() {
		switch mrb.Name(v.Sym()) {
		case "universal":
			o.newline = nlUniversal
		case "crlf":
			o.newline = nlCRLF
		case "cr":
			o.newline = nlCR
		case "lf":
		default:
			return bad("unexpected value for newline option", v)
		}
	} else if !v.IsNil() {
		return bad("unexpected value for newline option", v)
	}
	switch {
	case opt("universal_newline").Truthy():
		o.newline = nlUniversal
	case opt("crlf_newline").Truthy():
		o.newline = nlCRLF
	case opt("cr_newline").Truthy():
		o.newline = nlCR
	}
	o.decorated = o.xml != 0 || o.newline != 0
	return o, true
}

// scrubUTF8 replaces each invalid byte of b, for encode to its own UTF-8
// with invalid: :replace.
func scrubUTF8(b, rep []byte) []byte {
	out := make([]byte, 0, len(b))
	for len(b) > 0 {
		_, n, st := encDecode(b, 0)
		if st != encOK {
			out = append(out, rep...)
		} else {
			out = append(out, b[:n]...)
		}
		b = b[n:]
	}
	return out
}

func bytesASCII(b []byte) bool {
	for len(b) >= 8 {
		if binary.LittleEndian.Uint64(b)&0x8080808080808080 != 0 {
			return false
		}
		b = b[8:]
	}
	for _, c := range b {
		if c >= 0x80 {
			return false
		}
	}
	return true
}
