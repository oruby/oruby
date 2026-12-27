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

// initFastMethodFlags marks audited 0-arg leaf core Go methods with
// methodFlagNoFL | methodFlagLeaf so SEND0/SSEND0 call sites can skip
// mrb.fl save/restore and fs.regs refresh. A Ruby redefinition replaces the
// method table entry and drops the flags automatically.
func (mrb *MrbState) initFastMethodFlags() {
	marks := []struct {
		cls   *RClass
		names []string
	}{
		{mrb.integerClass, []string{"to_i", "to_int", "to_f", "hash", "succ", "pred",
			"even?", "odd?", "zero?", "positive?", "negative?", "abs", "magnitude",
			"ord", "numerator", "denominator", "~", "bit_length", "size", "-@"}},
		{mrb.floatClass, []string{"to_f", "to_i", "to_int", "abs", "magnitude",
			"positive?", "negative?", "to_s", "inspect", "nan?", "finite?", "infinite?",
			"hash", "zero?"}},
		{mrb.stringClass, []string{"size", "length", "bytesize", "empty?", "ord",
			"upcase", "downcase", "capitalize", "swapcase", "strip", "lstrip", "rstrip",
			"chop", "reverse", "bytes", "chars", "codepoints", "ascii_only?",
			"valid_encoding?", "encoding", "hash"}},
		{mrb.arrayClass, []string{"size", "length", "empty?", "reverse", "compact"}},
		{mrb.hashClass, []string{"size", "length", "empty?", "keys", "values", "compact"}},
		{mrb.symbolClass, []string{"to_sym", "intern", "to_s", "id2name", "name",
			"empty?", "length", "size", "hash"}},
		{mrb.procClass, []string{"arity", "lambda?", "to_proc", "hash"}},
		{mrb.kernelModule, []string{"object_id", "itself", "freeze", "frozen?", "nil?", "class"}},
		{mrb.basicObjectClass, []string{"!"}},
		{mrb.rangeClass, []string{"begin", "end", "first", "last", "exclude_end?", "size"}},
	}
	for _, mk := range marks {
		if mk.cls == nil {
			continue
		}
		for _, name := range mk.names {
			sym := mrb.Intern(name)
			m, ok := mk.cls.mt.get(sym)
			if !ok || m.Func == nil || m.isNeedsFrame() || m.Aspec != ArgsNone() {
				continue
			}
			m.flags |= methodFlagNoFL | methodFlagLeaf
			mrb.DefineMethodRaw(mk.cls, sym, m)
		}
	}
}
