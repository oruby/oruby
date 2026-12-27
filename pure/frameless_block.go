package pure

// initFramelessBlock marks the audited Go iterators compiled code may call
// frameless with a compiled block (methodFlagFramelessBlock): they read the
// block only through iterBlock/GetArgsBlock and inspect no frames. A Ruby
// redefinition replaces the entry, so it drops the mark.
func (mrb *MrbState) initFramelessBlock() {
	enumLike := []string{"each", "each_with_index", "each_with_object", "map", "collect", "flat_map", "collect_concat",
		"filter_map", "select", "filter", "reject", "find", "detect", "find_index", "any?", "all?", "none?", "one?",
		"count", "inject", "reduce", "group_by", "partition", "sort_by", "min_by", "max_by", "sum", "to_h", "uniq",
		"index_by", "each_slice", "each_cons", "zip", "tally_by", "find_all", "take_while", "drop_while", "chunk_while",
		"slice_when", "each_entry"}
	marks := []struct {
		cls   *RClass
		names []string
	}{
		{mrb.kernelModule, []string{"tap", "then", "yield_self", "catch", "loop"}},
		{mrb.basicObjectClass, []string{"instance_exec"}},
		{mrb.enumerableModule, enumLike},
		{mrb.arrayClass, append([]string{"each_index", "reverse_each", "map!", "collect!", "select!", "filter!",
			"reject!", "keep_if", "delete_if", "index", "rindex", "sort", "sort!", "sort_by!", "uniq!", "fetch",
			"delete", "max", "min", "sum", "product", "cycle", "bsearch", "bsearch_index", "fill"}, enumLike...)},
		{mrb.hashClass, append([]string{"each_pair", "each_key", "each_value", "select!", "filter!", "reject!",
			"keep_if", "delete_if", "transform_values", "transform_values!", "transform_keys", "transform_keys!",
			"merge", "merge!", "update", "fetch", "delete", "filter_map"}, enumLike...)},
		{mrb.rangeClass, append([]string{"step", "reverse_each"}, enumLike...)},
		{mrb.integerClass, []string{"times", "upto", "downto"}},
		{mrb.stringClass, []string{"each_line", "each_char", "each_byte", "each_codepoint", "each_grapheme_cluster"}},
	}
	for _, mk := range marks {
		if mk.cls == nil {
			continue
		}
		for _, name := range mk.names {
			sym := mrb.Intern(name)
			m, ok := mk.cls.mt.get(sym)
			if !ok || m.Func == nil || m.isNeedsFrame() || m.flags&methodFlagFramelessBlock != 0 {
				continue
			}
			m.flags |= methodFlagFramelessBlock
			mrb.DefineMethodRaw(mk.cls, sym, m)
		}
	}
}
