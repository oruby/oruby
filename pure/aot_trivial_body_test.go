package pure

import "testing"

// TestAotTrivialBody: a compiled method's recorded body shape answers the
// erb idiom checks as its bytecode would; a Ruby redefinition answers by
// its own body.
func TestAotTrivialBody(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()
	cx := mrb.AotTopCtx()
	var fn AotFunc = func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, env *AotEnv) (Value, error) {
		return falseValue, nil
	}
	cls := mrb.DefineClass("TrivialBody", mrb.objectClass)
	iv := mrb.Intern("@html_unsafe")
	def := func(name string, body uint8) Method {
		mrb.AotDefineMethodSig(cls.Value(), mrb.Intern(name), cx, false, fn, AotSig{Known: true, Body: body, BodyIV: "@html_unsafe"})
		m, _ := mrb.FindMethod(cls, mrb.Intern(name))
		return m
	}
	if m := def("f?", AotBodyFalse); !methodReturnsConstBool(m, false) || methodReturnsConstBool(m, true) || methodReturnsSelf(m) {
		t.Fatal("AotBodyFalse")
	}
	if m := def("t?", AotBodyTrue); !methodReturnsConstBool(m, true) || methodReturnsConstBool(m, false) {
		t.Fatal("AotBodyTrue")
	}
	if m := def("to_s", AotBodySelf); !methodReturnsSelf(m) {
		t.Fatal("AotBodySelf")
	}
	if m := def("h?", AotBodyIvarNil); func() bool { s, ok := methodReturnsIvarNil(m, mrb.Intern("nil?")); return !ok || s != iv }() {
		t.Fatal("AotBodyIvarNil")
	}
	if m := def("n?", AotBodyNone); methodReturnsConstBool(m, false) || methodReturnsSelf(m) {
		t.Fatal("AotBodyNone counts as trivial")
	}
	mrb.DefineMethodV(cls, "f?", func(mrb *MrbState, self Value) Value { return IntValue(1) }, ArgsNone())
	if m, _ := mrb.FindMethod(cls, mrb.Intern("f?")); methodReturnsConstBool(m, false) {
		t.Fatal("a redefinition kept the compiled shape")
	}
}
