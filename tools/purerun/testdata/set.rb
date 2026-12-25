# class: Set
t("&: intersection") { (Set[1, 2, 3] & Set[2, 3, 4]).sort }
t("+: union") { (Set[1, 2] + Set[2, 3]).sort }
t("-: difference") { (Set[1, 2, 3] - Set[2]).sort }
t("<: missing check") { Set[1] < Set[1, 2] }
t("<<: add") { s = Set[1]; [s << 2, s.sort] }
t("<=: missing check") { Set[1] <= Set[1, 2] }
t("<=>: compare") { [Set[1] <=> Set[1, 2], Set[1] <=> Set[1], Set[1, 2] <=> Set[1]] }
t("==: equal") { [Set[1, 2] == Set[2, 1], Set[1] == [1]] }
t("===: member") { [Set[1, 2] === 2, Set[1, 2] === 9] }
t(">: missing check") { Set[1, 2] > Set[1] }
t(">=: missing check") { Set[1, 2] >= Set[1] }
t("[]: create") { Set[1, 2, 1].sort }
t("^: missing check") { (Set[1, 2] ^ Set[2, 3]).sort }
t("add: basic") { s = Set[1]; s.add(2); s.sort }
t("add?: basic") { s = Set[1]; [!s.add?(2).nil?, s.add?(2).nil?, s.sort] }
t("classify: missing check") { Set[1, 2, 3].classify(&:even?).transform_values(&:sort) }
t("clear: basic") { s = Set[1, 2]; [s.clear.empty?, s.size] }
t("collect!: missing check") { s = Set[1, 2]; s.collect! { |x| x * 2 }.sort }
t("compare_by_identity: basic") { s = Set[]; s.compare_by_identity; a = +"x"; b = +"x"; s.add(a); [s.compare_by_identity?, s.include?(a), s.include?(b)] }
t("compare_by_identity?: default") { Set[].compare_by_identity? }
t("delete: basic") { s = Set[1, 2]; s.delete(1); s.sort }
t("delete?: basic") { s = Set[1, 2]; [!s.delete?(1).nil?, s.delete?(9).nil?, s.sort] }
t("delete_if: basic") { s = Set[1, 2, 3]; s.delete_if(&:even?); s.sort }
t("difference: alias") { Set[1, 2, 3].difference([2]).sort }
t("disjoint?: basic") { [Set[1, 2].disjoint?(Set[3, 4]), Set[1, 2].disjoint?(Set[2, 3])] }
t("divide: missing check") { Set[1, 2, 3].divide { |a, b| (a - b).abs == 1 }.map(&:sort) }
t("each: basic") { r = []; Set[1, 2].each { |x| r << x }; r.sort }
t("empty?: basic") { [Set[].empty?, Set[1].empty?] }
t("eql?: basic") { [Set[1, 2].eql?(Set[2, 1]), Set[1].eql?(Set[1.0])] }
t("filter!: missing check") { s = Set[1, 2, 3]; s.filter!(&:even?); s.sort }
t("flatten: missing check") { Set[1, Set[2, 3]].flatten.sort }
t("flatten!: missing check") { s = Set[1, Set[2]]; s.flatten!; s.sort }
t("hash: stable") { [Set[1, 2].hash == Set[2, 1].hash, Set[1].hash.is_a?(Integer)] }
t("include?: basic") { [Set[1, 2].include?(2), Set[1, 2].include?(9)] }
t("inspect: basic") { Set[1].inspect }
t("intersect?: basic") { [Set[1, 2].intersect?(Set[2, 3]), Set[1, 2].intersect?(Set[3, 4])] }
t("intersection: alias") { Set[1, 2, 3].intersection([2, 3, 4]).sort }
t("join: missing check") { Set[1].join(",") }
t("keep_if: basic") { s = Set[1, 2, 3]; s.keep_if(&:odd?); s.sort }
t("length: alias") { Set[1, 2, 3].length }
t("map!: missing check") { s = Set[1, 2]; s.map! { |x| x + 1 }; s.sort }
t("member?: alias") { Set[1, 2].member?(1) }
t("merge: basic") { s = Set[1]; s.merge([2, 3]); s.sort }
t("proper_subset?: missing check") { Set[1].proper_subset?(Set[1, 2]) }
t("proper_superset?: missing check") { Set[1, 2].proper_superset?(Set[1]) }
t("reject!: basic") { s = Set[1, 2, 3]; [!s.reject!(&:even?).nil?, s.reject!(&:even?).nil?, s.sort] }
t("replace: missing check") { s = Set[1]; s.replace([2, 3]); s.sort }
t("reset: missing check") { s = Set[1, 2]; s.reset; s.sort }
t("select!: basic") { s = Set[1, 2, 3]; [!s.select!(&:even?).nil?, s.select!(&:even?).nil?, s.sort] }
t("size: basic") { [Set[].size, Set[1, 2].size] }
t("subset?: basic") { [Set[1].subset?(Set[1, 2]), Set[1, 3].subset?(Set[1, 2])] }
t("subtract: basic") { s = Set[1, 2, 3]; s.subtract([2]); s.sort }
t("superset?: basic") { [Set[1, 2].superset?(Set[1]), Set[1].superset?(Set[1, 2])] }
t("to_a: basic") { Set[1, 2].to_a.sort }
t("to_s: alias") { Set[1].to_s }
t("to_set: self") { s = Set[1]; s.to_set.equal?(s) }
t("union: alias") { Set[1, 2].union([2, 3]).sort }
t("|: union alias") { (Set[1] | Set[2]).sort }
