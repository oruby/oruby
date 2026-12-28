package pure

import "sort"

// IbisDefineAttributeMethods defines the attribute methods of every concrete
// Active Record model, in the order of their names, as the Ibis
// build capture did when it recorded their sources (orubyc boot evals). Rails
// joins a model's attribute methods into one class_eval string holding only
// the names no model before it generated, so the strings, and so their
// compiled entries, match only in the same order. Errors are ignored, as in
// Rails' own active_record.define_attribute_methods initializer: the app
// must boot with the database down; the methods are then defined on first
// use, interpreted.
func IbisDefineAttributeMethods(mrb *MrbState) error {
	obj := mrb.ObjectClass().Value()
	defer mrb.ClearExc()
	if v, err := mrb.Funcall(obj, "const_defined?", SymbolValue(mrb.Intern("ActiveRecord"))); err != nil || !v.Truthy() {
		return nil
	}
	ar, err := mrb.Funcall(obj, "const_get", SymbolValue(mrb.Intern("ActiveRecord")))
	if err != nil {
		return nil
	}
	base, err := mrb.Funcall(ar, "const_get", SymbolValue(mrb.Intern("Base")))
	if err != nil {
		return nil
	}
	models, err := mrb.Funcall(base, "descendants")
	if err != nil || !mrb.ArrayP(models) {
		return nil
	}
	n, err := mrb.Funcall(models, "size")
	if err != nil || !n.IsInt() {
		return nil
	}
	type model struct {
		v    Value
		name string
	}
	list := make([]model, 0, int(n.Int()))
	for i := 0; i < int(n.Int()); i++ {
		m := mrb.AryRef(models, i)
		name := ""
		if nv, err := mrb.Funcall(m, "name"); err == nil && nv.IsString() {
			name = nv.String()
		} else {
			mrb.ClearExc()
		}
		list = append(list, model{m, name})
	}
	// sort_by { |m| m.name.to_s }, as the capture (model names are unique)
	sort.SliceStable(list, func(i, j int) bool { return list[i].name < list[j].name })
	ai := len(mrb.gcArena)
	for _, e := range list { // models keeps them alive
		mrb.gcArena = mrb.gcArena[:ai]
		m := e.v
		if abs, err := mrb.Funcall(m, "abstract_class?"); err != nil || abs.Truthy() {
			mrb.ClearExc()
			continue
		}
		if _, err := mrb.Funcall(m, "define_attribute_methods"); err != nil {
			mrb.ClearExc()
		}
	}
	return nil
}
