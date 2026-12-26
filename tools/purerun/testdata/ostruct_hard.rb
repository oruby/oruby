require "ostruct"

class SubOS < OpenStruct
  def full; "#{first} #{last}"; end
end

# --- Construction ---
t("new: empty openstruct") { OpenStruct.new.to_h }
t("new: from symbol hash") { o = OpenStruct.new(a: 1, b: "two"); [o.a, o.b] }
t("new: from string hash") { o = OpenStruct.new("x" => 10, "y" => 20); [o.x, o.y] }
t("new: from nil is empty") { OpenStruct.new(nil).to_h }
t("new: from another OpenStruct copies fields") {
  a = OpenStruct.new(x: 1)
  b = OpenStruct.new(a)
  b.x = 2
  [a.x, b.x]
}
t("new: subclass adds method") { SubOS.new(first: "Ada", last: "Lovelace").full }
t("new: invalid integer arg raises") { OpenStruct.new(42) }

# --- Dynamic readers & writers ---
t("reader: unset field returns nil") { OpenStruct.new.missing }
t("writer: creates field and reader") { o = OpenStruct.new; o.foo = 99; o.foo }
t("writer: overwrites existing field") { o = OpenStruct.new(a: 1); o.a = 2; o.a }
t("writer: sets nil value") { o = OpenStruct.new(a: 1); o.a = nil; [o.a, o.to_h] }
t("writer: sets false value") { o = OpenStruct.new; o.flag = false; [o.flag, o.to_h] }
t("reader: predicate-like name via []=") { o = OpenStruct.new; o[:"ok?"] = true; o[:"ok?"] }

# --- [] / []= ---
t("[]: symbol key") { OpenStruct.new(a: 10)[:a] }
t("[]: string key") { OpenStruct.new(a: 10)["a"] }
t("[]: missing key returns nil") { OpenStruct.new(a: 10)[:z] }
t("[]=: symbol key creates reader") { o = OpenStruct.new; o[:k] = 7; o.k }
t("[]=: string key creates reader") { o = OpenStruct.new; o["m"] = 8; o.m }
t("[]=: colliding Object method :class accessible via []") {
  o = OpenStruct.new
  o[:class] = :custom
  [o[:class], o.class == OpenStruct]
}
t("[]=: colliding :method accessible via []") {
  o = OpenStruct.new(method: "POST")
  o[:method]
}
t("[]=: colliding :display accessible via []") {
  o = OpenStruct.new(display: "screen")
  o[:display]
}

# --- delete_field ---
t("delete_field: removes field and returns value") {
  o = OpenStruct.new(a: 1, b: 2)
  v = o.delete_field(:a)
  [v, o.a, o.to_h]
}
t("delete_field: accepts string name") {
  o = OpenStruct.new(a: 1)
  [o.delete_field("a"), o.to_h]
}
t("delete_field: missing field raises NameError") {
  OpenStruct.new(a: 1).delete_field(:nope)
}
t("delete_field: with block on missing") {
  OpenStruct.new(a: 1).delete_field(:nope) { |k| "miss:#{k}" }
}
t("delete_field: after delete field responds false") {
  o = OpenStruct.new(a: 1)
  o.delete_field(:a)
  o.respond_to?(:a)
}

# --- dig ---
t("dig: nested OpenStruct hash array") {
  o = OpenStruct.new(user: OpenStruct.new(tags: ["a", { name: "b" }]))
  o.dig(:user, :tags, 1, :name)
}
t("dig: string key") { OpenStruct.new(a: 42).dig("a") }
t("dig: missing key returns nil") { OpenStruct.new(a: 1).dig(:b, :c) }
t("dig: through nil returns nil") { OpenStruct.new(a: nil).dig(:a, :b) }
t("dig: non-diggable raises TypeError") { OpenStruct.new(a: 42).dig(:a, :b) }

# --- to_h / each_pair ---
t("to_h: returns symbol-keyed hash copy") {
  o = OpenStruct.new("a" => 1, b: 2)
  h = o.to_h
  h[:a] = 99
  [h, o.a]
}
t("to_h: with block transforms pairs") {
  OpenStruct.new(a: 1, b: 2).to_h { |k, v| [k.to_s, v * 10] }
}
t("to_h: empty returns {}") { OpenStruct.new.to_h }
t("each_pair: yields symbol key and value") {
  out = []
  ret = OpenStruct.new(a: 1, b: 2).each_pair { |k, v| out << [k, v] }
  [ret.is_a?(OpenStruct), out]
}
t("each_pair: without block returns Enumerator") {
  e = OpenStruct.new(a: 1, b: 2).each_pair
  [e.class, e.to_a]
}
t("each_pair: break with value") {
  OpenStruct.new(a: 1, b: 2, c: 3).each_pair { |k, v| break k if v == 2 }
}

# --- == / eql? / hash / cycles ---
t("==: equal OpenStructs") { OpenStruct.new(a: 1, b: 2) == OpenStruct.new(b: 2, a: 1) }
t("==: different values not equal") { OpenStruct.new(a: 1) == OpenStruct.new(a: 2) }
t("==: int vs float values equal") { OpenStruct.new(a: 1) == OpenStruct.new(a: 1.0) }
t("eql?: int vs float values not eql") { OpenStruct.new(a: 1).eql?(OpenStruct.new(a: 1.0)) }
t("==: non-OpenStruct returns false") { OpenStruct.new(a: 1) == { a: 1 } }
t("==: subclass equal to OpenStruct with same fields") {
  OpenStruct.new(first: "A", last: "B") == SubOS.new(first: "A", last: "B")
}
t("hash: equal OpenStructs share hash") {
  OpenStruct.new(a: 1, b: 2).hash == OpenStruct.new(b: 2, a: 1).hash
}
t("hash: usable as Hash key") {
  h = { OpenStruct.new(a: 1) => :ok }
  h[OpenStruct.new(a: 1)]
}
t("self-ref: inspect handles cycle") {
  o = OpenStruct.new(a: 1)
  o.self = o
  o.inspect
}
t("self-ref: == handles equal cycles") {
  a = OpenStruct.new(v: 1); a.s = a
  b = OpenStruct.new(v: 1); b.s = b
  a == b
}

# --- freeze / dup / clone / respond_to? / inspect / Marshal ---
t("freeze: setting existing field raises FrozenError") {
  OpenStruct.new(a: 1).freeze.a = 2
}
t("freeze: setting new field raises FrozenError") {
  OpenStruct.new(a: 1).freeze.b = 2
}
t("freeze: []= raises FrozenError") {
  OpenStruct.new(a: 1).freeze[:a] = 2
}
t("freeze: delete_field raises FrozenError") {
  OpenStruct.new(a: 1).freeze.delete_field(:a)
}
t("freeze: reading existing field works") {
  OpenStruct.new(a: 42).freeze.a
}
t("freeze: reading unset field returns nil") {
  OpenStruct.new(a: 1).freeze.missing
}
t("dup: independent copy") {
  a = OpenStruct.new(x: 1)
  b = a.dup
  b.x = 2
  [a.x, b.x]
}
t("clone: preserves frozen state") {
  OpenStruct.new(x: 1).freeze.clone.frozen?
}
t("respond_to?: existing field reader and writer") {
  o = OpenStruct.new(foo: 1)
  [o.respond_to?(:foo), o.respond_to?(:foo=)]
}
t("respond_to?: unset field is false") {
  OpenStruct.new.respond_to?(:nope)
}
t("inspect: empty openstruct") { OpenStruct.new.inspect }
t("inspect: with fields") { OpenStruct.new(a: 1, b: "x").inspect }
t("to_s: matches inspect") { o = OpenStruct.new(a: 1); o.to_s == o.inspect }
t("Marshal: roundtrip OpenStruct") {
  o = OpenStruct.new(a: 1, b: [2, 3])
  r = Marshal.load(Marshal.dump(o))
  [r.class, r == o]
}
t("Marshal: roundtrip empty OpenStruct") {
  r = Marshal.load(Marshal.dump(OpenStruct.new))
  [r.class, r.to_h]
}
t("chain: new to_h transform_values") {
  OpenStruct.new(a: 1, b: 2).to_h.transform_values { |v| v * 10 }
}
