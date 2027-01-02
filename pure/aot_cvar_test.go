package pure

import "testing"

// A class that survived a collection keeps a new object that compiled code
// or class_variable_set puts in one of its existing class variables.
func TestClassVariableSetKeepsNewValue(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	klass := mrb.DefineClass("CvHolder", mrb.ObjectClass()).Value()
	k := mrb.Intern("@@last")
	mrb.aotCVSet(klass.Class(), k, nilValue)
	for name, set := range map[string]func(v Value){
		"compiled": func(v Value) { mrb.aotCVSet(klass.Class(), k, v) },
		"class_variable_set": func(v Value) {
			if _, err := mrb.Funcall(klass, "class_variable_set", mrb.SymbolValue(k), v); err != nil {
				t.Fatal(err)
			}
		},
	} {
		mrb.BeginNursery() // the class is old from here on
		ai := mrb.GCArenaSave()
		s := mrb.StrNew("kept")
		set(s)
		mrb.GCArenaRestore(ai)
		mrb.MinorGC()
		if !mrb.objOwnsSlot(s.basic()) || s.Type() != MrbTTString || mrb.String(s) != "kept" {
			t.Errorf("%s: value freed by a minor collection", name)
		}
	}
}
