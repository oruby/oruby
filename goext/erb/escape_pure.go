//go:build oruby_pure

package erb

import rt "github.com/oruby/oruby/rt"

// escapeNonASCIICompatible: pure Strings are UTF-8 or binary, both ASCII
// compatible, so the byte table always applies.
func escapeNonASCIICompatible(*rt.MrbState, rt.Value) (rt.Value, bool, error) {
	var zero rt.Value
	return zero, false, nil
}

// copyEncoding gives dst the encoding of src (a new String is UTF-8).
func copyEncoding(mrb *rt.MrbState, src, dst rt.Value) error {
	if !rt.StrBinary(src) {
		return nil
	}
	_, err := rt.Funcall(mrb, dst, "force_encoding", mrb.StrNew("BINARY"))
	return err
}
