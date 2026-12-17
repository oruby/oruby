//go:build !oruby_pure

package erb

import rt "github.com/oruby/oruby/rt"

// escapeNonASCIICompatible escapes a String whose encoding is not ASCII
// compatible (UTF-16, UTF-32) with CGI.escapeHTML, as erb's C extension
// does; done is false for the others.
func escapeNonASCIICompatible(mrb *rt.MrbState, s rt.Value) (rt.Value, bool, error) {
	enc, err := rt.Funcall(mrb, s, "encoding")
	if err != nil {
		return rt.Value{}, false, err
	}
	ok, err := rt.Funcall(mrb, enc, "ascii_compatible?")
	if err != nil || ok.Bool() {
		return rt.Value{}, false, err
	}
	v, err := rt.Funcall(mrb, mrb.ClassGet("CGI").Value(), "escapeHTML", s)
	return v, err == nil, err
}

// copyEncoding gives dst the encoding of src.
func copyEncoding(mrb *rt.MrbState, src, dst rt.Value) error {
	enc, err := rt.Funcall(mrb, src, "encoding")
	if err != nil {
		return err
	}
	_, err = rt.Funcall(mrb, dst, "force_encoding", enc)
	return err
}
