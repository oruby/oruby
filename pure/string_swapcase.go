// String#swapcase and String#swapcase!.
// Port of: mrbgems/mruby-string-ext/src/string.c (str_swapcase, str_swapcase_bang)

package pure

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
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
	b := self.str().bytes()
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
		if string(out) == string(self.str().bytes()) {
			return nilValue
		}
		mrb.strSetOwned(mrb.str(self), out)
		return self
	}, ArgsAny())
}

// strCaseOpts is upcase or downcase with options, as MRI's
// rb_str_check_case_options: :ascii maps the ASCII letters only, :fold (for
// downcase only) folds case fully ("ß" to "ss"), :turkic uses Turkish
// dotted and dotless i; :lithuanian changes nothing here.
func (mrb *MrbState) strCaseOpts(self Value, args []Value, upper bool) ([]byte, error) {
	asciiOnly, fold, turkic := false, false, false
	if len(args) > 2 {
		return nil, mrb.errorf(mrb.argumentError, "too many options")
	}
	for _, a := range args {
		if !a.IsSym() {
			return nil, mrb.errorf(mrb.typeError, "no implicit conversion of %s into Symbol", mrb.typeNameForError(a))
		}
		switch mrb.Name(a.Sym()) {
		case "ascii":
			asciiOnly = true
		case "fold":
			if upper {
				return nil, mrb.errorf(mrb.argumentError, "option :fold only allowed for downcasing")
			}
			fold = true
		case "turkic":
			turkic = true
		case "lithuanian":
		default:
			return nil, mrb.errorf(mrb.argumentError, "invalid option")
		}
	}
	b := self.str().bytes()
	if asciiOnly || !utf8.Valid(b) {
		out := make([]byte, len(b))
		for i, c := range b {
			switch {
			case upper && 'a' <= c && c <= 'z':
				c -= 'a' - 'A'
			case !upper && 'A' <= c && c <= 'Z':
				c += 'a' - 'A'
			}
			out[i] = c
		}
		return out, nil
	}
	switch {
	case fold:
		return []byte(cases.Fold().String(string(b))), nil
	case turkic && upper:
		return []byte(cases.Upper(language.Turkish).String(string(b))), nil
	case turkic:
		return []byte(cases.Lower(language.Turkish).String(string(b))), nil
	case upper:
		return []byte(strings.ToUpper(string(b))), nil
	}
	return []byte(strings.ToLower(string(b))), nil
}

// strCaseOptsBang is upcase! or downcase! with options: nil when nothing
// changed.
func (mrb *MrbState) strCaseOptsBang(self Value, args []Value, upper bool) Value {
	out, err := mrb.strCaseOpts(self, args, upper)
	if err != nil {
		return mrb.RaiseError(err)
	}
	rs := mrb.str(self)
	if string(out) == string(mrb.strBytes(rs)) {
		return nilValue
	}
	mrb.strSetOwned(rs, out)
	return self
}
