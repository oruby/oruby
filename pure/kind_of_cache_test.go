package pure

import "testing"

// IsKindOf's per-class cache answers again after the ancestry changes:
// include into an ancestor, extend on an object, prepend, on a chain
// longer than the uncached walk.
func TestKindOfCacheFollowsAncestry(t *testing.T) {
	bin := compile(t, `
module M1; end; module M2; end; module M3; end; module M4; end; module M5; end
module Late; end; module Ext; end; module Pre; end; module Nested; end
class A; include M1, M2, M3, M4, M5; end
class B < A; end
o = B.new
r = []
r << o.is_a?(Late) << (Late === o)
A.include(Late)
r << o.is_a?(Late) << (Late === o)
r << o.is_a?(Ext)
o.extend(Ext)
r << o.is_a?(Ext) << B.new.is_a?(Ext)
r << o.is_a?(Pre)
B.prepend(Pre)
r << o.is_a?(Pre)
r << o.is_a?(Nested)
M5.include(Nested)
B.include(M5)
r << o.is_a?(Nested)
$r = r.inspect
`, true)
	mrb := Open()
	defer mrb.Close()
	if _, err := mrb.LoadIrepBytes(bin); err != nil {
		t.Fatal(err)
	}
	got := mrb.String(mrb.GVGet(mrb.Intern("$r")))
	// as MRI 4.1 prints it
	want := "[false, false, true, true, false, true, false, false, true, false, true]"
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
