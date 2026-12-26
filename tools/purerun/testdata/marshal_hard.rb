require "stringio"

MarshalStruct = Struct.new(:a, :b)

class MarshalIvars
  attr_accessor :x, :y
  def initialize(x, y); @x = x; @y = y; end
  def ==(other); other.is_a?(MarshalIvars) && @x == other.x && @y == other.y; end
end

class MarshalCustom
  attr_reader :data
  def initialize(data); @data = data; end
  def marshal_dump; { v: @data }; end
  def marshal_load(h); @data = h[:v]; end
end

class MarshalLegacy
  attr_reader :s
  def initialize(s); @s = s; end
  def _dump(_limit); @s.reverse; end
  def self._load(str); new(str.reverse); end
end

# --- Constants & header ---
t("MAJOR_VERSION: is 4") { Marshal::MAJOR_VERSION }
t("MINOR_VERSION: is 8") { Marshal::MINOR_VERSION }
t("dump: header bytes are [4, 8]") { Marshal.dump(nil).bytes.first(2) }

# --- Primitives round-trip ---
t("roundtrip: nil") { Marshal.load(Marshal.dump(nil)) }
t("roundtrip: true") { Marshal.load(Marshal.dump(true)) }
t("roundtrip: false") { Marshal.load(Marshal.dump(false)) }
t("roundtrip: 0") { Marshal.load(Marshal.dump(0)) }
t("roundtrip: negative int") { Marshal.load(Marshal.dump(-12345)) }
t("roundtrip: fixnum boundary 2**30") { Marshal.load(Marshal.dump(2**30)) }
t("roundtrip: fixnum boundary 2**62") { Marshal.load(Marshal.dump(2**62)) }
t("roundtrip: positive bignum 2**100") { Marshal.load(Marshal.dump(2**100)) }
t("roundtrip: negative bignum -(2**100)") { Marshal.load(Marshal.dump(-(2**100))) }
t("roundtrip: float 0.0") { Marshal.load(Marshal.dump(0.0)).to_s }
t("roundtrip: float -0.0 preserves sign") { Marshal.load(Marshal.dump(-0.0)).to_s }
t("roundtrip: float pi") { Marshal.load(Marshal.dump(3.14159)) }
t("roundtrip: Float::INFINITY") { Marshal.load(Marshal.dump(Float::INFINITY)).infinite? }
t("roundtrip: -Float::INFINITY") { Marshal.load(Marshal.dump(-Float::INFINITY)).infinite? }
t("roundtrip: Float::NAN") { Marshal.load(Marshal.dump(Float::NAN)).nan? }
t("roundtrip: ASCII symbol") { Marshal.load(Marshal.dump(:hello)) }
t("roundtrip: UTF-8 symbol") { Marshal.load(Marshal.dump(:"héllo")) }
t("roundtrip: empty symbol") { Marshal.load(Marshal.dump(:"")) }
t("roundtrip: empty string") { Marshal.load(Marshal.dump("")) }
t("roundtrip: ASCII string") { Marshal.load(Marshal.dump("hello")) }
t("roundtrip: UTF-8 string preserves encoding") {
  s = Marshal.load(Marshal.dump("héllo 🌍"))
  [s, s.encoding.name]
}
t("roundtrip: ASCII-8BIT binary string") {
  s = Marshal.load(Marshal.dump("\x00\xFF\x80".b))
  [s.bytes, s.encoding.name]
}
t("roundtrip: Regexp with options") {
  r = Marshal.load(Marshal.dump(/abc/im))
  [r.source, r.options == (Regexp::IGNORECASE | Regexp::MULTILINE)]
}
t("roundtrip: inclusive Range") { Marshal.load(Marshal.dump(1..5)) }
t("roundtrip: exclusive Range") { Marshal.load(Marshal.dump(1...5)) }
t("roundtrip: endless Range") { r = Marshal.load(Marshal.dump(3..)); [r.begin, r.end] }
t("roundtrip: beginless Range") { r = Marshal.load(Marshal.dump(..5)); [r.begin, r.end] }
t("roundtrip: Rational") { Marshal.load(Marshal.dump(Rational(3, 7))) }
t("roundtrip: Complex") { Marshal.load(Marshal.dump(Complex(1, -2))) }

# --- Collections / Struct / Class / Module / Objects ---
t("roundtrip: empty array") { Marshal.load(Marshal.dump([])) }
t("roundtrip: nested mixed array") { Marshal.load(Marshal.dump([1, "a", :b, [true, nil]])) }
t("roundtrip: empty hash") { Marshal.load(Marshal.dump({})) }
t("roundtrip: hash with default value") {
  h = Hash.new(99)
  h[:a] = 1
  r = Marshal.load(Marshal.dump(h))
  [r[:a], r[:missing]]
}
t("roundtrip: hash preserves insertion order") {
  h = { c: 3, a: 1, b: 2 }
  Marshal.load(Marshal.dump(h)).to_a
}
t("roundtrip: compare_by_identity hash") {
  h = {}.compare_by_identity
  h["x"] = 1
  r = Marshal.load(Marshal.dump(h))
  r.compare_by_identity?
}
t("roundtrip: Struct instance") {
  s = MarshalStruct.new(10, "hi")
  r = Marshal.load(Marshal.dump(s))
  [r.class, r.a, r.b]
}
t("roundtrip: custom object with ivars") {
  o = MarshalIvars.new(1, [2, 3])
  r = Marshal.load(Marshal.dump(o))
  [r.class, r == o]
}
t("roundtrip: Class object") { Marshal.load(Marshal.dump(String)) }
t("roundtrip: Module object") { Marshal.load(Marshal.dump(Enumerable)) }

# --- Object identity & cycles ---
t("identity: shared array reference preserved") {
  shared = [1, 2]
  r = Marshal.load(Marshal.dump([shared, shared]))
  r[0].equal?(r[1])
}
t("identity: shared string reference preserved") {
  s = +"abc"
  r = Marshal.load(Marshal.dump([s, s]))
  r[0].equal?(r[1])
}
t("identity: shared symbol preserved") {
  r = Marshal.load(Marshal.dump([:sym, :sym]))
  r[0].equal?(r[1])
}
t("cycle: self-referential array") {
  a = [1]
  a << a
  r = Marshal.load(Marshal.dump(a))
  [r[0], r[1].equal?(r)]
}
t("cycle: self-referential hash") {
  h = { k: 1 }
  h[:self] = h
  r = Marshal.load(Marshal.dump(h))
  [r[:k], r[:self].equal?(r)]
}

# --- Custom hooks ---
t("hooks: marshal_dump and marshal_load") {
  o = MarshalCustom.new([1, 2, 3])
  r = Marshal.load(Marshal.dump(o))
  [r.class, r.data]
}
t("hooks: _dump and _load") {
  o = MarshalLegacy.new("hello")
  r = Marshal.load(Marshal.dump(o))
  [r.class, r.s]
}

# --- IO / limit / proc / freeze / restore ---
t("io: dump and load with StringIO") {
  io = StringIO.new
  Marshal.dump({ a: 1 }, io)
  io.rewind
  Marshal.load(io)
}
t("limit: exceeded raises ArgumentError") {
  Marshal.dump([[[1]]], 2)
}
t("limit: exact depth succeeds") {
  Marshal.load(Marshal.dump([[1]], 3))
}
t("load: proc visits loaded objects") {
  seen = []
  Marshal.load(Marshal.dump([1, "a"]), proc { |o| seen << o.class; o })
  seen
}
t("load: freeze true freezes loaded strings and arrays") {
  r = Marshal.load(Marshal.dump(["abc", [1]]), freeze: true)
  [r.frozen?, r[0].frozen?, r[1].frozen?]
}
t("restore: alias for load") {
  Marshal.restore(Marshal.dump([1, 2, 3]))
}

# --- Undumpable & error handling ---
t("error: dumping Proc raises TypeError") { Marshal.dump(proc { 1 }) }
t("error: dumping anonymous Class raises TypeError") { Marshal.dump(Class.new) }
t("error: dumping object with singleton method raises TypeError") {
  o = Object.new
  def o.foo; 1; end
  Marshal.dump(o)
}
t("error: empty string raises ArgumentError") { Marshal.load("") }
t("error: truncated data raises ArgumentError") {
  data = Marshal.dump([1, 2, 3])
  Marshal.load(data.byteslice(0, data.bytesize - 2))
}
t("error: wrong version raises TypeError") {
  Marshal.load("\x05\x00".b)
}
