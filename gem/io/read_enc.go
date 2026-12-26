package io

import (
	"bytes"
	"strings"

	rt "github.com/oruby/oruby/rt"
)

// ReadEnc is what a read's mode and encoding options say of the text it
// gives. The class methods (IO.read, foreach, readlines) need it on pure:
// with cgo, core_ext's Ruby labels what they return.
type ReadEnc struct {
	ext, internal rt.Value // Nil: UTF-8, no conversion
	bom           bool     // "BOM|": a UTF-8 byte order mark is skipped
	text          textBits // Windows text mode (textmode.go)
}

// ReadEncOf reads the mode:, binmode:, encoding:, external_encoding: and
// internal_encoding: options in opts (Nil or a Hash).
func ReadEncOf(mrb *rt.MrbState, opts rt.Value) (ReadEnc, error) {
	r := ReadEnc{ext: rt.Nil, internal: rt.Nil}
	if TextMode {
		r.text = textModeOf(mrb, rt.Nil, opts)
	}
	if !rt.Pure || opts.Type() != rt.MrbTTHash {
		return r, nil
	}
	opt := func(name string) rt.Value {
		return mrb.HashFetch(opts, mrb.SymbolValue(mrb.Intern(name)), mrb.NilValue())
	}
	var err error
	find := func(v rt.Value) rt.Value {
		if !v.IsString() || err != nil {
			return v
		}
		name := v.String()
		if len(name) >= 4 && strings.EqualFold(name[:4], "BOM|") {
			name, r.bom = name[4:], true
		}
		if name == "" || name == "-" {
			return rt.Nil
		}
		var e rt.Value
		e, err = rt.Funcall(mrb, mrb.EncodingClass().Value(), "find", mrb.StrNew(name))
		return e
	}
	spec := func(s string) {
		ext, internal, _ := strings.Cut(s, ":")
		r.ext, r.internal = find(mrb.StrNew(ext).Value()), find(mrb.StrNew(internal).Value())
	}
	binary := opt("binmode").Bool()
	if mode := opt("mode"); mode.IsString() {
		access, codes, ok := strings.Cut(mode.String(), ":")
		binary = binary || strings.Contains(access, "b")
		if ok {
			spec(codes)
		}
	}
	if enc := opt("encoding"); enc.IsString() {
		spec(enc.String())
	} else if !enc.IsNil() {
		r.ext = enc
	}
	if v := opt("external_encoding"); !v.IsNil() {
		r.ext = find(v)
	}
	if v := opt("internal_encoding"); !v.IsNil() {
		r.internal = find(v)
	}
	if binary && r.ext.IsNil() {
		r.ext = rt.ConstGet(mrb, mrb.EncodingClass(), mrb.Intern("BINARY"))
	}
	return r, err
}

// Label gives the stream self r's encodings (IO.popen on pure).
func (r ReadEnc) Label(mrb *rt.MrbState, self rt.Value) {
	rt.SetIV(mrb, self, "@external_encoding", r.ext)
	rt.SetIV(mrb, self, "@internal_encoding", r.internal)
}

// SkipBOM is b without the byte order mark r asks to skip.
func (r ReadEnc) SkipBOM(b []byte) []byte {
	if r.bom {
		return bytes.TrimPrefix(b, []byte("\uFEFF"))
	}
	return b
}

// Apply gives text its encoding, converted to the internal one.
func (r ReadEnc) Apply(mrb *rt.MrbState, text rt.Value) (rt.Value, error) {
	if !r.ext.IsNil() {
		if _, err := rt.Funcall(mrb, text, "force_encoding", r.ext); err != nil {
			return text, err
		}
	}
	if !r.internal.IsNil() {
		return rt.Funcall(mrb, text, "encode", r.internal)
	}
	return text, nil
}
