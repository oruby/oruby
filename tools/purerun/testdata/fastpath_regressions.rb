require "set"
require "stringio"

# 1. Integer#gcd and #lcm overflow at 2**62
t("int gcd: (-2**62).gcd(-2**62)") { (-2**62).gcd(-2**62) }
t("int gcd: (-2**62).gcd(0)") { (-2**62).gcd(0) }
t("int gcd: 0.gcd(-2**62)") { 0.gcd(-2**62) }
t("int gcd: class at 2**62") { (-2**62).gcd(-2**62).class.name }
t("int lcm: (-2**62).lcm(-2**62)") { (-2**62).lcm(-2**62) }
t("int lcm: (-2**62).lcm(1)") { (-2**62).lcm(1) }
t("int gcdlcm: (-2**62).gcdlcm(-2**62)") { (-2**62).gcdlcm(-2**62) }

# 2. StrNewUSASCII / Regexp.escape / Regexp.quote / Regexp#source / Time#to_s
t("regexp escape: ascii encoding") { Regexp.escape("abc").encoding.name }
t("regexp quote: meta ascii encoding") { Regexp.quote("a.b").encoding.name }
t("regexp escape: iso-8859-1 ascii bytes") { Regexp.escape("abc".encode("ISO-8859-1")).encoding.name }
t("regexp escape: utf-16be ascii chars") { Regexp.escape("abc".encode("UTF-16BE")).encoding.name }
t("regexp source: ascii encoding") { /abc/.source.encoding.name }

# 3. String encoding preservation on fast paths
t("str []: (start,len) us-ascii") { "abcdef".encode("US-ASCII")[1, 3].encoding.name }
t("str []: (start,len) binary") { "abcdef".encode("ASCII-8BIT")[1, 3].encoding.name }
t("str slice: (start,len) iso-8859-1") { "abcdef".encode("ISO-8859-1").slice(1, 3).encoding.name }
t("str []: range us-ascii") { "abcdef".encode("US-ASCII")[1..3].encoding.name }
t("str []: long (start,len) us-ascii") { ("a" * 300).encode("US-ASCII")[10, 260].encoding.name }
t("str []: long range iso-8859-1") { ("a" * 300).encode("ISO-8859-1")[10..270].encoding.name }
t("str squeeze: us-ascii with utf-8 arg") { "aabb".encode("US-ASCII").squeeze("é").encoding.name }
t("str squeeze: us-ascii") { "aabb".encode("US-ASCII").squeeze("a").encoding.name }
t("str squeeze: iso-8859-1") { "aabb".encode("ISO-8859-1").squeeze("a").encoding.name }
t("str rpartition: regexp no match us-ascii") { "hello world".encode("US-ASCII").rpartition(/z/).map { |s| s.encoding.name } }
t("str rpartition: regexp match us-ascii") { "hello world".encode("US-ASCII").rpartition(/o/).map { |s| s.encoding.name } }
t("str rpartition: regexp no match iso-8859-1") { "hello world".encode("ISO-8859-1").rpartition(/z/).map { |s| s.encoding.name } }
t("str sub: ascii us-ascii") { "hello world".encode("US-ASCII").sub("world", "ruby").encoding.name }
t("str index: utf-16be") { "abc".encode("UTF-16BE").index("b".encode("UTF-16BE")) }
t("str rindex: utf-16be") { "abc".encode("UTF-16BE").rindex("b".encode("UTF-16BE")) }

# 4. Set#- preserves compare_by_identity
t("set -: filter-insert keeps compare_by_identity") do
  a = Set.new([+"x", +"y"]).compare_by_identity
  b = Set.new([+"z", +"w"])
  (a - b).compare_by_identity?
end
t("set -: filter-insert identity membership") do
  s = +"x"
  a = Set.new([s, +"y"]).compare_by_identity
  b = Set.new([+"x", +"z"])
  (a - b).include?(s)
end
t("set -: dup-delete keeps compare_by_identity") do
  a = Set.new([+"a", +"b", +"c", +"d", +"e"]).compare_by_identity
  b = Set.new([+"z"])
  (a - b).compare_by_identity?
end

# 5. Struct#values and #deconstruct are aliases of #to_a
t("struct: subclass values == to_a") do
  s = Struct.new(:a, :b)
  s.instance_method(:values) == s.instance_method(:to_a)
end
t("struct: subclass deconstruct == to_a") do
  s = Struct.new(:a, :b)
  s.instance_method(:deconstruct) == s.instance_method(:to_a)
end
t("struct: Struct values == to_a") { Struct.instance_method(:values) == Struct.instance_method(:to_a) }
t("struct: Struct deconstruct == to_a") { Struct.instance_method(:deconstruct) == Struct.instance_method(:to_a) }

# 6. StringIO#each alias and StringIO#initialize default_external
t("stringio: each == each_line") { StringIO.instance_method(:each) == StringIO.instance_method(:each_line) }
t("stringio: initialize uses Encoding.default_external") do
  orig = Encoding.default_external
  begin
    Encoding.default_external = Encoding::ISO_8859_2
    io = StringIO.new
    [io.external_encoding.name, io.string.encoding.name]
  ensure
    Encoding.default_external = orig
  end
end
