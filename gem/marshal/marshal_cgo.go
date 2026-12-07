//go:build !oruby_pure

package marshal

import rt "github.com/oruby/oruby/rt"

func loadedString(mrb *rt.MrbState, data []byte) rt.Value {
	return mrb.BytesValue(data)
}

func initMarshalRuby(mrb *rt.MrbState, _ rt.RClass) {
	if _, err := mrb.Eval(marshalRuby); err != nil {
		panic(err)
	}
}

const marshalRuby = `
  module Marshal
    class << self
      def load(source, proc = nil, freeze: false)
        __oruby_load(source, proc, freeze)
      end
      alias restore load

      # a Struct or Data filled as MRI's rb_struct_initialize does: with its
      # base initialize, not one the class defines
      def __oruby_init_struct(obj, values)
        if defined?(::Data) && ::Data === obj
          ::Data.instance_method(:initialize).bind_call(obj, **obj.class.members.zip(values).to_h)
        elsif obj.class.respond_to?(:keyword_init?) && obj.class.keyword_init?
          ::Struct.instance_method(:initialize).bind_call(obj, **obj.class.members.zip(values).to_h)
        else
          ::Struct.instance_method(:initialize).bind_call(obj, *values)
        end
        obj
      end

      def __oruby_new_regexp(klass, source, options)
        obj = klass.allocate
        ::Regexp.instance_method(:initialize).bind_call(obj, source, options)
        obj
      end
    end
  end
`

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
