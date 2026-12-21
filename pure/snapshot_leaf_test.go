package pure

import "testing"

func TestSnapshotLeafPreservesRubyDefinition(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	load := func(src string) Value {
		t.Helper()
		v, err := mrb.LoadIrepBytes(compile(t, src, true))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	load(`
module SnapshotFixture
  class Item
    def enabled? = true
    def uncompiled? = enabled?
  end
end
$item = SnapshotFixture::Item.new
$old = $item.method(:enabled?)
`)
	name := mrb.Intern("enabled?")
	class := mrb.ClassGetUnder(mrb.ClassGet("SnapshotFixture"), "Item")
	original, _ := mrb.FindMethod(class, name)
	captured := DumpIrep(mrb, original.Proc.Irep(), DumpDebugInfo, "")
	unsupported, _ := mrb.FindMethod(class, mrb.Intern("uncompiled?"))
	unsupportedBody := DumpIrep(mrb, unsupported.Proc.Irep(), DumpDebugInfo, "")
	calls := 0
	run := func(mrb *MrbState, _ Value, _ []Value, _ Value, _ *AotCtx, _ *AotEnv) (Value, error) {
		calls++
		return mrb.TrueValue(), nil
	}
	if installed, err := mrb.AotAttachSnapshotLeaf("SnapshotFixture::Item", "uncompiled?", unsupportedBody, run); err != nil || installed {
		t.Fatalf("unsupported body: %v, %v", installed, err)
	}
	if installed, err := mrb.AotAttachSnapshotLeaf("SnapshotFixture::Item", "enabled?", captured, run); err != nil || !installed {
		t.Fatalf("matching body: %v, %v", installed, err)
	}
	if current, _ := mrb.FindMethod(class, name); current.Proc != original.Proc {
		t.Fatal("Ruby method was replaced")
	}
	load(`
fresh = $item.method(:enabled?)
raise "source location changed" unless fresh.source_location == $old.source_location
raise "wrong result" unless $item.enabled? && $old.call
begin
  $item.enabled?(1)
  raise "accepted unexpected argument"
rescue ArgumentError
end
class SnapshotFixture::Item
  def enabled? = false
end
raise "redefinition ignored" if $item.enabled?
raise "method object lost original body" unless $old.call
`)
	if calls != 3 {
		t.Fatalf("generated body ran %d times, want 3", calls)
	}
	if installed, err := mrb.AotAttachSnapshotLeaf("SnapshotFixture::Item", "enabled?", captured, run); err != nil || installed {
		t.Fatalf("stale body: %v, %v", installed, err)
	}
}

func TestSnapshotGeneralMethod(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	load := func(src string) Value {
		t.Helper()
		v, err := mrb.LoadIrepBytes(compile(t, src, true))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	load(`
module SnapshotGen
  class Calc
    def compute(x, y = 10)
      if x > 0
        x + y
      else
        helper(y)
      end
    end
    private
    def helper(v)
      v * 2
    end
  end
end
$calc = SnapshotGen::Calc.new
`)
	cls := mrb.ClassGetUnder(mrb.ClassGet("SnapshotGen"), "Calc")
	origPub, _ := mrb.FindMethod(cls, mrb.Intern("compute"))
	origPriv, _ := mrb.FindMethod(cls, mrb.Intern("helper"))
	pubBytes := DumpIrep(mrb, origPub.Proc.Irep(), DumpDebugInfo, "")
	privBytes := DumpIrep(mrb, origPriv.Proc.Irep(), DumpDebugInfo, "")

	pubCalls := 0
	pubRun := func(mrb *MrbState, self Value, args []Value, _ Value, _ *AotCtx, _ *AotEnv) (Value, error) {
		pubCalls++
		x := args[0].Int()
		y := int64(10)
		if len(args) > 1 {
			y = args[1].Int()
		}
		if x > 0 {
			return IntValue(x + y), nil
		}
		return mrb.Funcall(self, "helper", IntValue(y))
	}
	privCalls := 0
	privRun := func(mrb *MrbState, _ Value, args []Value, _ Value, _ *AotCtx, _ *AotEnv) (Value, error) {
		privCalls++
		return IntValue(args[0].Int() * 2), nil
	}

	if ok, err := mrb.AotAttachSnapshotMethod("SnapshotGen::Calc", "compute", pubBytes, pubRun); err != nil || !ok {
		t.Fatalf("attach compute: %v, %v", ok, err)
	}
	if ok, err := mrb.AotAttachSnapshotMethod("SnapshotGen::Calc", "helper", privBytes, privRun); err != nil || !ok {
		t.Fatalf("attach helper: %v, %v", ok, err)
	}

	v := load(`[$calc.compute(3), $calc.compute(-1, 7), $calc.respond_to?(:helper), $calc.respond_to?(:helper, true)]`)
	ary := v.Array()
	if ary[0].Int() != 13 || ary[1].Int() != 14 || ary[2].Bool() || !ary[3].Bool() {
		t.Fatalf("unexpected results: %v %v %v %v", ary[0].Int(), ary[1].Int(), ary[2].Bool(), ary[3].Bool())
	}
	if pubCalls != 2 || privCalls != 1 {
		t.Fatalf("call counts: pub=%d priv=%d, want 2, 1", pubCalls, privCalls)
	}

	// Redefinition replaces the attached AOT method cleanly.
	load(`
class SnapshotGen::Calc
  def compute(x, y = 10)
    99
  end
end
`)
	if got := load(`$calc.compute(1)`).Int(); got != 99 {
		t.Fatalf("after redefinition: got %d, want 99", got)
	}
}

func TestSnapshotSingletonMethod(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	load := func(src string) Value {
		t.Helper()
		v, err := mrb.LoadIrepBytes(compile(t, src, true))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	load(`
module SnapshotSing
  def self.add(a, b)
    a + b
  end
end
`)
	mod := mrb.ClassGet("SnapshotSing")
	sc, err := mrb.SingletonClass(mod.Value())
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := mrb.FindMethod(sc, mrb.Intern("add"))
	captured := DumpIrep(mrb, orig.Proc.Irep(), DumpDebugInfo, "")

	calls := 0
	run := func(mrb *MrbState, _ Value, args []Value, _ Value, _ *AotCtx, _ *AotEnv) (Value, error) {
		calls++
		return IntValue(args[0].Int() + args[1].Int()), nil
	}
	if ok, err := mrb.AotAttachSnapshotSingletonMethod("SnapshotSing", "add", captured, run); err != nil || !ok {
		t.Fatalf("attach singleton: %v, %v", ok, err)
	}
	if got := load(`SnapshotSing.add(4, 5)`).Int(); got != 9 || calls != 1 {
		t.Fatalf("got %d (calls=%d), want 9 (calls=1)", got, calls)
	}
	load(`
module SnapshotSing
  def self.add(a, b)
    a * b
  end
end
`)
	if got := load(`SnapshotSing.add(4, 5)`).Int(); got != 20 || calls != 1 {
		t.Fatalf("after redefinition: got %d (calls=%d), want 20 (calls=1)", got, calls)
	}
}

func TestSnapshotTopLevelModule(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	_, err := mrb.LoadIrepBytes(compile(t, `
module SnapshotLocale
end
class SnapshotUsesLocale
  def locale_module = SnapshotLocale
end
class SnapshotShadowsLocale
  module SnapshotLocale
  end
  def locale_module = SnapshotLocale
end
`, true))
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		class string
		want  bool
	}{
		{"SnapshotUsesLocale", true},
		{"SnapshotShadowsLocale", false},
	} {
		method, _ := mrb.FindMethod(mrb.ClassGet(tt.class), mrb.Intern("locale_module"))
		if got := snapshotTopLevelConstant(mrb, method.Proc, mrb.Intern("SnapshotLocale")); got != tt.want {
			t.Fatalf("%s: resolved top-level module = %v", tt.class, got)
		}
	}
}
