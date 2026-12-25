package pure

import (
	"testing"
	"unsafe"
)

// A value a compiled block returns (or breaks) with from inside a VM loop
// was held by the unwind alone, and an exception compiled code rescues by
// mrb.exc alone: the loop trims the arena when it ends, and the compiled
// frame that takes the value is no GC root.
func TestAotTakenUnwindValueSurvivesGC(t *testing.T) {
	for _, kind := range []string{"return", "break", "rescue"} {
		mrb := Open()
		mrb.AotInit()
		env := mrb.AotNewEnv(1, nil)
		ai := mrb.GCArenaSave()
		var v Value
		if kind == "rescue" {
			mrb.AotSetExc(mrb.newExc(mrb.argumentError, "kept"))
			mrb.GCArenaRestore(ai) // as the VM loop does when it ends
			v = mrb.AotExcept()
		} else {
			cls := mrb.aot.returnClass
			if kind == "break" {
				cls = mrb.aot.breakClass
			}
			mrb.aotUnwind(cls, mrb.StrNew("kept"), unsafe.Pointer(env), 0)
			mrb.GCArenaRestore(ai)
			var ok bool
			if v, ok = mrb.aotCatchUnwind(cls, unsafe.Pointer(env), 0); !ok {
				t.Fatalf("%s: not caught", kind)
			}
		}
		id := uint32(v >> 8)
		obj := mrb.objs[id]
		mrb.FullGC()
		if int(id) >= len(mrb.objs) || mrb.objs[id] != obj {
			t.Errorf("%s: the taken value was freed", kind)
		}
		mrb.Close()
	}
}
