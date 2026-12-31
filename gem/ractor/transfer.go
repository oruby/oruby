//go:build !oruby_pure

package ractor

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/pure"
)

type wireKind uint8

const (
	wireNil wireKind = iota
	wireTrue
	wireFalse
	wireFixnum
	wireFloat
	wireSymbol
	wireString
	wireArray
	wireHash
	wireRange
	wireRactor
	wirePort
	wireClass
	wireBignum
	wireRational
	wireComplex
	wireTime
	wireRegexp
	wireStruct
)

type wireNode struct {
	kind   wireKind
	intVal int64
	int2   int64
	fltVal float64
	strVal string
	frozen bool
	excl   bool
	elems  []int    // array items; range: [begin, end]; hash: alternating [k0, v0, ...]; rational/complex: [a, b]; struct: values
	keys   []string // struct member names
	ractor *ractorHandle
	port   *ractorPort
}

type wireGraph struct {
	nodes []wireNode
	root  int
}

type snapshotBuilder struct {
	mrb   *oruby.MrbState
	nodes []wireNode
	seen  map[uintptr]int
}

func snapshotGraph(mrb *oruby.MrbState, root oruby.Value) (*wireGraph, error) {
	b := &snapshotBuilder{
		mrb:  mrb,
		seen: make(map[uintptr]int),
	}
	idx, err := b.capture(root)
	if err != nil {
		return nil, err
	}
	return &wireGraph{nodes: b.nodes, root: idx}, nil
}

func (b *snapshotBuilder) addNode(n wireNode) int {
	idx := len(b.nodes)
	b.nodes = append(b.nodes, n)
	return idx
}

func (b *snapshotBuilder) capture(v oruby.Value) (int, error) {
	switch v.Type() {
	case oruby.MrbTTFalse:
		if v.IsNil() {
			return b.addNode(wireNode{kind: wireNil}), nil
		}
		return b.addNode(wireNode{kind: wireFalse}), nil
	case oruby.MrbTTTrue:
		return b.addNode(wireNode{kind: wireTrue}), nil
	case oruby.MrbTTFixnum:
		return b.addNode(wireNode{kind: wireFixnum, intVal: v.Int64()}), nil
	case oruby.MrbTTFloat:
		return b.addNode(wireNode{kind: wireFloat, fltVal: v.Float64()}), nil
	case oruby.MrbTTSymbol:
		return b.addNode(wireNode{kind: wireSymbol, strVal: b.mrb.SymString(v.Symbol())}), nil
	case oruby.MrbTTBigInt:
		s, err := b.mrb.Funcall(v, b.mrb.Intern("to_s"), 16)
		if err != nil {
			return -1, err
		}
		return b.addNode(wireNode{kind: wireBignum, strVal: s.String()}), nil
	case oruby.MrbTTRational:
		num, err := b.mrb.Funcall(v, b.mrb.Intern("numerator"))
		if err != nil {
			return -1, err
		}
		den, err := b.mrb.Funcall(v, b.mrb.Intern("denominator"))
		if err != nil {
			return -1, err
		}
		nIdx, err := b.capture(num.Value())
		if err != nil {
			return -1, err
		}
		dIdx, err := b.capture(den.Value())
		if err != nil {
			return -1, err
		}
		return b.addNode(wireNode{kind: wireRational, elems: []int{nIdx, dIdx}}), nil
	case oruby.MrbTTComplex:
		re, err := b.mrb.Funcall(v, b.mrb.Intern("real"))
		if err != nil {
			return -1, err
		}
		im, err := b.mrb.Funcall(v, b.mrb.Intern("imaginary"))
		if err != nil {
			return -1, err
		}
		rIdx, err := b.capture(re.Value())
		if err != nil {
			return -1, err
		}
		iIdx, err := b.capture(im.Value())
		if err != nil {
			return -1, err
		}
		return b.addNode(wireNode{kind: wireComplex, elems: []int{rIdx, iIdx}}), nil
	case oruby.MrbTTClass, oruby.MrbTTModule:
		path := b.mrb.ClassPtr(v).ClassPath()
		if path.IsNil() {
			return -1, isolationError(b.mrb, "can not transfer anonymous class/module")
		}
		return b.addNode(wireNode{kind: wireClass, strVal: path.String()}), nil
	case oruby.MrbTTCData:
		switch d := b.mrb.Data(v).(type) {
		case *ractorHandle:
			return b.addNode(wireNode{kind: wireRactor, ractor: d}), nil
		case *ractorPort:
			return b.addNode(wireNode{kind: wirePort, port: d}), nil
		default:
			clsName := b.mrb.ClassOf(v).Name()
			if clsName == "Time" {
				sec, err := b.mrb.Funcall(v, b.mrb.Intern("to_i"))
				if err != nil {
					return -1, err
				}
				nsec, err := b.mrb.Funcall(v, b.mrb.Intern("nsec"))
				if err != nil {
					return -1, err
				}
				utc, err := b.mrb.Funcall(v, b.mrb.Intern("utc?"))
				if err != nil {
					return -1, err
				}
				off, err := b.mrb.Funcall(v, b.mrb.Intern("utc_offset"))
				if err != nil {
					return -1, err
				}
				return b.addNode(wireNode{
					kind:   wireTime,
					intVal: sec.Int64(),
					int2:   nsec.Int64(),
					fltVal: float64(off.Int64()),
					excl:   utc.Bool(),
					frozen: v.Frozen(),
				}), nil
			}
			if clsName == "Regexp" {
				src, err := b.mrb.Funcall(v, b.mrb.Intern("source"))
				if err != nil {
					return -1, err
				}
				opts, err := b.mrb.Funcall(v, b.mrb.Intern("options"))
				if err != nil {
					return -1, err
				}
				return b.addNode(wireNode{
					kind:   wireRegexp,
					strVal: src.String(),
					intVal: opts.Int64(),
					frozen: v.Frozen(),
				}), nil
			}
			return -1, isolationError(b.mrb, "can not isolate %s", clsName)
		}
	case oruby.MrbTTString:
		if !b.mrb.IVGet(v, b.mrb.Intern("@__oruby_moved")).IsNil() {
			return -1, &ractorError{kind: errMoved, msg: "can not access moved object"}
		}
		ptr := v.Pointer()
		if idx, ok := b.seen[ptr]; ok {
			return idx, nil
		}
		if b.mrb.ClassOf(v).Value().Pointer() != b.mrb.StringClass().Value().Pointer() {
			return -1, isolationError(b.mrb, "can not isolate String subclass %s", b.mrb.ClassOf(v).Name())
		}
		idx := b.addNode(wireNode{kind: wireString, strVal: v.String(), frozen: v.Frozen()})
		b.seen[ptr] = idx
		return idx, nil
	case oruby.MrbTTArray:
		ptr := v.Pointer()
		if idx, ok := b.seen[ptr]; ok {
			return idx, nil
		}
		if b.mrb.ClassOf(v).Value().Pointer() != b.mrb.ArrayClass().Value().Pointer() {
			return -1, isolationError(b.mrb, "can not isolate Array subclass %s", b.mrb.ClassOf(v).Name())
		}
		n := v.Len()
		idx := b.addNode(wireNode{kind: wireArray, frozen: v.Frozen(), elems: make([]int, n)})
		b.seen[ptr] = idx
		for i := 0; i < n; i++ {
			elemIdx, err := b.capture(b.mrb.AryEntry(v, i))
			if err != nil {
				return -1, err
			}
			b.nodes[idx].elems[i] = elemIdx
		}
		return idx, nil
	case oruby.MrbTTHash:
		ptr := v.Pointer()
		if idx, ok := b.seen[ptr]; ok {
			return idx, nil
		}
		if b.mrb.ClassOf(v).Value().Pointer() != b.mrb.HashClass().Value().Pointer() {
			return -1, isolationError(b.mrb, "can not isolate Hash subclass %s", b.mrb.ClassOf(v).Name())
		}
		entries := oruby.RHashEntries(v)
		idx := b.addNode(wireNode{kind: wireHash, frozen: v.Frozen(), elems: make([]int, 0, len(entries)*2)})
		b.seen[ptr] = idx
		for _, kv := range entries {
			kIdx, err := b.capture(kv[0])
			if err != nil {
				return -1, err
			}
			vIdx, err := b.capture(kv[1])
			if err != nil {
				return -1, err
			}
			b.nodes[idx].elems = append(b.nodes[idx].elems, kIdx, vIdx)
		}
		return idx, nil
	case oruby.MrbTTRange:
		ptr := v.Pointer()
		if idx, ok := b.seen[ptr]; ok {
			return idx, nil
		}
		r, err := b.mrb.MrbRangePtr(v)
		if err != nil {
			return -1, err
		}
		idx := b.addNode(wireNode{kind: wireRange, frozen: v.Frozen(), excl: r.Exclusive(), elems: make([]int, 2)})
		b.seen[ptr] = idx
		begIdx, err := b.capture(r.Begin())
		if err != nil {
			return -1, err
		}
		endIdx, err := b.capture(r.End())
		if err != nil {
			return -1, err
		}
		b.nodes[idx].elems[0] = begIdx
		b.nodes[idx].elems[1] = endIdx
		return idx, nil
	default:
		structCls := b.mrb.ClassGet("Struct")
		if !structCls.IsNil() && b.mrb.ObjIsKindOf(v, structCls) {
			ptr := v.Pointer()
			if idx, ok := b.seen[ptr]; ok {
				return idx, nil
			}
			path := b.mrb.ClassOf(v).ClassPath()
			if path.IsNil() {
				return -1, isolationError(b.mrb, "can not isolate anonymous Struct")
			}
			vals, err := b.mrb.Funcall(v, b.mrb.Intern("values"))
			if err != nil {
				return -1, err
			}
			mems, err := b.mrb.Funcall(v, b.mrb.Intern("members"))
			if err != nil {
				return -1, err
			}
			n := vals.Len()
			keys := make([]string, mems.Len())
			for i := 0; i < len(keys); i++ {
				keys[i] = b.mrb.String(b.mrb.AryEntry(mems.Value(), i))
			}
			idx := b.addNode(wireNode{kind: wireStruct, strVal: path.String(), frozen: v.Frozen(), elems: make([]int, n), keys: keys})
			b.seen[ptr] = idx
			for i := 0; i < n; i++ {
				eIdx, err := b.capture(b.mrb.AryEntry(vals.Value(), i))
				if err != nil {
					return -1, err
				}
				b.nodes[idx].elems[i] = eIdx
			}
			return idx, nil
		}
		return -1, isolationError(b.mrb, "can not isolate %s", b.mrb.ClassOf(v).Name())
	}
}

func (g *wireGraph) materialize(mrb *oruby.MrbState) (oruby.Value, error) {
	if g == nil || len(g.nodes) == 0 || g.root < 0 {
		return mrb.NilValue(), nil
	}
	built := make([]oruby.Value, len(g.nodes))
	done := make([]bool, len(g.nodes))
	var build func(idx int) (oruby.Value, error)
	build = func(idx int) (oruby.Value, error) {
		if done[idx] {
			return built[idx], nil
		}
		n := &g.nodes[idx]
		switch n.kind {
		case wireNil:
			built[idx] = mrb.NilValue()
			done[idx] = true
		case wireTrue:
			built[idx] = mrb.TrueValue()
			done[idx] = true
		case wireFalse:
			built[idx] = mrb.FalseValue()
			done[idx] = true
		case wireFixnum:
			built[idx] = mrb.Int64Value(n.intVal)
			done[idx] = true
		case wireFloat:
			built[idx] = mrb.FloatValue(n.fltVal)
			done[idx] = true
		case wireSymbol:
			built[idx] = mrb.SymbolValue(mrb.Intern(n.strVal))
			done[idx] = true
		case wireBignum:
			v, err := mrb.Funcall(mrb.KernelModule().Value(), mrb.Intern("Integer"), n.strVal, 16)
			if err != nil {
				return mrb.NilValue(), err
			}
			built[idx] = v.Value()
			done[idx] = true
		case wireRational:
			num, err := build(n.elems[0])
			if err != nil {
				return mrb.NilValue(), err
			}
			den, err := build(n.elems[1])
			if err != nil {
				return mrb.NilValue(), err
			}
			v, err := mrb.Funcall(mrb.KernelModule().Value(), mrb.Intern("Rational"), num, den)
			if err != nil {
				return mrb.NilValue(), err
			}
			built[idx] = v.Value()
			done[idx] = true
		case wireComplex:
			re, err := build(n.elems[0])
			if err != nil {
				return mrb.NilValue(), err
			}
			im, err := build(n.elems[1])
			if err != nil {
				return mrb.NilValue(), err
			}
			v, err := mrb.Funcall(mrb.KernelModule().Value(), mrb.Intern("Complex"), re, im)
			if err != nil {
				return mrb.NilValue(), err
			}
			built[idx] = v.Value()
			done[idx] = true
		case wireTime:
			tCls := mrb.ClassGet("Time")
			v, err := mrb.Funcall(tCls.Value(), mrb.Intern("at"), n.intVal, n.int2, mrb.SymbolValue(mrb.Intern("nsec")))
			if err != nil {
				return mrb.NilValue(), err
			}
			if n.excl {
				_, _ = mrb.Funcall(v.Value(), mrb.Intern("utc"))
			} else {
				_, _ = mrb.Funcall(v.Value(), mrb.Intern("localtime"), int64(n.fltVal))
			}
			if n.frozen {
				v.Value().RBasic().SetFrozen(true)
			}
			built[idx] = v.Value()
			done[idx] = true
		case wireRegexp:
			rCls := mrb.ClassGet("Regexp")
			v, err := mrb.Funcall(rCls.Value(), mrb.Intern("new"), n.strVal, n.intVal)
			if err != nil {
				return mrb.NilValue(), err
			}
			if n.frozen {
				v.Value().RBasic().SetFrozen(true)
			}
			built[idx] = v.Value()
			done[idx] = true
		case wireStruct:
			cls, err := resolveClassPath(mrb, n.strVal)
			if err != nil {
				memArgs := make([]interface{}, len(n.keys))
				for i, k := range n.keys {
					memArgs[i] = mrb.SymbolValue(mrb.Intern(k))
				}
				sc, err2 := mrb.Funcall(mrb.ClassGet("Struct").Value(), mrb.Intern("new"), memArgs...)
				if err2 != nil {
					return mrb.NilValue(), err
				}
				cls = mrb.ClassPtr(sc.Value())
			}
			args := make([]interface{}, len(n.elems))
			for i, eIdx := range n.elems {
				ev, err := build(eIdx)
				if err != nil {
					return mrb.NilValue(), err
				}
				args[i] = ev
			}
			v, err := mrb.Funcall(cls.Value(), mrb.Intern("new"), args...)
			if err != nil {
				return mrb.NilValue(), err
			}
			if n.frozen {
				v.Value().RBasic().SetFrozen(true)
			}
			built[idx] = v.Value()
			done[idx] = true
		case wireClass:
			cls, err := resolveClassPath(mrb, n.strVal)
			if err != nil {
				return mrb.NilValue(), err
			}
			built[idx] = cls.Value()
			done[idx] = true
		case wireRactor:
			built[idx] = wrapRactorHandle(mrb, n.ractor)
			done[idx] = true
		case wirePort:
			built[idx] = wrapRactorPort(mrb, n.port)
			done[idx] = true
		case wireString:
			s := mrb.StrNew(n.strVal)
			if n.frozen {
				s.RBasic().SetFrozen(true)
			}
			built[idx] = s
			done[idx] = true
		case wireArray:
			ary := mrb.AryNewCapa(len(n.elems))
			built[idx] = ary.Value()
			done[idx] = true
			for _, elemIdx := range n.elems {
				elem, err := build(elemIdx)
				if err != nil {
					return mrb.NilValue(), err
				}
				ary.Push(elem)
			}
			if n.frozen {
				ary.Value().RBasic().SetFrozen(true)
			}
		case wireHash:
			h := mrb.HashNewCapa(len(n.elems) / 2)
			built[idx] = h.Value()
			done[idx] = true
			for i := 0; i < len(n.elems); i += 2 {
				k, err := build(n.elems[i])
				if err != nil {
					return mrb.NilValue(), err
				}
				v, err := build(n.elems[i+1])
				if err != nil {
					return mrb.NilValue(), err
				}
				mrb.HashSet(h.Value(), k, v)
			}
			if n.frozen {
				h.Value().RBasic().SetFrozen(true)
			}
		case wireRange:
			beg, err := build(n.elems[0])
			if err != nil {
				return mrb.NilValue(), err
			}
			end, err := build(n.elems[1])
			if err != nil {
				return mrb.NilValue(), err
			}
			rng := mrb.RangeNew(beg, end, n.excl)
			if n.frozen {
				rng.RBasic().SetFrozen(true)
			}
			built[idx] = rng
			done[idx] = true
		}
		return built[idx], nil
	}
	return build(g.root)
}

func resolveClassPath(mrb *oruby.MrbState, path string) (oruby.RClass, error) {
	cur := mrb.ObjectClass()
	for _, part := range strings.Split(path, "::") {
		sym := mrb.Intern(part)
		if !mrb.ModCVDefined(cur, sym) {
			return oruby.RClass{}, isolationError(mrb, "undefined class/module %s in target Ractor", path)
		}
		val := mrb.ModCVGet(cur, sym)
		if !val.IsClass() && !val.IsModule() {
			return oruby.RClass{}, isolationError(mrb, "%s is not a class/module", path)
		}
		cur = mrb.ClassPtr(val)
	}
	return cur, nil
}

func isShareable(mrb *oruby.MrbState, v oruby.Value, seen map[uintptr]bool) bool {
	switch v.Type() {
	case oruby.MrbTTFalse, oruby.MrbTTTrue, oruby.MrbTTFixnum, oruby.MrbTTFloat, oruby.MrbTTSymbol,
		oruby.MrbTTBigInt, oruby.MrbTTRational, oruby.MrbTTComplex:
		return true
	case oruby.MrbTTClass, oruby.MrbTTModule:
		return true
	case oruby.MrbTTCData:
		switch mrb.Data(v).(type) {
		case *ractorHandle, *ractorPort:
			return true
		default:
			if mrb.ClassOf(v).Name() == "Regexp" {
				return v.Frozen()
			}
			return false
		}
	case oruby.MrbTTString, oruby.MrbTTProc:
		return v.Frozen()
	case oruby.MrbTTArray:
		if !v.Frozen() {
			return false
		}
		ptr := v.Pointer()
		if seen[ptr] {
			return true
		}
		seen[ptr] = true
		for i := 0; i < v.Len(); i++ {
			if !isShareable(mrb, mrb.AryEntry(v, i), seen) {
				return false
			}
		}
		return true
	case oruby.MrbTTHash:
		if !v.Frozen() {
			return false
		}
		ptr := v.Pointer()
		if seen[ptr] {
			return true
		}
		seen[ptr] = true
		for _, kv := range oruby.RHashEntries(v) {
			if !isShareable(mrb, kv[0], seen) || !isShareable(mrb, kv[1], seen) {
				return false
			}
		}
		ifnone := mrb.IVGet(v, oruby.Sym_ifnone)
		if !ifnone.IsNil() && !isShareable(mrb, ifnone, seen) {
			return false
		}
		return true
	case oruby.MrbTTRange:
		if !v.Frozen() {
			return false
		}
		ptr := v.Pointer()
		if seen[ptr] {
			return true
		}
		seen[ptr] = true
		r, err := mrb.MrbRangePtr(v)
		if err != nil {
			return false
		}
		return isShareable(mrb, r.Begin(), seen) && isShareable(mrb, r.End(), seen)
	case oruby.MrbTTObject, oruby.MrbTTException:
		if !v.Frozen() {
			return false
		}
		ptr := v.Pointer()
		if seen[ptr] {
			return true
		}
		seen[ptr] = true
		ivs, err := mrb.Funcall(v, oruby.Sym_instance_variables)
		if err != nil {
			mrb.ExcClear()
			return false
		}
		for i := 0; i < ivs.Len(); i++ {
			sym := mrb.AryEntry(ivs, i)
			if !isShareable(mrb, mrb.IVGet(v, sym.Symbol()), seen) {
				return false
			}
		}
		return true
	default:
		return false
	}
}

func makeShareable(mrb *oruby.MrbState, v oruby.Value, copy bool) (oruby.Value, error) {
	if isShareable(mrb, v, make(map[uintptr]bool)) {
		return v, nil
	}
	target := v
	if copy {
		g, err := snapshotGraph(mrb, v)
		if err != nil {
			return mrb.NilValue(), err
		}
		target, err = g.materialize(mrb)
		if err != nil {
			return mrb.NilValue(), err
		}
	}
	if err := freezeForShare(mrb, target, make(map[uintptr]bool)); err != nil {
		return mrb.NilValue(), err
	}
	return target, nil
}

// sendFreeze freezes v as MRI's make_shareable does, before its references
// are walked: by sending it freeze, so that an override runs
// (ActiveModel::Name#freeze memoizes its i18n keys first).
func sendFreeze(mrb *oruby.MrbState, v oruby.Value) error {
	if v.Frozen() {
		return nil
	}
	if _, err := mrb.Funcall(v, oruby.Sym_freeze); err != nil {
		return err
	}
	if !v.Frozen() {
		return &ractorError{kind: errRactor, msg: "#freeze does not freeze object correctly"}
	}
	return nil
}

func freezeForShare(mrb *oruby.MrbState, v oruby.Value, seen map[uintptr]bool) error {
	switch v.Type() {
	case oruby.MrbTTFalse, oruby.MrbTTTrue, oruby.MrbTTFixnum, oruby.MrbTTFloat, oruby.MrbTTSymbol,
		oruby.MrbTTBigInt, oruby.MrbTTRational, oruby.MrbTTComplex,
		oruby.MrbTTClass, oruby.MrbTTModule:
		return nil
	case oruby.MrbTTCData:
		switch mrb.Data(v).(type) {
		case *ractorHandle, *ractorPort:
			return nil
		default:
			if mrb.ClassOf(v).Name() == "Regexp" {
				v.RBasic().SetFrozen(true)
				return nil
			}
			return isolationError(mrb, "can not make %s shareable", mrb.ClassOf(v).Name())
		}
	case oruby.MrbTTString:
		return sendFreeze(mrb, v)
	case oruby.MrbTTProc:
		v.RBasic().SetFrozen(true)
		return nil
	case oruby.MrbTTArray:
		ptr := v.Pointer()
		if seen[ptr] {
			return nil
		}
		seen[ptr] = true
		if err := sendFreeze(mrb, v); err != nil {
			return err
		}
		for i := 0; i < v.Len(); i++ {
			if err := freezeForShare(mrb, mrb.AryEntry(v, i), seen); err != nil {
				return err
			}
		}
		return nil
	case oruby.MrbTTHash:
		ptr := v.Pointer()
		if seen[ptr] {
			return nil
		}
		seen[ptr] = true
		if err := sendFreeze(mrb, v); err != nil {
			return err
		}
		for _, kv := range oruby.RHashEntries(v) {
			if err := freezeForShare(mrb, kv[0], seen); err != nil {
				return err
			}
			if err := freezeForShare(mrb, kv[1], seen); err != nil {
				return err
			}
		}
		ifnone := mrb.IVGet(v, oruby.Sym_ifnone)
		if !ifnone.IsNil() {
			if err := freezeForShare(mrb, ifnone, seen); err != nil {
				return err
			}
		}
		return nil
	case oruby.MrbTTRange:
		ptr := v.Pointer()
		if seen[ptr] {
			return nil
		}
		seen[ptr] = true
		if err := sendFreeze(mrb, v); err != nil {
			return err
		}
		r, err := mrb.MrbRangePtr(v)
		if err != nil {
			return err
		}
		if err := freezeForShare(mrb, r.Begin(), seen); err != nil {
			return err
		}
		if err := freezeForShare(mrb, r.End(), seen); err != nil {
			return err
		}
		return nil
	case oruby.MrbTTObject, oruby.MrbTTException:
		ptr := v.Pointer()
		if seen[ptr] {
			return nil
		}
		seen[ptr] = true
		if err := sendFreeze(mrb, v); err != nil {
			return err
		}
		ivs, err := mrb.Funcall(v, oruby.Sym_instance_variables)
		if err != nil {
			mrb.ExcClear()
			return err
		}
		for i := 0; i < ivs.Len(); i++ {
			sym := mrb.AryEntry(ivs, i)
			if err := freezeForShare(mrb, mrb.IVGet(v, sym.Symbol()), seen); err != nil {
				return err
			}
		}
		return nil
	default:
		return isolationError(mrb, "can not make %s shareable", mrb.ClassOf(v).Name())
	}
}

type procPayload struct {
	bytecode []byte
	env      []*wireGraph
	envSelf  []bool
	upper    *procPayload
}

func captureProcPayload(src *oruby.MrbState, proc oruby.RProc, seen map[uintptr]bool) (*procPayload, error) {
	if proc.IsNil() || proc.IsCFunc() {
		return nil, oruby.EArgumentError("must be called with an interpreted Ruby block")
	}
	if proc.Strict() || proc.Orphan() {
		return nil, isolationError(src, "can not isolate proc with strict/orphan closure")
	}
	if seen[proc.Value().Pointer()] {
		return nil, isolationError(src, "can not isolate recursive closure")
	}
	seen[proc.Value().Pointer()] = true

	p := &procPayload{}
	var buf bytes.Buffer
	if _, err := src.DumpIrep(proc.IRep(), 0, &buf); err != nil {
		return nil, err
	}
	p.bytecode = buf.Bytes()

	if proc.HasEnv() {
		used := referencedUpvars(p.bytecode)
		env := proc.Env()
		n := env.Len()
		p.env = make([]*wireGraph, n)
		p.envSelf = make([]bool, n)
		for i := 0; i < n; i++ {
			val := env.Stack(i)
			if i == 0 && val.Pointer() == src.TopSelf().Pointer() {
				p.envSelf[i] = true
				continue
			}
			if used != nil && !used[uint16(i)] {
				continue
			}
			if !isShareable(src, val, make(map[uintptr]bool)) {
				return nil, isolationError(src, "can not isolate proc (captures non-shareable %s)", src.ClassOf(val).Name())
			}
			g, err := snapshotGraph(src, val)
			if err != nil {
				return nil, err
			}
			p.env[i] = g
		}
	}
	if !proc.Upper().IsNil() {
		up, err := captureProcPayload(src, proc.Upper(), seen)
		if err != nil {
			return nil, err
		}
		p.upper = up
	}
	return p, nil
}

type noopInterner struct{}

func (noopInterner) Intern(string) pure.MrbSym      { return 0 }
func (noopInterner) InternBytes([]byte) pure.MrbSym { return 0 }
func (noopInterner) Name(pure.MrbSym) string        { return "" }

// referencedUpvars returns the set of local-slot indices in the immediate
// enclosing REnv (depth 0 relative to the proc) that the proc or any nested
// block reads or writes via OP_GETUPVAR / OP_SETUPVAR. Returns nil if the
// bytecode could not be decoded (falling back to checking all slots).
func referencedUpvars(bytecode []byte) map[uint16]bool {
	lb, err := pure.ReadIrep(noopInterner{}, bytecode)
	if err != nil || lb == nil || lb.Irep == nil {
		return nil
	}
	used := make(map[uint16]bool)
	var walk func(ir *pure.Irep, depth uint16)
	walk = func(ir *pure.Irep, depth uint16) {
		for pc := 0; pc < len(ir.Iseq); {
			in := pure.Decode(ir.Iseq, pc)
			if in.Invalid {
				break
			}
			if (in.Op == pure.OpGETUPVAR || in.Op == pure.OpSETUPVAR) && in.C == depth {
				used[in.B] = true
			}
			pc = in.Next
		}
		for _, sub := range ir.Reps {
			walk(sub, depth+1)
		}
	}
	walk(lb.Irep, 0)
	return used
}

func (p *procPayload) materialize(dst *oruby.MrbState) (oruby.RProc, error) {
	irep, err := dst.ReadIrep(p.bytecode)
	if err != nil {
		return oruby.RProc{}, err
	}
	proc := dst.ProcNew(irep)
	dst.IrepDecref(proc.IRep())
	proc.SetTargetClass(dst.ObjectClass())
	if len(p.env) > 0 {
		stack := make([]oruby.Value, len(p.env))
		for i, g := range p.env {
			if p.envSelf[i] {
				stack[i] = dst.TopSelf()
				continue
			}
			v, err := g.materialize(dst)
			if err != nil {
				return oruby.RProc{}, err
			}
			stack[i] = v
		}
		proc.SetEnv(stack...)
	}
	if p.upper != nil {
		up, err := p.upper.materialize(dst)
		if err != nil {
			return oruby.RProc{}, err
		}
		proc.SetUpper(up)
	}
	return proc, nil
}

type errKind uint8

const (
	errIsolation errKind = iota
	errClosed
	errMoved
	errRactor
	errType
	errArg
)

func markMoved(mrb *oruby.MrbState, v oruby.Value) {
	if isShareable(mrb, v, make(map[uintptr]bool)) {
		return
	}
	sym := mrb.Intern("@__oruby_moved")
	switch v.Type() {
	case oruby.MrbTTString:
		_, _ = mrb.Funcall(v, mrb.Intern("clear"))
		mrb.IVSet(v, sym, mrb.TrueValue())
		v.RBasic().SetFrozen(true)
	case oruby.MrbTTArray:
		mrb.AryClear(v)
		mrb.IVSet(v, sym, mrb.TrueValue())
		v.RBasic().SetFrozen(true)
	case oruby.MrbTTHash:
		mrb.HashClear(v)
		mrb.IVSet(v, sym, mrb.TrueValue())
		v.RBasic().SetFrozen(true)
	}
}

type ractorError struct {
	kind errKind
	msg  string
}

func (e *ractorError) Error() string { return e.msg }

func isolationError(_ *oruby.MrbState, format string, args ...any) error {
	return &ractorError{kind: errIsolation, msg: fmt.Sprintf(format, args...)}
}
