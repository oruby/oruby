package regexp

import (
	"slices"

	"github.com/oruby/oruby/rt"
)

// namedIndex returns the latest participating group with this name, or
// the last group with that name when none participated.
func (m *MatchData) namedIndex(name string) int {
	last := -1
	for i := len(m.names) - 1; i >= 1; i-- {
		if m.names[i] != name {
			continue
		}
		if m.byteBegin(i) >= 0 {
			return i
		}
		if last < 0 {
			last = i
		}
	}
	return last
}

func matchNamesHash(mrb *rt.MrbState, m *MatchData, symbols bool) rt.Value {
	h := mrb.HashNew()
	for i, name := range m.names {
		if name == "" || i == 0 {
			continue
		}
		var key rt.Value
		if symbols {
			key = mrb.SymbolValue(mrb.Intern(name))
		} else {
			key = mrb.StrNew(name)
		}
		if m.byteBegin(i) >= 0 || mrb.HashGet(h, key).IsNil() {
			mrb.HashSet(h, key, mdGroup(mrb, m, i))
		}
	}
	return h.Value()
}

func matchDataDeconstructKeys(mrb *rt.MrbState, self rt.Value) rt.Value {
	m := mrb.Data(self).(*MatchData)
	keys := mrb.GetArgsFirst()
	if keys.IsNil() {
		return matchNamesHash(mrb, m, true)
	}
	if !keys.IsArray() {
		return mrb.Raisef(mrb.ETypeError(), "wrong argument type %s (expected Array)", mrb.ClassName(mrb.ObjClass(keys)))
	}
	h := mrb.HashNew()
	if !m.hasNames() {
		return h.Value()
	}
	requested := rt.RArraySlice(keys)
	distinct := 0
	for i, name := range m.names[1:] {
		if !slices.Contains(m.names[1:i+1], name) {
			distinct++
			if distinct >= len(requested) {
				break
			}
		}
	}
	if distinct < len(requested) {
		return h.Value()
	}
	for _, key := range requested {
		if !key.IsSymbol() {
			return mrb.Raisef(mrb.ETypeError(), "wrong argument type %s (expected Symbol)", mrb.ClassName(mrb.ObjClass(key)))
		}
		group := m.namedIndex(mrb.SymString(key.Symbol()))
		if group < 0 {
			break
		}
		mrb.HashSet(h, key, mdGroup(mrb, m, group))
	}
	return h.Value()
}

func matchInteger(mrb *rt.MrbState, value rt.Value) (rt.Value, error) {
	if value.IsInteger() {
		return value, nil
	}
	return rt.Funcall(mrb, mrb.KernelModule().Value(), "__implicit", value, mrb.ClassGet("Integer").Value())
}

func appendMatchRange(mrb *rt.MrbState, values rt.Value, m *MatchData, r rt.Value) error {
	begin, err := rt.Funcall(mrb, r, "begin")
	if err != nil {
		return err
	}
	end, err := rt.Funcall(mrb, r, "end")
	if err != nil {
		return err
	}
	size := int64(m.Size())
	var from int64
	if !begin.IsNil() {
		n, err := matchInteger(mrb, begin)
		if err != nil {
			return err
		}
		if !n.IsInt() {
			return rt.ERangeError("%s out of range", mrb.Call(r, "inspect").String())
		}
		from = n.Int64()
		if from < 0 {
			from += size
		}
	}
	if from < 0 {
		return rt.ERangeError("%s out of range", mrb.Call(r, "inspect").String())
	}
	to := size - 1
	if !end.IsNil() {
		n, err := matchInteger(mrb, end)
		if err != nil {
			return err
		}
		if !n.IsInt() {
			return rt.ERangeError("%s out of range", mrb.Call(r, "inspect").String())
		}
		to = n.Int64()
		if to < 0 {
			to += size
		}
		excluded, err := rt.Funcall(mrb, r, "exclude_end?")
		if err != nil {
			return err
		}
		if excluded.Bool() && to >= 0 {
			to--
		}
	}
	if to >= int64(^uint(0)>>1)/8 {
		return rt.ERangeError("%s out of range", mrb.Call(r, "inspect").String())
	}
	for i := from; i <= to; i++ {
		mrb.AryPush(values, mdGroup(mrb, m, int(i)))
	}
	return nil
}
