// RString.
// Port of: src/string.c, include/mruby/string.h

package pure

import (
	"strconv"
	"strings"
)

// RString is a String: mutable bytes plus flags (struct RString). Encoding
// is UTF-8 unless the binary flag is set.
type RString struct {
	RBasic
	b []byte
}

func (s *RString) Value() Value { return objValue(&s.RBasic) }

// StrNew makes a String (mrb_str_new_cstr).
func (mrb *MrbState) StrNew(s string) Value { return mrb.strValue([]byte(s)) }

// StrNewBytes makes a String from a copy of b (mrb_str_new).
func (mrb *MrbState) StrNewBytes(b []byte) Value {
	return mrb.strValue(append([]byte(nil), b...))
}

// strValue makes a String owning b.
func (mrb *MrbState) strValue(b []byte) Value {
	s := &RString{b: b}
	s.tt, s.c = MrbTTString, mrb.stringClass
	return s.Value()
}

// StrInspect quotes a string as String#inspect does.
func StrInspect(b []byte) string {
	var sb strings.Builder
	sb.WriteByte('"')
	s := string(b)
	for i, r := range s {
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
		case 0x1b:
			sb.WriteString(`\e`)
		case '#':
			if i+1 < len(s) && (s[i+1] == '{' || s[i+1] == '$' || s[i+1] == '@') {
				sb.WriteString(`\#`)
			} else {
				sb.WriteByte('#')
			}
		default:
			if r == 0xFFFD && i < len(s) && s[i] != 0xEF {
				sb.WriteString(`\x` + strings.ToUpper(strconv.FormatUint(uint64(s[i]), 16)))
			} else if r < 0x20 || r == 0x7f {
				sb.WriteString(`\x` + strings.ToUpper(strconv.FormatUint(uint64(r), 16)))
			} else {
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}
