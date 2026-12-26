# Hard cases for Set (no # class: header)

class SubSet < Set; end

class SetEqKey
  attr_reader :id, :tag
  def initialize(id, tag); @id = id; @tag = tag; end
  def ==(other); other.is_a?(SetEqKey) && @id == other.id; end
  def eql?(other); other.is_a?(SetEqKey) && @id == other.id; end
  def hash; @id.hash; end
  def inspect; "SK(#{@id},#{@tag})"; end
end

class SetMutKey
  attr_accessor :v
  def initialize(v); @v = v; end
  def ==(other); other.is_a?(SetMutKey) && @v == other.v; end
  def eql?(other); other.is_a?(SetMutKey) && @v == other.v; end
  def hash; @v.hash; end
end

# --- Construction ---
t("new: empty set") { s = Set.new; [s.size, s.empty?] }
t("new: from range") { Set.new(1..4).to_a.sort }
t("new: with block transforms elements") { Set.new([1, 2, 3]) { |x| x * 10 }.to_a.sort }
t("new: deduplicates equal elements") { Set.new([1, 2, 1, 3, 2]).size }
t("[]: literal constructor") { Set[3, 1, 2].to_a.sort }
t("new: 1 and 1.0 are distinct") { Set[1, 1.0].size }
t("new: -0.0 and 0.0 are equal") { Set[-0.0, 0.0].size }

# --- Mutation: add / delete / clear / replace / merge / subtract / reset ---
t("add: returns self") { s = Set.new; s.add(1).equal?(s) }
t("<<: alias for add") { s = Set.new; (s << 1 << 2).size }
t("add?: returns self when new") { s = Set.new; s.add?(1).equal?(s) }
t("add?: returns nil when already present") { Set[1].add?(1) }
t("delete: returns self when removed") { s = Set[1, 2]; [s.delete(1).equal?(s), s.to_a] }
t("delete: returns self when missing") { s = Set[1]; s.delete(9).equal?(s) }
t("delete?: returns self when removed") { s = Set[1, 2]; s.delete?(1).equal?(s) }
t("delete?: returns nil when missing") { Set[1].delete?(9) }
t("merge: adds elements from enumerable") { Set[1, 2].merge([2, 3, 4]).to_a.sort }
t("subtract: removes elements from enumerable") { Set[1, 2, 3].subtract([2, 4]).to_a.sort }
t("replace: swaps contents") { s = Set[1, 2]; s.replace([3, 4]).to_a.sort }
t("clear: empties set") { s = Set[1, 2]; s.clear; s.empty? }
t("reset: finds mutated key after reset") {
  k = SetMutKey.new(1)
  s = Set[k]
  k.v = 2
  before = s.include?(k)
  s.reset
  [before, s.include?(k)]
}

# --- Filtering & exception mid-iteration ---
t("reject!: returns nil when unchanged") { Set[1, 2].reject! { false } }
t("reject!: returns self when changed") { s = Set[1, 2, 3]; [s.reject!(&:even?).equal?(s), s.to_a] }
t("select!: returns nil when unchanged") { Set[1, 2].select! { true } }
t("select!: returns self when changed") { s = Set[1, 2, 3]; [s.select!(&:odd?).equal?(s), s.to_a] }
t("filter!: returns nil when unchanged") { Set[1, 2].filter! { true } }
t("delete_if: returns self when unchanged") { s = Set[1, 2]; s.delete_if { false }.equal?(s) }
t("keep_if: returns self when unchanged") { s = Set[1, 2]; s.keep_if { true }.equal?(s) }
t("reject!: without block returns Enumerator") { Set[1, 2].reject!.class }
t("select!: without block returns Enumerator") { Set[1, 2].select!.class }
t("delete_if: without block returns Enumerator") { Set[1, 2].delete_if.class }
t("keep_if: without block returns Enumerator") { Set[1, 2].keep_if.class }
t("reject!: exception mid-iteration") {
  s = Set[1, 2, 3]
  err = nil
  begin
    s.reject! { |x| raise "boom" if x == 3; x == 1 }
  rescue RuntimeError => e
    err = e.message
  end
  [err, s.include?(1), s.include?(2), s.include?(3)]
}

# --- Set algebra ---
t("|: union") { (Set[1, 2] | [2, 3]).to_a.sort }
t("+: union alias") { (Set[1, 2] + [2, 3]).to_a.sort }
t("&: intersection") { (Set[1, 2, 3] & [2, 3, 4]).to_a.sort }
t("-: difference") { (Set[1, 2, 3] - [2]).to_a.sort }
t("^: symmetric difference") { (Set[1, 2] ^ [2, 3]).to_a.sort }
t("union: multiple args") { Set[1].union([2], [3]).to_a.sort }
t("intersection: multiple args") { Set[1, 2, 3].intersection([2, 3], [3, 4]).to_a.sort }
t("difference: multiple args") { Set[1, 2, 3, 4].difference([1], [3]).to_a.sort }

# --- Comparisons / subsets / disjoint / intersect ---
t("subset?: proper and equal") { [Set[1].subset?(Set[1, 2]), Set[1, 2].subset?(Set[1, 2])] }
t("proper_subset?: proper vs equal") { [Set[1].proper_subset?(Set[1, 2]), Set[1, 2].proper_subset?(Set[1, 2])] }
t("superset?: proper and equal") { [Set[1, 2].superset?(Set[1]), Set[1, 2].superset?(Set[1, 2])] }
t("proper_superset?: proper vs equal") { [Set[1, 2].proper_superset?(Set[1]), Set[1, 2].proper_superset?(Set[1, 2])] }
t("<: strict subset operator") { [Set[1] < Set[1, 2], Set[1] < Set[1]] }
t("<=: subset operator") { [Set[1] <= Set[1, 2], Set[1] <= Set[1]] }
t(">: strict superset operator") { [Set[1, 2] > Set[1], Set[1] > Set[1]] }
t(">=: superset operator") { [Set[1, 2] >= Set[1], Set[1] >= Set[1]] }
t("<=>: subset equal superset incomparable") {
  [Set[1] <=> Set[1, 2], Set[1, 2] <=> Set[1, 2], Set[1, 2] <=> Set[1], Set[1] <=> Set[2]]
}
t("subset?: non-Set raises ArgumentError") { Set[1].subset?([1, 2]) }
t("disjoint?: true and false") { [Set[1, 2].disjoint?(Set[3, 4]), Set[1, 2].disjoint?(Set[2, 3])] }
t("intersect?: true and false") { [Set[1, 2].intersect?(Set[2, 3]), Set[1, 2].intersect?(Set[3, 4])] }

# --- Equality & custom eql?/hash ---
t("==: order independent") { Set[1, 2, 3] == Set[3, 1, 2] }
t("eql?: equal sets") { Set[1, 2].eql?(Set[2, 1]) }
t("hash: equal sets share hash") { Set[1, 2].hash == Set[2, 1].hash }
t("==: 1 vs 1.0 distinct") { Set[1] == Set[1.0] }
t("eql?: custom eql? keeps first element") {
  s = Set[SetEqKey.new(1, :a), SetEqKey.new(1, :b)]
  [s.size, s.first.inspect]
}
t("===: checks membership") { [Set[1, 2] === 2, Set[1, 2] === 3] }

# --- classify / divide / flatten / map! / join / to_set ---
t("classify: groups by block") {
  c = Set[1, 2, 3, 4].classify { |x| x.even? ? :even : :odd }
  [c[:even].to_a.sort, c[:odd].to_a.sort]
}
t("divide: 1-arg block partitions") {
  Set[1, 2, 3, 4].divide { |x| x % 2 }.map { |g| g.to_a.sort }.sort
}
t("divide: 2-arg block adjacency") {
  Set[1, 2, 4, 5, 9].divide { |a, b| (a - b).abs == 1 }.map { |g| g.to_a.sort }.sort
}
t("flatten: nested sets") { Set[1, Set[2, Set[3]]].flatten.to_a.sort }
t("flatten!: returns nil when nothing flattened") { Set[1, 2].flatten! }
t("flatten: self-referential raises ArgumentError") {
  s = Set[1]
  s.add(s)
  s.flatten
}
t("collect!: transforms in place") { Set[1, 2, 3].collect! { |x| x * 2 }.to_a.sort }
t("map!: without block returns Enumerator") { Set[1, 2].map!.class }
t("join: joins with separator") { Set["a", "b"].join(",") }
t("to_set: returns self on Set") { s = Set[1, 2]; s.to_set.equal?(s) }
t("to_set: returns Set copy on subclass") { SubSet[1, 2].to_set.class }

# --- Frozen / compare_by_identity / each ---
t("add: frozen raises FrozenError") { Set[1].freeze.add(2) }
t("delete: frozen missing raises FrozenError") { Set[1].freeze.delete(9) }
t("clear: frozen empty raises FrozenError") { Set.new.freeze.clear }
t("compare_by_identity: distinct equal strings") {
  s = Set.new.compare_by_identity
  a = +"x"; b = +"x"
  s << a << b
  [s.compare_by_identity?, s.size, s.include?(a), s.include?(+"x")]
}
t("each: enumerator size") { Set[1, 2, 3].each.size }
t("each: break with value") { Set[1, 2, 3].each { |x| break :found if x == 2 } }
