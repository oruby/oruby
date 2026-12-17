// Kernel.__oruby_prism_*: the backend of Ruby::Prism (lib/oruby/4.1.0/ruby/prism/oruby.rb)
// and so of Ripper (Prism's Ripper translation), as go-prism-serialize.c on cgo.
// Pure has no C parser: the eval compiler's child process (orubyc --eval-server,
// oruby-evalc), which links libmruby with Prism, answers (PrismParser). The
// Ruby library reads Prism's serialized output as on cgo.

package pure

import "errors"

// PrismParser is an EvalCompiler that can also run the Prism parser:
// op and arg as internal/evalserver.Prism.
type PrismParser interface {
	Prism(op, arg int, src, opts []byte) ([]byte, error)
}

// Prism ops (internal/evalserver)
const (
	prismSuccess = 4
	prismErrors  = 5
	prismQuery   = 6
	prismVersion = 7
)

var errNoPrism = errors.New("Prism needs the eval compiler process (ORUBY_EVAL_COMPILER)")

func (mrb *MrbState) prism(op, arg int, src, opts []byte) ([]byte, error) {
	p, ok := mrb.EvalCompiler().(PrismParser)
	if !ok {
		return nil, errNoPrism
	}
	return p.Prism(op, arg, src, opts)
}

func (mrb *MrbState) initPrism() {
	k := mrb.kernelModule
	call := func(op, arg int, src, opts Value) ([]byte, Value) {
		var s, o []byte
		if src.IsString() {
			s = src.Bytes()
		}
		if opts.IsString() {
			o = opts.Bytes()
		}
		out, err := mrb.prism(op, arg, s, o)
		if err != nil {
			return nil, mrb.Raise(mrb.runtimeError, "prism: "+err.Error())
		}
		return out, nilValue
	}
	mrb.DefineModuleFunctionV(k, "__oruby_prism_serialize", func(mrb *MrbState, _ Value) Value {
		a := mrb.GetArgs()
		out, exc := call(int(a[0].Int()), 0, a[1], a[2])
		if out == nil {
			return exc
		}
		return mrb.StrNewBinaryOwned(out) // Serialize::Loader checks it is binary
	}, ArgsReq(3))
	mrb.DefineModuleFunctionV(k, "__oruby_prism_success?", func(mrb *MrbState, _ Value) Value {
		a := mrb.GetArgs()
		out, exc := call(prismSuccess, 0, a[0], a[1])
		if out == nil {
			return exc
		}
		return BoolValue(len(out) > 0 && out[0] == 1)
	}, ArgsReq(2))
	mrb.DefineModuleFunctionV(k, "__oruby_prism_errors", func(mrb *MrbState, _ Value) Value {
		a := mrb.GetArgs()
		out, exc := call(prismErrors, int(a[2].Int()), a[0], a[1])
		if out == nil {
			return exc
		}
		if len(out) == 0 {
			return nilValue
		}
		return mrb.aryValue([]Value{IntValue(int64(int8(out[0]))), mrb.StrNewBytes(out[1:])})
	}, ArgsReq(3))
	mrb.DefineModuleFunctionV(k, "__oruby_prism_query", func(mrb *MrbState, _ Value) Value {
		a := mrb.GetArgs()
		out, exc := call(prismQuery, int(a[0].Int()), a[1], a[2])
		if out == nil {
			return exc
		}
		return IntValue(int64(int8(out[0])))
	}, ArgsReq(3))
	mrb.DefineModuleFunctionV(k, "__oruby_prism_version", func(mrb *MrbState, _ Value) Value {
		out, exc := call(prismVersion, 0, nilValue, nilValue)
		if out == nil {
			return exc
		}
		return mrb.StrNewBytes(out)
	}, ArgsNone())
}
