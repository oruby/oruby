package pure

import (
	"fmt"
	"testing"
)

// weakTestMaps makes a WeakMap and a WeakKeyMap and returns them with a
// function that calls a method on one.
func weakTestMaps(t *testing.T, mrb *MrbState) (wm, km Value, call func(Value, string, ...Value) Value) {
	t.Helper()
	call = func(m Value, name string, args ...Value) Value {
		t.Helper()
		v, err := mrb.Funcall(m, name, args...)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	os := mrb.ModuleGet("ObjectSpace").Value()
	wm = call(call(os, "const_get", mrb.StrNew("WeakMap")), "new")
	km = call(call(os, "const_get", mrb.StrNew("WeakKeyMap")), "new")
	mrb.GCRegister(wm)
	mrb.GCRegister(km)
	return wm, km, call
}

func weakSizes(mrb *MrbState, wm, km Value) string {
	return fmt.Sprintf("%d %d", len(wm.data().Data.(*weakMap).m), km.data().Data.(*weakKeyMap).n)
}

// TestWeakMapsCollect checks both collectors with the maps and the objects
// in the nursery or old, one entry at a time.
func TestWeakMapsCollect(t *testing.T) {
	for _, oldMaps := range []bool{false, true} {
		for _, minor := range []bool{false, true} {
			t.Run(fmt.Sprintf("oldMaps=%v minor=%v", oldMaps, minor), func(t *testing.T) {
				mrb := Open()
				defer mrb.Close()
				if !oldMaps {
					mrb.BeginNursery()
				}
				start := mrb.GCArenaSave()
				wm, km, call := weakTestMaps(t, mrb)
				if oldMaps {
					mrb.BeginNursery()
				}
				gc := mrb.FullGC
				if minor {
					gc = mrb.MinorGC
				}
				var keys, vals []Value
				ai := mrb.GCArenaSave()
				for i := range 100 {
					k, v := mrb.StrNew(fmt.Sprintf("k%d", i)), mrb.StrNew(fmt.Sprintf("v%d", i))
					call(wm, "[]=", k, v)
					call(km, "[]=", k, v)
					if i%2 == 0 {
						mrb.GCRegister(k)
						keys = append(keys, k)
						vals = append(vals, v)
						if i%4 == 0 {
							mrb.GCRegister(v)
						}
					}
				}
				mrb.GCArenaRestore(ai)
				for round := range 3 {
					gc()
					// new objects take the freed ids
					for i := range 300 {
						mrb.StrNew(fmt.Sprintf("x%d", i))
					}
					mrb.GCArenaRestore(ai)
					// the WeakKeyMap holds the values of live keys
					if got := weakSizes(mrb, wm, km); got != "50 50" {
						t.Fatalf("round %d: sizes %s, want 50 50", round, got)
					}
					for i, k := range keys {
						want := fmt.Sprintf("v%d", 2*i)
						if v := call(wm, "[]", k); v != vals[i] || v.String() != want {
							t.Fatalf("round %d: WeakMap[%s] = %s", round, k, v)
						}
						if v := call(km, "[]", mrb.StrNew(k.String())); v.String() != want {
							t.Fatalf("round %d: WeakKeyMap[%s] = %s", round, k, v)
						}
					}
					mrb.GCArenaRestore(ai)
				}
				// without the WeakKeyMap's hold, WeakMap drops dead values
				call(km, "clear")
				mrb.GCArenaRestore(ai)
				gc()
				if got := weakSizes(mrb, wm, km); got != "25 0" {
					t.Fatalf("after clear: %s, want 25 0", got)
				}
				// old objects go with a full collection
				mrb.FullGC()
				for _, k := range keys {
					mrb.GCUnregister(k)
				}
				mrb.MinorGC()
				mrb.FullGC()
				if got := weakSizes(mrb, wm, km); got != "0 0" {
					t.Fatalf("after unregister: %s, want 0 0", got)
				}
				// and so do the maps
				mrb.GCUnregister(wm)
				mrb.GCUnregister(km)
				call(mrb.TopSelf(), "class") // the stack's last receiver was a map
				mrb.GCArenaRestore(start)
				mrb.FullGC()
				if len(mrb.weakTables) != 0 {
					t.Fatalf("%d tables listed, want 0", len(mrb.weakTables))
				}
			})
		}
	}
}
