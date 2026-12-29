package pure

import (
	"testing"
	"unsafe"
)

// A compiled method passes its register file to AotSuperForwarded, which
// must not let it escape: every call would then allocate the registers.
func TestSuperForwardedKeepsRegsOnStack(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()
	sub := mrb.DefineClass("SuperRegs", mrb.objectClass)
	cx := &AotCtx{Mid: mrb.Intern("nil?"), Super: unsafe.Pointer(sub)}
	self := mrb.TopSelf()
	if n := testing.AllocsPerRun(100, func() {
		var r [11]Value
		if v, err := mrb.AotSuperForwarded(self, cx, r[:], 0); err != nil || v != falseValue {
			t.Fatal(v, err)
		}
	}); n != 0 {
		t.Errorf("%v allocations for a super call without arguments", n)
	}
}
