package pure

import "testing"

// TestAotCapturedReader: a site calling a class_attribute reader (a bytecode
// method that calls a define_method of `{ value }`) reads the variable, sees
// writes to it, and goes back to an ordinary call when either method is
// redefined or shadowed.
func TestAotCapturedReader(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()
	if _, err := mrb.LoadIrepBytes(compile(t, `class Cap
  def attr; hidden_attr; end
  def other; hidden_attr; 1; end
end
class CapSub < Cap; end`, true)); err != nil {
		t.Fatal(err)
	}
	class := func(name string) *RClass { c, _ := resolveSnapshotOwner(mrb, name); return c }
	cls, sub := class("Cap"), class("CapSub")
	mid, hidden := mrb.Intern("attr"), mrb.Intern("hidden_attr")
	calls := 0
	var body AotFunc = func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, up *AotEnv) (Value, error) {
		calls++
		return up.R[2], nil
	}
	define := func(c *RClass, v Value) *AotEnv {
		env := mrb.AotNewEnv(4, nil)
		env.R[2] = v
		blk := mrb.AotBlockSig(body, nilValue, mrb.AotTopCtx(), env, false, AotSig{Known: true, Direct: true, Capture: 3})
		if _, err := mrb.FuncallArgv(c.Value(), mrb.Intern("define_method"), []Value{SymbolValue(hidden)}, blk.proc()); err != nil {
			t.Fatal(err)
		}
		if _, err := mrb.FuncallArgv(c.Value(), mrb.Intern("private"), []Value{SymbolValue(hidden)}, nil); err != nil {
			t.Fatal(err)
		}
		env.Done = true
		mrb.AotEnvRelease(env)
		return env
	}
	env := define(cls, IntValue(1))
	obj, _ := mrb.Funcall(sub.Value(), "new")
	mrb.GCRegister(obj)
	var site, direct AotIC
	read := func(want int64, captured bool) {
		t.Helper()
		v, err := mrb.AotCall0IC(nilValue, obj, mid, false, &site)
		if err != nil || v != IntValue(want) {
			t.Fatalf("read %v, %v, want %d", v, err, want)
		}
		if got := site.erbKind == erbAotCaptured; got != (captured && !callProfEnabled) {
			t.Fatalf("site reads the variable: %v, want %v", got, captured)
		}
	}
	read(1, true)
	if calls != 0 && !callProfEnabled {
		t.Fatal("the block ran")
	}
	env.R[2] = IntValue(2)
	mrb.FullGC()
	read(2, true)
	if _, err := mrb.AotCall0IC(nilValue, obj, hidden, false, &direct); err == nil {
		t.Fatal("a private reader answered a public call")
	}
	mrb.exc = nil
	if v, err := mrb.AotCall0IC(obj, obj, hidden, true, &direct); err != nil || v != IntValue(2) {
		t.Fatalf("self call: %v, %v", v, err)
	}
	if v, err := mrb.AotCall0IC(obj, obj, mrb.Intern("other"), false, &direct); err != nil || v != IntValue(1) {
		t.Fatalf("a longer body: %v, %v", v, err)
	}
	define(sub, IntValue(7)) // class_attribute's writer on a subclass
	read(7, true)
	mrb.DefineMethodV(sub, "hidden_attr", func(mrb *MrbState, self Value) Value { return IntValue(8) }, ArgsNone())
	read(8, false)
	mrb.DefineMethodV(sub, "attr", func(mrb *MrbState, self Value) Value { return IntValue(9) }, ArgsNone())
	read(9, false)
}

// TestAotDefineVMMethodFile: a method kept as bytecode names the bundle's
// file in __FILE__, whether or not its debug info has the old name.
func TestAotDefineVMMethodFile(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()
	for _, debug := range []string{"gems/x/lib/a.rb", ""} {
		ir := &Irep{Pool: []PoolValue{{Type: PoolStr, Str: []byte("gems/x/lib/a.rb")}, {Type: PoolStr, Str: []byte("other.rb")}}}
		if debug != "" {
			ir.Debug = &DebugInfo{Files: []DebugFile{{Filename: debug}}}
		}
		ir.Iseq = []byte{byte(OpNOP)}
		relocateVMMethod(ir, "/@orb/0/gems/x/lib/a.rb")
		if got := string(ir.Pool[0].Str); got != "/@orb/0/gems/x/lib/a.rb" {
			t.Errorf("debug name %q: __FILE__ is %s", debug, got)
		}
		if got := string(ir.Pool[1].Str); got != "other.rb" {
			t.Errorf("another string became %s", got)
		}
	}
}
