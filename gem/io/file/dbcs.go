package file

import (
	"runtime"
	"strings"

	rt "github.com/oruby/oruby/rt"
)

// On Windows \ separates path components, but in a double-byte encoding
// (Shift_JIS, Big5, GBK, ...) 0x5C is also the second byte of characters
// (ソ is 0x83 0x5C). MRI's path functions step over whole characters
// there; ours work on bytes, so dbcsMask hides those 0x5C bytes (as NUL,
// which no path holds) and dbcsUnmask restores them in the result.

// dbcsLead: the lead byte test of enc's double-byte characters; nil when
// no 0x5C of enc can be a second byte
func dbcsLead(enc string) func(b byte) bool {
	switch enc {
	case "Shift_JIS", "Windows-31J", "MacJapanese", "SJIS-DoCoMo", "SJIS-KDDI", "SJIS-SoftBank":
		return func(b byte) bool { return b >= 0x81 && b <= 0x9F || b >= 0xE0 && b <= 0xFC }
	case "Big5", "Big5-HKSCS", "Big5-UAO", "CP950", "CP951", "GBK", "CP936", "GB18030", "CP949":
		return func(b byte) bool { return b >= 0x81 && b <= 0xFE }
	}
	return nil
}

// dbcsMask: name with the 0x5C second bytes of src's encoding hidden, and
// whether any was
func dbcsMask(mrb *rt.MrbState, src rt.Value, name string) (string, bool) {
	if runtime.GOOS != "windows" || !strings.Contains(name, `\`) || isASCII(name) || !rt.MrbStringP(src) {
		return name, false
	}
	enc, err := rt.Funcall(mrb, src, "encoding")
	if err == nil {
		enc, err = rt.Funcall(mrb, enc, "name")
	}
	if err != nil || !rt.MrbStringP(enc) {
		mrb.ExcClear()
		return name, false
	}
	encName := enc.String()
	lead := dbcsLead(encName)
	if lead == nil {
		return name, false
	}
	b := []byte(name)
	masked := false
	for i := 0; i < len(b); i++ {
		if !lead(b[i]) || i+1 >= len(b) {
			continue
		}
		if encName == "GB18030" && b[i+1] >= 0x30 && b[i+1] <= 0x39 {
			i += 3 // a four-byte character: digits second and fourth
			continue
		}
		i++
		if b[i] == '\\' {
			b[i] = 0
			masked = true
		}
	}
	return string(b), masked
}

// dbcsUnmask restores what dbcsMask hid
func dbcsUnmask(s string, masked bool) string {
	if !masked {
		return s
	}
	return strings.ReplaceAll(s, "\x00", `\`)
}
