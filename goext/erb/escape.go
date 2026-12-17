// Package erb is the erb gem's C extension erb/escape
// (ERB::Escape.html_escape) in Go, for builds that cannot compile C
// extensions (oruby build --runtime=pure). The gem's Ruby code is used as
// is: ERB::Util includes ERB::Escape when erb/escape loads.
package erb

import rt "github.com/oruby/oruby/rt"

func init() {
	rt.LazyGem("erb/escape", initEscape)
}

func initEscape(mrb *rt.MrbState) any {
	erbClass := mrb.DefineClass("ERB", mrb.ObjectClass())
	mrb.DefineModuleUnder(erbClass, "Escape").DefineModuleFunction("html_escape", htmlEscape, mrb.ArgsReq(1))
	return nil
}

// htmlEscape is erb_escape_html (erb 6.0.7 ext/erb/escape/escape.c): a
// non-String argument goes through #to_s; the same String comes back when
// nothing needs escaping, otherwise a new String in the same encoding.
func htmlEscape(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	args := mrb.GetArgs()
	if args.Len() != 1 {
		return mrb.Raisef(mrb.EArgumentError(), "wrong number of arguments (given %d, expected 1)", args.Len())
	}
	s := args.Item(0)
	if !s.IsString() {
		v, err := rt.Funcall(mrb, s, "to_s")
		if err != nil {
			return mrb.RaiseError(err)
		}
		if !v.IsString() {
			name := mrb.ClassName(mrb.ObjClass(s))
			return mrb.Raisef(mrb.ETypeError(), "can't convert %s into String (%s#to_s gives %s)",
				name, name, mrb.ClassName(mrb.ObjClass(v)))
		}
		s = v
	}
	if v, done, err := escapeNonASCIICompatible(mrb, s); err != nil {
		return mrb.RaiseError(err)
	} else if done {
		return v
	}
	out := escapeHTML(s.Bytes())
	if out == nil {
		return s
	}
	v := mrb.BytesValue(out)
	if err := copyEncoding(mrb, s, v); err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

// htmlEscapes is html_escape_table: the five characters erb escapes.
var htmlEscapes = [256]string{
	'\'': "&#39;",
	'&':  "&amp;",
	'"':  "&quot;",
	'<':  "&lt;",
	'>':  "&gt;",
}

// escapeHTML returns b escaped, or nil when b has nothing to escape.
func escapeHTML(b []byte) []byte {
	i := 0
	for i < len(b) && htmlEscapes[b[i]] == "" {
		i++
	}
	if i == len(b) {
		return nil
	}
	out := make([]byte, 0, len(b)+len(b)/4+8)
	out = append(out, b[:i]...)
	for ; i < len(b); i++ {
		if e := htmlEscapes[b[i]]; e != "" {
			out = append(out, e...)
		} else {
			out = append(out, b[i])
		}
	}
	return out
}
