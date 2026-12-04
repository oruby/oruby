package main

import (
	"bytes"

	"github.com/oruby/oruby"
)

func init() {
	oruby.LazyGem("ibis/snapshot", func(mrb *oruby.MrbState) interface{} {
		snapshot := mrb.DefineModule("IbisSnapshot")
		mrb.DefineClassMethodV(snapshot, "method_body", ibisMethodBody, oruby.ArgsReq(1))
		mrb.DefineClassMethodV(snapshot, "class_object?", func(mrb *oruby.MrbState, _ oruby.Value) oruby.Value {
			return mrb.BoolValue(mrb.GetArgsFirst().Type() == oruby.MrbTTClass)
		}, oruby.ArgsReq(1))
		return nil
	})
}

// ibisMethodBody returns the RITE image and whether the method closes over
// an environment. Runtime-provided methods without source stay in the runtime.
func ibisMethodBody(mrb *oruby.MrbState, _ oruby.Value) oruby.Value {
	method := mrb.GetArgsFirst()
	if !mrb.ObjIsKindOf(method, mrb.Class("UnboundMethod")) {
		return mrb.Raise(mrb.ETypeError(), "expected an UnboundMethod")
	}
	source, err := mrb.Funcall(method, mrb.Intern("source_location"))
	if err != nil {
		return mrb.RaiseError(err)
	}
	if source.IsNil() {
		return mrb.NilValue()
	}
	val := mrb.IVGet(method, oruby.Sym__proc)
	if val.Type() != oruby.MrbTTProc {
		return mrb.NilValue()
	}
	proc := mrb.RProc(val)
	for !proc.IsNil() && proc.IsAlias() {
		proc = proc.Upper()
	}
	if proc.IsNil() {
		return mrb.NilValue()
	}
	irep := proc.IRep()
	if irep.IsNil() {
		return mrb.NilValue()
	}
	var buf bytes.Buffer
	if _, err := mrb.DumpIrep(irep, oruby.MrbDumpDebugInfo, &buf); err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.AryNewFromValues(mrb.BytesValue(buf.Bytes()), mrb.BoolValue(proc.HasEnv())).Value()
}
