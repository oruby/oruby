// Typed sort comparisons: when every element is a plain Integer, Float,
// String or Symbol and that class's <=> is still the builtin, a sort
// compares them in Go instead of sending <=> per comparison (MRI's
// OPTIMIZED_CMP). Nothing in such a sort can run Ruby code, so the guard is
// checked once per sort.
// Port of: (none; oruby optimization, see MRI array.c sort_2 / OPTIMIZED_CMP)

package pure

import (
	"cmp"
	"slices"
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
		return strCompare(a.str(), b.str())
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
		slices.SortFunc(vals, func(a, b Value) int { return strings.Compare(name(a), name(b)) })
	case cmpInt:
		slices.SortFunc(vals, func(a, b Value) int { return cmp.Compare(int64(a), int64(b)) })
	case cmpFloat:
		slices.SortFunc(vals, func(a, b Value) int { return cmp.Compare(a.Float(), b.Float()) })
	case cmpStr:
		slices.SortStableFunc(vals, func(a, b Value) int { return strCompare(a.str(), b.str()) })
	default:
		sort.SliceStable(vals, func(i, j int) bool { return mrb.cmpTyped(kind, vals[i], vals[j]) < 0 })
	}
	return true
}

// sortByKeys returns items ordered by keys (the same length), stably: items
// with equal keys keep their order, as cgo oruby's sort_by does
// (gem/core_ext/sortby.go). Enumerable#sort_by and Array#sort_by share it.
// It sorts a permutation, with Integer keys as raw int64s, keys of one other
// builtin kind through cmpTyped, and anything else by sending <=>.
func (mrb *MrbState) sortByKeys(keys, items []Value) ([]Value, error) {
	n := len(keys)
	idx := make([]int, n)
	for i := range idx {
		idx[i] = i
	}
	var sortErr error
	switch kind := mrb.cmpKind(keys); kind {
	case cmpNone:
		if n < 2 {
			break
		}
		slices.SortStableFunc(idx, func(i, j int) int {
			if sortErr != nil {
				return 0
			}
			// asked of the earlier one, as Ruby does (slices gives the later
			// first): an error names them in this order
			a, b := keys[j], keys[i]
			c, err := mrb.Funcall(a, "<=>", b)
			if err != nil {
				sortErr = err
				return 0
			}
			if c.IsNil() {
				sortErr = mrb.enumCmpFailed(a, b)
				return 0
			}
			if c.IsInt() {
				return cmp.Compare(0, c.Int())
			}
			if yes, err := mrb.enumSign(c, OpGT); yes || err != nil {
				sortErr = err
				return -1
			}
			yes, err := mrb.enumSign(c, OpLT)
			sortErr = err
			return boolInt(yes)
		})
	case cmpInt:
		v := make([]int64, n)
		for i, k := range keys {
			v[i] = k.Int()
		}
		slices.SortStableFunc(idx, func(i, j int) int { return cmp.Compare(v[i], v[j]) })
	default:
		slices.SortStableFunc(idx, func(i, j int) int { return mrb.cmpTyped(kind, keys[i], keys[j]) })
	}
	if sortErr != nil {
		return nil, sortErr
	}
	out := make([]Value, n)
	for i, j := range idx {
		out[i] = items[j]
	}
	return out, nil
}
