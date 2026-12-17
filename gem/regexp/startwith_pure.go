//go:build oruby_pure

package regexp

import (
	"bytes"

	"github.com/oruby/oruby/pure"
	rt "github.com/oruby/oruby/rt"
)

// installStartWith puts a Go String#start_with? in front of string_ext.rb's
// (kept as __re_slow_start_with?): UTF-8 and ASCII strings, the case Rails
// sends thousands of times per request, are answered here, Regexp prefixes
// included; binary and other encodings go to the Ruby.
func installStartWith(mrb *rt.MrbState) {
	str := mrb.StringClass()
	str.DefineAlias("__re_slow_start_with?", "start_with?")
	slow := mrb.Intern("__re_slow_start_with?")
	str.DefineMethod("start_with?", func(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
		args := mrb.GetArgs()
		if pure.StrBinary(self) {
			return startWithSlow(mrb, self, slow, args)
		}
		s := self.Bytes()
		for i, a := range args {
			if a.Type() == rt.MrbTTCData {
				if re, ok := mrb.Data(a).(*Regexp); ok {
					matched, exc := startWithRegexp(mrb, self, re, a)
					if exc != nil || matched {
						if exc != nil {
							return exc
						}
						return rt.True
					}
					continue
				}
			}
			if a.Type() != rt.MrbTTString {
				v, exc := implicitStr(mrb, a)
				if exc != nil {
					return exc
				}
				a = v
			}
			if pure.StrBinary(a) {
				rest := append([]rt.Value{a}, args[i+1:]...)
				return startWithSlow(mrb, self, slow, rest)
			}
			p := a.Bytes()
			// a prefix that ends inside a character does not count
			if bytes.HasPrefix(s, p) && (len(p) == len(s) || s[len(p)]&0xC0 != 0x80) {
				return rt.True
			}
		}
		return rt.False
	}, mrb.ArgsAny())
}

// startWithRegexp matches re at the start of self, leaving $~ as MRI's
// rb_reg_start_with_p does: the match, or nil.
// A raised error comes back as exc.
func startWithRegexp(mrb *rt.MrbState, self rt.Value, re *Regexp, reValue rt.Value) (bool, rt.MrbValue) {
	enc, ok := matchEncoding(mrb, reValue, self)
	if !ok {
		return false, mrb.Exc().Value()
	}
	result, ret, ok := matchLazy(mrb, pendingMatch{re: re, s: mrb.String(self), regexp: reValue, hasRegexp: true}, 0, enc)
	if !ok {
		return false, ret
	}
	if len(result) == 0 {
		return false, nil
	}
	if result[0] != 0 {
		setLastMatch(mrb, mrb.NilValue())
		return false, nil
	}
	return true, nil
}

func startWithSlow(mrb *rt.MrbState, self rt.Value, slow rt.MrbSym, args []rt.Value) rt.MrbValue {
	v, err := mrb.FuncallArgv(self, slow, args, nil)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}
