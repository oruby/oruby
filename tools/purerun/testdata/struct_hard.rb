# Hard cases for Struct (no # class: header)

Point = Struct.new(:x, :y)
KwPoint = Struct.new(:x, :y, keyword_init: true)
PosOnly = Struct.new(:x, :y, keyword_init: false)
SubPoint = Class.new(Point) do
  def sum; x + y; end
end
CustomStruct = Struct.new(:a, :b) do
  def total; a + b; end
end
class ToIntOk; def to_int; 1; end; end

# --- Construction & keyword_init ---
t("new: missing args default to nil") { p = Point.new(1); [p.x, p.y] }
t("new: no args all nil") { p = Point.new; [p.x, p.y] }
t("new: too many args raises ArgumentError") { Point.new(1, 2, 3) }
t("new: keyword args accepted by default in Ruby 4") { p = Point.new(y: 2, x: 1); [p.x, p.y] }
t("new: keyword_init true accepts keywords") { p = KwPoint.new(y: 20, x: 10); [p.x, p.y] }
t("new: keyword_init true rejects positional") { KwPoint.new(1, 2) }
t("new: keyword_init true rejects unknown keyword") { KwPoint.new(z: 1) }
t("new: keyword_init false treats hash as positional") { p = PosOnly.new(x: 1); [p.x, p.y] }
t("keyword_init?: true false nil") { [KwPoint.keyword_init?, PosOnly.keyword_init?, Point.keyword_init?] }
t("new: duplicate member raises ArgumentError") { Struct.new(:a, :a) }
t("new: with block defines instance method") { CustomStruct.new(3, 4).total }
t("new: subclass inherits members and adds method") { s = SubPoint.new(2, 5); [s.x, s.y, s.sum] }
t("members: class and instance match") { [Point.members, Point.new.members] }
t("size: equals length and member count") { p = Point.new(1, 2); [p.size, p.length] }
t("[]: class shorthand constructs instance") { Point[3, 4].to_a }

# --- [] / []= ---
t("[]: symbol member") { Point.new(10, 20)[:x] }
t("[]: string member") { Point.new(10, 20)["y"] }
t("[]: positive integer index") { Point.new(10, 20)[1] }
t("[]: negative integer index") { Point.new(10, 20)[-1] }
t("[]: float index truncated") { Point.new(10, 20)[1.9] }
t("[]: to_int index") { Point.new(10, 20)[ToIntOk.new] }
t("[]: out of bounds raises IndexError") { Point.new(1, 2)[5] }
t("[]: negative out of bounds raises IndexError") { Point.new(1, 2)[-5] }
t("[]: unknown symbol raises NameError") { Point.new(1, 2)[:z] }
t("[]: unknown string raises NameError") { Point.new(1, 2)["z"] }
t("[]=: sets by symbol") { p = Point.new(1, 2); p[:x] = 9; p.x }
t("[]=: sets by string") { p = Point.new(1, 2); p["y"] = 8; p.y }
t("[]=: sets by negative index") { p = Point.new(1, 2); p[-1] = 7; p.y }
t("[]=: unknown member raises NameError") { Point.new(1, 2)[:z] = 1 }
t("[]=: out of bounds raises IndexError") { Point.new(1, 2)[5] = 1 }
t("[]=: frozen raises FrozenError") { Point.new(1, 2).freeze[:x] = 9 }
t("setter: frozen raises FrozenError") { Point.new(1, 2).freeze.x = 9 }

# --- values / to_a / to_h / values_at ---
t("values: returns array copy") { p = Point.new(1, 2); v = p.values; v[0] = 99; p.x }
t("to_a: matches values") { Point.new(1, 2).to_a }
t("to_h: without block") { Point.new(1, 2).to_h }
t("to_h: with block transforms pairs") { Point.new(1, 2).to_h { |k, v| [k.to_s, v * 10] } }
t("values_at: int and negative") { Point.new(10, 20).values_at(1, -2) }
t("values_at: range") { Point.new(10, 20).values_at(0..1) }
t("values_at: endless range") { Point.new(10, 20).values_at(1..) }
t("values_at: out of bounds raises IndexError") { Point.new(10, 20).values_at(5) }

# --- dig ---
t("dig: nested struct and hash and array") {
  p = Point.new({ a: [10, 20] }, 2)
  p.dig(:x, :a, 1)
}
t("dig: string member key") { Point.new(1, 2).dig("y") }
t("dig: integer member index") { Point.new(1, 2).dig(0) }
t("dig: missing member returns nil") { Point.new(1, 2).dig(:missing) }
t("dig: through nil returns nil") { Point.new(nil, 2).dig(:x, :foo) }
t("dig: non-diggable raises TypeError") { Point.new(42, 2).dig(:x, :foo) }

# --- deconstruct / deconstruct_keys ---
t("deconstruct: returns values array") { Point.new(3, 4).deconstruct }
t("deconstruct_keys: nil returns all members") { Point.new(3, 4).deconstruct_keys(nil) }
t("deconstruct_keys: subset of keys") { Point.new(3, 4).deconstruct_keys([:y]) }
t("deconstruct_keys: unknown key ignored") { Point.new(3, 4).deconstruct_keys([:x, :z]) }
t("pattern: array match") {
  case Point.new(1, 2)
  in [a, b] then a + b
  end
}
t("pattern: hash match") {
  case Point.new(1, 2)
  in { x: a, y: 2 } then a * 10
  end
}

# --- each / each_pair / select / filter ---
t("each: enumerator size") { Point.new(1, 2).each.size }
t("each: break with value") { Point.new(1, 2).each { |v| break :hit if v == 1 } }
t("each_pair: yields key and value") {
  out = []
  Point.new(10, 20).each_pair { |k, v| out << [k, v] }
  out
}
t("each_pair: without block returns Enumerator") { Point.new(1, 2).each_pair.class }
t("select: returns matching values") { Point.new(1, 2).select(&:even?) }
t("filter: without block returns Enumerator") { Point.new(1, 2).filter.class }

# --- == / eql? / hash / inspect / dup / clone ---
t("==: same class int vs float equal") { Point.new(1, 2) == Point.new(1.0, 2.0) }
t("eql?: same class int vs float not eql") { Point.new(1, 2).eql?(Point.new(1.0, 2.0)) }
t("==: different struct classes not equal") { Point.new(1, 2) == CustomStruct.new(1, 2) }
t("hash: equal structs share hash") { Point.new(1, 2).hash == Point.new(1, 2).hash }
t("self-ref: inspect handles cycle") {
  p = Point.new(1, nil)
  p.y = p
  p.inspect
}
t("self-ref: == handles equal cycles") {
  p1 = Point.new(1, nil); p1.y = p1
  p2 = Point.new(1, nil); p2.y = p2
  p1 == p2
}
t("dup: independent copy") {
  p = Point.new(1, 2)
  d = p.dup
  d.x = 9
  [p.x, d.x]
}
t("clone: preserves frozen state") { Point.new(1, 2).freeze.clone.frozen? }
