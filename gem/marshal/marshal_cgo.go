//go:build !oruby_pure

package marshal

import (
	_ "embed"

	"github.com/oruby/oruby/gem/rb"
	rt "github.com/oruby/oruby/rt"
)

func loadedString(mrb *rt.MrbState, data []byte) rt.Value {
	return mrb.BytesValue(data)
}

func initMarshalRuby(mrb *rt.MrbState, _ rt.RClass) {
	rb.LoadRuby(mrb, "<internal:marshal>", marshalRuby)
}

//go:embed marshal.rb
var marshalRuby []byte

// forceEncodingCall runs String#force_encoding on v (see marshal_pure.go).
func forceEncodingCall(mrb *rt.MrbState, v rt.Value, mid rt.MrbSym, enc rt.Value) error {
	_, err := mrb.Funcall(v, mid, mrb.StrNew(enc.String()))
	return err
}

// hashSet writes a Hash entry through the runtime primitive, as MRI's
// marshal does with rb_hash_aset.
func hashSet(mrb *rt.MrbState, h, k, v rt.Value) {
	mrb.HashSet(h, k, v)
}
