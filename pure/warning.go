// The Warning module: warning categories and Warning.warn, which Kernel#warn
// writes through.
// Port of: error.c (rb_mWarning, rb_warning_s_aref, rb_warning_s_aset,
// rb_warning_s_warn) of MRI 4.1; mruby has no Warning.

package pure

import "os"

// warningCategories are MRI 4.1's, in Warning.categories order.
var warningCategories = []string{"deprecated", "experimental", "performance", "strict_unused_block"}

func (mrb *MrbState) initWarning() {
	mrb.GVSet(mrb.Intern("$VERBOSE"), falseValue) // until a -w or -W0
	w := mrb.DefineModule("Warning")
	mrb.warningModule = w
	mrb.warningOn = map[MrbSym]bool{mrb.Intern("experimental"): true}
	category := func(mrb *MrbState, v Value) (MrbSym, error) {
		if !v.IsSym() {
			return 0, mrb.errorf(mrb.typeError, "wrong argument type %s (expected Symbol)", mrb.typeNameForError(v))
		}
		for _, c := range warningCategories {
			if mrb.Name(v.Sym()) == c {
				return v.Sym(), nil
			}
		}
		return 0, mrb.errorf(mrb.argumentError, "unknown category: %s", mrb.Name(v.Sym()))
	}
	mrb.DefineClassMethodV(w, "[]", func(mrb *MrbState, self Value) Value {
		c, err := category(mrb, mrb.GetArgsFirst())
		if err != nil {
			return mrb.RaiseError(err)
		}
		return BoolValue(mrb.warningOn[c])
	}, ArgsReq(1))
	mrb.DefineClassMethodV(w, "[]=", func(mrb *MrbState, self Value) Value {
		a := mrb.GetArgs()
		c, err := category(mrb, a[0])
		if err != nil {
			return mrb.RaiseError(err)
		}
		mrb.warningOn[c] = a[1].Truthy()
		return a[1]
	}, ArgsReq(2))
	mrb.DefineClassMethodV(w, "categories", func(mrb *MrbState, self Value) Value {
		out := make([]Value, len(warningCategories))
		for i, c := range warningCategories {
			out[i] = SymbolValue(mrb.Intern(c))
		}
		return mrb.aryValue(out)
	}, ArgsNone())
	// Warning#warn, which `extend self` makes Warning.warn too: writes msg to
	// $stderr, unless its category is one turned off
	warn := func(mrb *MrbState, self Value) Value {
		msg := mrb.GetArgsFirst()
		if msg.Type() != MrbTTString {
			return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected String)", mrb.typeNameForError(msg))
		}
		if kw := warnCategoryKw(mrb); !kw.IsNil() {
			c, err := category(mrb, kw)
			if err != nil {
				return mrb.RaiseError(err)
			}
			if !mrb.warningOn[c] {
				return nilValue
			}
		}
		mrb.writeErr(msg.str().bytes())
		return nilValue
	}
	mrb.DefineMethodV(w, "warn", warn, ArgsAny())
	mrb.DefineClassMethodV(w, "warn", warn, ArgsAny())
}

// warnCategoryKw is the category: keyword of a Warning.warn call, or nil.
func warnCategoryKw(mrb *MrbState) Value {
	kw := mrb.GetArgsKw()
	if kw.Type() != MrbTTHash {
		if a := mrb.GetArgs(); len(a) == 2 && a[1].Type() == MrbTTHash {
			kw = a[1]
		} else {
			return nilValue
		}
	}
	v, _ := kw.hash().get(mrb, SymbolValue(mrb.Intern("category")))
	return v
}

// warningWarnHook reports whether Ruby code redefined Warning.warn, which
// Kernel#warn then writes through.
func (mrb *MrbState) warningWarnHook() bool {
	if mrb.warningModule == nil {
		return false
	}
	m, _ := mrb.FindMethod(mrb.ClassOf(mrb.warningModule.Value()), mrb.Intern("warn"))
	return m.Defined() && m.rubyCode()
}

// writeErr writes b to $stderr (its #write unless it is STDERR).
func (mrb *MrbState) writeErr(b []byte) {
	stderr := mrb.GVGet(mrb.Intern("$stderr"))
	if !stderr.IsNil() && (textStd && mrb.Stderr == os.Stderr || stderr != mrb.constGetOpt(mrb.objectClass, mrb.Intern("STDERR"))) {
		_, _ = mrb.Funcall(stderr, "write", mrb.StrNew(string(b)))
		return
	}
	if mrb.Stderr != nil {
		_, _ = mrb.Stderr.Write(b)
	}
}
