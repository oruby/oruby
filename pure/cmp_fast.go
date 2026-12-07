// Typed sort comparisons: when every element is a plain Integer, Float,
// String or Symbol and that class's <=> is still the builtin, a sort
// compares them in Go instead of sending <=> per comparison (MRI's
// OPTIMIZED_CMP). Nothing in such a sort can run Ruby code, so the guard is
// checked once per sort.
// Port of: (none; oruby optimization, see MRI array.c sort_2 / OPTIMIZED_CMP)

package pure

import (
	"bytes"
	"sort"
	"strings"
)

type cmpKindT uint8

const (
	cmpNone cmpKindT = iota
	cmpInt
	cmpFloat
	cmpStr
	cmpSym
)

func (mrb *MrbState) builtinCmp(c *RClass) bool {
	m, _ := mrb.FindMethod(c, mrb.sym.cmp)
	return m.special == methodBuiltinCmp
}

// cmpKind reports the common kind of vals when they can be compared inline.
func (mrb *MrbState) cmpKind(vals []Value) cmpKindT {
	if len(vals) < 2 {
		return cmpNone
	}
	first := vals[0]
	var kind cmpKindT
	var cls *RClass
	switch {
	case first.IsInt():
		kind, cls = cmpInt, mrb.integerClass
	case first.IsFloat():
		kind, cls = cmpFloat, mrb.floatClass
	case first.IsSym():
		kind, cls = cmpSym, mrb.symbolClass
	case first.Type() == MrbTTString:
		kind, cls = cmpStr, mrb.stringClass
	default:
		return cmpNone
	}
	for _, v := range vals {
		switch kind {
		case cmpInt:
			if !v.IsInt() {
				return cmpNone
			}
		case cmpFloat:
			if !v.IsFloat() || v.Float() != v.Float() {
				return cmpNone
			}
		case cmpSym:
			if !v.IsSym() {
				return cmpNone
			}
		case cmpStr:
			// a subclass may redefine <=>
			if v.Type() != MrbTTString || mrb.ClassOf(v) != cls {
				return cmpNone
			}
		}
	}
	if !mrb.builtinCmp(cls) {
		return cmpNone
	}
	return kind
}

func (mrb *MrbState) cmpTyped(kind cmpKindT, a, b Value) int {
	switch kind {
	case cmpInt:
		x, y := a.Int(), b.Int()
		if x < y {
			return -1
		} else if x > y {
			return 1
		}
		return 0
	case cmpFloat:
		x, y := a.Float(), b.Float()
		if x < y {
			return -1
		} else if x > y {
			return 1
		}
		return 0
	case cmpStr:
		return bytes.Compare(a.str().b, b.str().b)
	case cmpSym:
		return strings.Compare(mrb.Name(a.Sym()), mrb.Name(b.Sym()))
	}
	return 0
}

// sortTyped sorts vals in place with inline comparisons; false if the
// elements are not eligible.
func (mrb *MrbState) sortTyped(vals []Value) bool {
	kind := mrb.cmpKind(vals)
	switch kind {
	case cmpNone:
		return false
	case cmpSym:
		names := make(map[MrbSym]string, 16)
		name := func(v Value) string {
			s := v.Sym()
			n, ok := names[s]
			if !ok {
				n = mrb.Name(s)
				names[s] = n
			}
			return n
		}
		sort.SliceStable(vals, func(i, j int) bool { return strings.Compare(name(vals[i]), name(vals[j])) < 0 })
	default:
		sort.SliceStable(vals, func(i, j int) bool { return mrb.cmpTyped(kind, vals[i], vals[j]) < 0 })
	}
	return true
}
