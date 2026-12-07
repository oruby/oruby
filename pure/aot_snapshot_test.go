package pure

import "testing"

func TestInstallSnapshotMethodRejectsStaleBody(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	original := compile(t, `
class SnapshotField
  def custom_type = "J"
  def jsonb? = custom_type == "J"
end
`, true)
	if _, err := mrb.LoadIrepBytes(original); err != nil {
		t.Fatal(err)
	}
	class := mrb.ClassGet("SnapshotField")
	name := mrb.Intern("jsonb?")
	customType := mrb.Intern("custom_type")
	live, _ := mrb.FindMethod(class, name)
	image := DumpIrep(mrb, live.Proc.Irep(), DumpDebugInfo, "")
	calls := 0
	fn := func(mrb *MrbState, self Value, _ []Value, _ Value, _ *AotCtx, _ *AotEnv) (Value, error) {
		calls++
		v, err := mrb.Funcall(self, "custom_type")
		return BoolValue(v.String() == "J"), err
	}
	if ok, err := mrb.AotInstallSnapshotMethod(class, name, image, fn); err != nil || ok {
		t.Fatalf("method with a non-allowed send was installed: %v, %v", ok, err)
	}
	if ok, err := mrb.AotInstallSnapshotMethod(class, name, image, fn, customType); err != nil || !ok {
		t.Fatalf("install matching snapshot: %v, %v", ok, err)
	}
	obj, err := mrb.Funcall(class.Value(), "new")
	if err != nil {
		t.Fatal(err)
	}
	value, err := mrb.Funcall(obj, "jsonb?")
	if err != nil || !value.IsTrue() || calls != 1 {
		t.Fatalf("compiled method returned %v, %v after %d calls", value, err, calls)
	}
	if _, err := mrb.Funcall(obj, "jsonb?", IntValue(1)); err == nil {
		t.Fatal("compiled method accepted a positional argument")
	}
	updatedDependency := compile(t, `class SnapshotField; def custom_type = "D"; end`, false)
	if _, err := mrb.LoadIrepBytes(updatedDependency); err != nil {
		t.Fatal(err)
	}
	value, err = mrb.Funcall(obj, "jsonb?")
	if err != nil || value.Bool() || calls != 2 {
		t.Fatalf("updated dependency returned %v, %v after %d compiled calls", value, err, calls)
	}
	redefined := compile(t, "class SnapshotField; def jsonb? = :redefined; end", false)
	if _, err := mrb.LoadIrepBytes(redefined); err != nil {
		t.Fatal(err)
	}
	if ok, err := mrb.AotInstallSnapshotMethod(class, name, image, fn, customType); err != nil || ok {
		t.Fatalf("installed a stale snapshot: %v, %v", ok, err)
	}
	value, err = mrb.Funcall(obj, "jsonb?")
	if err != nil || !value.IsSym() || mrb.Name(value.Sym()) != "redefined" || calls != 2 {
		t.Fatalf("redefined method returned %v, %v after %d compiled calls", value, err, calls)
	}
}
