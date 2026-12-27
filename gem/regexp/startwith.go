package regexp

import rt "github.com/oruby/oruby/rt"

// startWithRegexp matches re at the start of self, leaving $~ as MRI's
// rb_reg_start_with_p does: the match, or nil.
// A raised error comes back as exc.
func startWithRegexp(mrb *rt.MrbState, self rt.Value, re *Regexp, reValue rt.Value) (bool, rt.MrbValue) {
	enc, ok := matchEncoding(mrb, reValue, self)
	if !ok {
		return false, mrb.Exc().Value()
	}
	result, ret, ok := matchLazy(mrb, pendingMatch{re: re, s: mrb.String(self), regexp: reValue, hasRegexp: true, here: true}, 0, enc)
	if !ok {
		return false, ret
	}
	return len(result) > 0, nil // group 0 may begin later, after a \K
}

// regexpStartsString is Regexp#__starts?(str), for string_ext.rb's
// String#start_with?.
func regexpStartsString(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	ok, exc := startWithRegexp(mrb, mrb.GetArgsFirst(), regexpOf(mrb, self), self)
	if exc != nil {
		return exc
	}
	return mrb.BoolValue(ok)
}
