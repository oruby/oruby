package pure

import "testing"

// TestTakenOutIsProtected: what a method takes out of a container has no
// other owner, and its caller may be compiled code, whose registers are not
// roots (Ducien's `pending = vars.delete("debug_pending")`).
func TestTakenOutIsProtected(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit() // arms AotHashDelete
	for _, tc := range []struct{ setup, method string }{
		{"hash", "delete"}, {"hash", "AotHashDelete"}, {"array", "pop"}, {"array", "shift"}, {"array", "delete_at"}, {"array", "delete"},
	} {
		ai := mrb.GCArenaSave()
		var c, arg Value
		s := mrb.StrNew("taken")
		args := []Value{}
		if tc.setup == "hash" {
			c, arg = mrb.HashNew(), IntValue(1)
			mrb.HashSet(c, arg, s)
			args = append(args, arg)
		} else {
			c = mrb.AryNewFromValues(s)
			switch tc.method {
			case "delete_at":
				args = append(args, IntValue(0))
			case "delete":
				args = append(args, mrb.StrNew("taken"))
			}
		}
		mrb.GCRegister(c)
		mrb.GCArenaRestore(ai) // as a VM loop on the way does
		var v Value
		var err error
		if tc.method == "AotHashDelete" {
			ok := false
			if v, ok = mrb.AotHashDelete(c, arg); !ok {
				t.Fatal("AotHashDelete is not armed")
			}
		} else if v, err = mrb.Funcall(c, tc.method, args...); err != nil {
			t.Fatal(err)
		}
		if _, err := mrb.Funcall(mrb.TopSelf(), "class"); err != nil {
			t.Fatal(err)
		}
		mrb.FullGC()
		mrb.StrNew("other")
		if v.String() != "taken" {
			t.Errorf("%s#%s: %q was collected", tc.setup, tc.method, "taken")
		}
		mrb.GCUnregister(c)
	}
}
