# Hard cases for Hash (no # class: header)

class SubHash < Hash; end

class ToHashOk
  def initialize(h); @h = h; end
  def to_hash; @h; end
end

class ToHashBad
  def to_hash; [1, 2]; end
end

class ToHashMutate
  def initialize(target, h); @target = target; @h = h; end
  def to_hash; @target.clear; @h; end
end

class EqKey
  attr_reader :id, :tag
  def initialize(id, tag); @id = id; @tag = tag; end
  def ==(other); other.is_a?(EqKey) && @id == other.id; end
  def eql?(other); other.is_a?(EqKey) && @id == other.id; end
  def hash; @id.hash; end
  def inspect; "K(#{@id},#{@tag})"; end
end

class MutKey
  attr_accessor :v
  def initialize(v); @v = v; end
  def ==(other); other.is_a?(MutKey) && @v == other.v; end
  def eql?(other); other.is_a?(MutKey) && @v == other.v; end
  def hash; @v.hash; end
  def inspect; "M(#{@v})"; end
end

# --- Equal keys (1 vs 1.0, -0.0 vs 0.0, custom eql?/hash) ---
t("[]=: 1 and 1.0 are distinct hash keys") {
  h = { 1 => :int, 1.0 => :float }
  [h.size, h[1], h[1.0]]
}
t("[]=: -0.0 and 0.0 are equal hash keys") {
  h = { 0.0 => :pos, -0.0 => :neg }
  [h.size, h.keys.map(&:to_s), h[0.0]]
}
t("[]=: custom eql? keeps original key object") {
  k1 = EqKey.new(1, :first)
  k2 = EqKey.new(1, :second)
  h = {}
  h[k1] = 10
  h[k2] = 20
  [h.size, h.keys.first.inspect, h[k1]]
}
t("merge: preserves lhs key object and insertion order") {
  h1 = { EqKey.new(1, :a) => 1, EqKey.new(2, :b) => 2 }
  h2 = { EqKey.new(2, :c) => 20, EqKey.new(3, :d) => 30 }
  r = h1.merge(h2)
  r.map { |k, v| [k.inspect, v] }
}
t("merge: with block combines duplicate values") {
  h1 = { a: 1, b: 2 }
  h2 = { b: 20, c: 30 }
  h1.merge(h2) { |k, old_v, new_v| "#{k}:#{old_v}+#{new_v}" }
}
t("merge: multiple hash arguments") {
  { a: 1 }.merge({ b: 2 }, { a: 10, c: 3 })
}
t("merge!: multiple hash arguments with block") {
  h = { a: 1 }
  h.merge!({ b: 2 }, { a: 10, b: 20 }) { |k, o, n| o + n }
}
t("merge: to_hash object") {
  { a: 1 }.merge(ToHashOk.new({ b: 2 }))
}
t("merge: to_hash returning wrong type") {
  { a: 1 }.merge(ToHashBad.new)
}
t("merge!: to_hash mutating receiver") {
  h = { a: 1 }
  h.merge!(ToHashMutate.new(h, { b: 2 }))
}
t("rehash: finds mutated key after rehash") {
  k = MutKey.new(1)
  h = { k => :ok }
  k.v = 2
  before = h[k]
  h.rehash
  after = h[k]
  [before, after]
}

# --- String key dedup / freezing ---
t("[]=: unfrozen string key is duped and frozen") {
  k = +"hello"
  h = { k => 1 }
  stored = h.keys.first
  k << "!"
  [stored, stored.frozen?, h["hello"], h["hello!"]]
}

# --- Control flow: break / next / return / exception mid-iteration ---
t("transform_keys!: exception mid-iteration receiver state") {
  h = { a: 1, b: 2, c: 3 }
  err = nil
  begin
    h.transform_keys! { |k| raise "boom" if k == :c; k.to_s }
  rescue RuntimeError => e
    err = e.message
  end
  [err, h]
}
t("transform_values!: exception mid-iteration receiver state") {
  h = { a: 1, b: 2, c: 3 }
  err = nil
  begin
    h.transform_values! { |v| raise "boom" if v == 3; v * 10 }
  rescue RuntimeError => e
    err = e.message
  end
  [err, h]
}
t("reject!: exception mid-iteration receiver state") {
  h = { a: 1, b: 2, c: 3, d: 4 }
  err = nil
  begin
    h.reject! { |k, v| raise "boom" if k == :c; v.odd? }
  rescue RuntimeError => e
    err = e.message
  end
  [err, h]
}
t("select!: exception mid-iteration receiver state") {
  h = { a: 1, b: 2, c: 3, d: 4 }
  err = nil
  begin
    h.select! { |k, v| raise "boom" if k == :c; v.even? }
  rescue RuntimeError => e
    err = e.message
  end
  [err, h]
}
t("delete_if: exception mid-iteration receiver state") {
  h = { a: 1, b: 2, c: 3, d: 4 }
  err = nil
  begin
    h.delete_if { |k, v| raise "boom" if k == :c; v.odd? }
  rescue RuntimeError => e
    err = e.message
  end
  [err, h]
}
t("keep_if: exception mid-iteration receiver state") {
  h = { a: 1, b: 2, c: 3, d: 4 }
  err = nil
  begin
    h.keep_if { |k, v| raise "boom" if k == :c; v.even? }
  rescue RuntimeError => e
    err = e.message
  end
  [err, h]
}
t("each: break with value") {
  { a: 1, b: 2, c: 3 }.each { |k, v| break k if v == 2 }
}
t("each: return from lambda") {
  f = -> {
    { a: 1, b: 2 }.each { |k, v| return v * 100 if k == :b }
    :after
  }
  f.call
}

# --- Mutating receiver inside block ---
t("each: delete current key inside block") {
  h = { a: 1, b: 2, c: 3 }
  seen = []
  h.each { |k, v| seen << k; h.delete(k) if k == :b }
  [seen, h]
}
t("each: adding new key inside block raises RuntimeError") {
  h = { a: 1, b: 2 }
  h.each { |k, _| h[:c] = 3 if k == :a }
}
t("delete_if: deleting other key inside block") {
  h = { a: 1, b: 2, c: 3 }
  r = h.delete_if { |k, _| h.delete(:c) if k == :a; k == :b }
  [r, h]
}

# --- default and default_proc ---
t("default_proc: dig uses default_proc") {
  h = Hash.new { |hash, k| hash[k] = { nested: k } }
  h.dig(:foo, :nested)
}
t("default_proc: values_at invokes default_proc") {
  calls = []
  h = Hash.new { |_, k| calls << k; k.to_s }
  h[:a] = "A"
  [h.values_at(:a, :b, :c), calls]
}
t("default_proc: fetch ignores default_proc when key missing") {
  h = Hash.new { :from_proc }
  h.fetch(:missing)
}
t("default_proc: slice does not trigger default_proc") {
  called = false
  h = Hash.new { called = true; :x }
  h[:a] = 1
  [h.slice(:a, :b), called]
}
t("default_proc: dup preserves default_proc") {
  h = Hash.new { |_, k| k * 2 }
  d = h.dup
  [d[5], d.default_proc.nil?]
}
t("default_proc: merge does not copy default_proc") {
  h1 = Hash.new { :from_proc }
  h1[:a] = 1
  r = h1.merge(b: 2)
  [r[:c], r.default_proc]
}
t("default: value returned for missing key in []") {
  h = Hash.new(99)
  [h[:missing], h.key?(:missing)]
}
t("default: transform_values does not preserve default") {
  h = Hash.new(99)
  h[:a] = 1
  r = h.transform_values { |v| v + 1 }
  [r[:a], r[:missing], r.default]
}
t("default: []= nil clears default_proc") {
  h = Hash.new { :proc }
  h.default = 42
  [h.default, h.default_proc, h[:x]]
}
t("default_proc=: nil clears default") {
  h = Hash.new(42)
  h.default_proc = nil
  [h.default, h.default_proc, h[:x]]
}

# --- compare_by_identity ---
t("compare_by_identity: distinct equal strings") {
  h = {}.compare_by_identity
  k1 = +"x"
  k2 = +"x"
  h[k1] = 1
  h[k2] = 2
  [h.size, h[k1], h[k2], h["x"]]
}
t("compare_by_identity: dup preserves identity flag") {
  h = {}.compare_by_identity
  k1 = +"x"
  h[k1] = 1
  d = h.dup
  [d.compare_by_identity?, d[k1], d[+"x"]]
}
t("compare_by_identity: merge keeps receiver identity") {
  h = {}.compare_by_identity
  k1 = +"x"
  h[k1] = 1
  r = h.merge(+"x" => 2)
  [r.compare_by_identity?, r.size, r[k1]]
}
t("compare_by_identity: invert returns normal hash") {
  h = {}.compare_by_identity
  h[+"a"] = 1
  r = h.invert
  r.compare_by_identity?
}
t("compare_by_identity: frozen raises FrozenError") {
  {}.freeze.compare_by_identity
}

# --- Frozen receivers (including no-ops) ---
t("clear: frozen empty raises FrozenError") { {}.freeze.clear }
t("delete: frozen missing key raises FrozenError") { {}.freeze.delete(:missing) }
t("compact!: frozen no nils raises FrozenError") { { a: 1 }.freeze.compact! }
t("reject!: frozen no matches raises FrozenError") { { a: 1 }.freeze.reject! { false } }
t("merge!: frozen empty raises FrozenError") { {}.freeze.merge!({}) }
t("transform_keys!: frozen empty raises FrozenError") { {}.freeze.transform_keys! { |k| k } }

# --- Subclasses ---
t("select: subclass returns Hash") { SubHash[:a, 1, :b, 2].select { |_, v| v == 1 }.class }
t("merge: subclass returns subclass") { SubHash[:a, 1].merge(b: 2).class }
t("transform_values: subclass returns Hash") { SubHash[:a, 1].transform_values { |v| v + 1 }.class }
t("slice: subclass returns Hash") { SubHash[:a, 1, :b, 2].slice(:a).class }
t("invert: subclass returns Hash") { SubHash[:a, 1].invert.class }

# --- assoc / rassoc ---
t("assoc: finds key and returns pair") { { a: 1, b: 2 }.assoc(:b) }
t("assoc: missing returns nil") { { a: 1 }.assoc(:z) }
t("assoc: matches with == not eql? (1 vs 1.0)") { { 1 => :int }.assoc(1.0) }
t("rassoc: finds value and returns first pair") { { a: 1, b: 2, c: 2 }.rassoc(2) }
t("rassoc: matches with == (1 vs 1.0)") { { a: 1 }.rassoc(1.0) }
t("rassoc: missing returns nil") { { a: 1 }.rassoc(99) }

# --- transform_keys / transform_values / except / slice / fetch_values ---
t("transform_keys: hash mapping") { { a: 1, b: 2, c: 3 }.transform_keys(a: :x, b: :y) }
t("transform_keys: hash mapping with block") { { a: 1, b: 2, c: 3 }.transform_keys(a: :x) { |k| k.to_s.upcase } }
t("transform_keys: duplicate target keeps last") { { a: 1, b: 2 }.transform_keys { :same } }
t("transform_keys: without block returns Enumerator") { { a: 1 }.transform_keys.class }
t("transform_values: without block returns Enumerator") { { a: 1 }.transform_values.class }
t("fetch_values: with block for missing keys") {
  { a: 1, b: 2 }.fetch_values(:a, :c, :b) { |k| "miss:#{k}" }
}
t("except: missing keys ignored") { { a: 1, b: 2 }.except(:b, :z) }
t("slice: order follows arguments") { { a: 1, b: 2, c: 3 }.slice(:c, :a, :missing) }
t("flatten: default level 1") { { a: [1, [2]], b: 3 }.flatten }
t("flatten: level 2") { { a: [1, [2]], b: 3 }.flatten(2) }
t("flatten: float level truncated") { { a: [1, [2]] }.flatten(1.9) }

# --- Return value with vs without block ---
t("delete: with block called when missing") {
  h = { a: 1 }
  [h.delete(:z) { |k| "miss:#{k}" }, h]
}
t("reject!: returns nil when nothing deleted") { { a: 1, b: 2 }.reject! { false } }
t("select!: returns nil when nothing deleted") { { a: 1, b: 2 }.select! { true } }
t("compact!: returns nil when no nils") { { a: 1, b: 2 }.compact! }
t("keep_if: returns self when nothing deleted") {
  h = { a: 1 }
  h.keep_if { true }.equal?(h)
}
t("each: enumerator size") { { a: 1, b: 2, c: 3 }.each.size }
t("each_key: enumerator next and rewind") {
  e = { a: 1, b: 2 }.each_key
  x = e.next
  e.rewind
  y = e.next
  [x, y]
}

# --- Self-referential hashes ---
t("self-ref: inspect") {
  h = { a: 1 }
  h[:self] = h
  h.inspect
}
t("self-ref: == equal cyclic hashes") {
  h1 = { a: 1 }; h1[:self] = h1
  h2 = { a: 1 }; h2[:self] = h2
  h1 == h2
}
t("self-ref: dig follows cycle") {
  h = {}
  h[:s] = h
  h.dig(:s, :s, :s) == h
}

# --- Hash.[] / keywords / capacity ---
t("new: capacity keyword") { Hash.new(capacity: 16).size }
t("new: capacity negative raises ArgumentError") { Hash.new(capacity: -1) }
t("new: default and block raises ArgumentError") { Hash.new(1) { 2 } }
t("[]: odd number of args raises ArgumentError") { Hash[1, 2, 3] }
t("[]: array of pairs") { Hash[[[:a, 1], [:b, 2]]] }
t("chain: transform_keys transform_values compact sort to_h") {
  { c: 1, a: nil, b: 2 }.compact.transform_keys(&:to_s).transform_values { |v| v * 10 }.sort.to_h
}
