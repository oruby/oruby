package pure

import "testing"

func TestInternalCallShortcutsFollowOverrides(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	probe := mrb.Intern("respond_to?")
	obj := mrb.allocObject(mrb.objectClass)
	query := []Value{SymbolValue(mrb.Intern("dynamic_probe")), trueValue}
	if got, err := mrb.FuncallArgv(obj, probe, query, nil); err != nil || got.Truthy() {
		t.Fatalf("builtin respond_to_missing? returned %v, %v", got, err)
	}
	symbol := SymbolValue(mrb.Intern("token"))
	if got, err := mrb.ToS(symbol); err != nil || got != "token" {
		t.Fatalf("builtin Symbol#to_s returned %q, %v", got, err)
	}
	text := mrb.StrNew("é")
	if got := mrb.Call(text, "bytesize"); got.Int() != 2 {
		t.Fatalf("builtin String#bytesize returned %v", got)
	}
	if _, err := mrb.LoadIrepBytes(compile(t, `
class Object
  private
  def respond_to_missing?(name, all)
    name == :dynamic_probe && all
  end
end
class Symbol
  def to_s; "override"; end
end
class String
  def bytesize; 19; end
end
`, false)); err != nil {
		t.Fatal(err)
	}
	if got, err := mrb.FuncallArgv(obj, probe, query, nil); err != nil || !got.Truthy() {
		t.Fatalf("private respond_to_missing? override returned %v, %v", got, err)
	}
	if got, err := mrb.ToS(symbol); err != nil || got != "override" {
		t.Fatalf("Symbol#to_s override returned %q, %v", got, err)
	}
	if got := mrb.Call(text, "bytesize"); got.Int() != 19 {
		t.Fatalf("String#bytesize override returned %v", got)
	}
}

func TestGoEqualityPropagatesRaisedError(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	cls := mrb.DefineClass("GoEqualityRaises", mrb.objectClass)
	mrb.DefineMethodV(cls, "==", func(mrb *MrbState, _ Value) Value {
		return mrb.Raise(mrb.runtimeError, "Go equality failure")
	}, ArgsReq(1))
	if _, err := mrb.eqValue(mrb.allocObject(cls), nilValue); err == nil {
		t.Fatal("Go == exception was lost")
	}
}
