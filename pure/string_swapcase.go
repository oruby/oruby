// String#swapcase and String#swapcase!.
// Port of: mrbgems/mruby-string-ext/src/string.c (str_swapcase, str_swapcase_bang)

package pure

import (
	"unicode"
	"unicode/utf8"
)

// strSwapcase swaps the case of each letter: of every character in a UTF-8
// String, of the ASCII letters only with :ascii, in a binary String or where
// the bytes are not valid UTF-8, as CRuby does. "ß" becomes "SS", as its
// upcase does.
func (mrb *MrbState) strSwapcase(self Value, args []Value) ([]byte, error) {
	asciiOnly := false
	for _, a := range args {
		if !a.IsSym() {
			return nil, mrb.errorf(mrb.typeError, "no implicit conversion into Symbol")
		}
		switch mrb.Name(a.Sym()) {
		case "ascii":
			asciiOnly = true
		case "turkic", "lithuanian", "fold":
		default:
			return nil, mrb.errorf(mrb.argumentError, "invalid option: %s", mrb.inspectString(a))
		}
	}
	b := self.str().b
	if enc := mrb.GetIV(self, "@__enc"); !enc.IsNil() {
		switch enc.String() {
		case "ASCII-8BIT", "BINARY", "US-ASCII":
			asciiOnly = true
		}
	}
	out := make([]byte, 0, len(b))
	if asciiOnly || !utf8.Valid(b) {
		for _, c := range b {
			switch {
			case 'a' <= c && c <= 'z':
				c -= 'a' - 'A'
			case 'A' <= c && c <= 'Z':
				c += 'a' - 'A'
			}
			out = append(out, c)
		}
		return out, nil
	}
	for _, r := range string(b) {
		switch {
		case r == 'ß':
			out = append(out, "SS"...)
			continue
		case unicode.IsUpper(r):
			r = unicode.ToLower(r)
		case unicode.IsLower(r):
			r = unicode.ToUpper(r)
		case unicode.IsTitle(r):
			r = unicode.ToLower(r)
		}
		out = utf8.AppendRune(out, r)
	}
	return out, nil
}

func (mrb *MrbState) initStringSwapcase() {
	sc := mrb.stringClass
	mrb.DefineMethodV(sc, "swapcase", func(mrb *MrbState, self Value) Value {
		out, err := mrb.strSwapcase(self, mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		r := mrb.strValue(out)
		if enc := mrb.GetIV(self, "@__enc"); !enc.IsNil() {
			_ = mrb.SetIV(r, "@__enc", enc)
		}
		return r
	}, ArgsAny())
	mrb.DefineMethodV(sc, "swapcase!", func(mrb *MrbState, self Value) Value {
		if err := mrb.CheckFrozen(self); err != nil {
			return mrb.RaiseError(err)
		}
		out, err := mrb.strSwapcase(self, mrb.GetArgs())
		if err != nil {
			return mrb.RaiseError(err)
		}
		if string(out) == string(self.str().b) {
			return nilValue
		}
		self.str().b = out
		return self
	}, ArgsAny())
}
