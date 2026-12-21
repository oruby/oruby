package pure

import "testing"

// Kernel#clone leaves an empty singleton class (made by instance_exec)
// behind, so clones share their class as in MRI; one with a method is copied.
func TestCloneSkipsEmptySingleton(t *testing.T) {
	bin := compile(t, `
class Rel; end
$r = Rel.new
$r.instance_exec { }
$c = $r.clone
$s = Rel.new
$s.instance_exec { def x = 1 }
$d = $s.clone
`, true)
	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatal(err)
	}
	cls := func(name string) *RClass { return mrb.basicClass(mrb.GVGet(mrb.Intern(name)).basic()) }
	if c := cls("$r"); c.tt != MrbTTSClass {
		t.Fatalf("instance_exec made no singleton class (%v): test premise gone", c.tt)
	}
	if c := cls("$c"); c.tt == MrbTTSClass {
		t.Errorf("clone copied an empty singleton class")
	}
	if c := cls("$d"); c.tt != MrbTTSClass {
		t.Errorf("clone dropped a singleton class with a method")
	}
}
