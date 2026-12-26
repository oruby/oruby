# pack/unpack coercion, modifier validation, and b/B/u/w/r/R/^ directives
to_str_obj = Object.new
def to_str_obj.to_str = "C"
t("pack to_str") { [65].pack(to_str_obj) }
t("unpack to_str") { "A".unpack(to_str_obj) }
t("pack bad template") { [1].pack(123) }
t("unpack bad template") { "a".unpack(nil) }

t("pack b/B") { [["10110000"].pack("B8").bytes, ["10110000"].pack("b8").bytes, ["01100001"].pack("B*"), ["10000110"].pack("b*"), [nil].pack("b*")] }
t("unpack b/B") { ["a".unpack("B*"), "a".unpack("b*"), "a".unpack("B4"), "a".unpack("b4")] }

t("pack/unpack u") { s = ["hello world!"].pack("u"); [s, s.unpack("u"), [""].pack("u")] }
t("pack/unpack u long") { s = ["a" * 60].pack("u"); [s, s.unpack("u")] }

t("pack/unpack w") { vals = [0, 1, 127, 128, 1 << 70]; vals.pack("w*").unpack("w*") }
t("pack w neg") { [-1].pack("w") }

t("pack/unpack R") { vals = [0, 1, 127, 128, 0x3fff, 1 << 70]; vals.pack("R*").unpack("R*") }
t("pack R neg") { [-1].pack("R") }

t("pack/unpack r") { vals = [0, 1, -1, 63, 64, -65, 127, -128, -123456, 1 << 70, -(1 << 70)]; vals.pack("r*").unpack("r*") }

t("unpack ^") { "abcdef".unpack("a2^a2^") }
t("pack ^ error") { [0].pack("^") }

o = Object.new
def o.to_f = 1.5
t("pack d float errors") { [nil, "1.5", o].map { |v| ([v].pack("d") rescue "#{$!.class}: #{$!.message}") } }
t("pack d numeric") { [1r, 2**70].map { |v| [v].pack("d").unpack1("d") } }

%w[a< c! n< s<> K].each do |f|
  t("pack mod #{f}") { [1].pack(f) }
  t("unpack mod #{f}") { "a".unpack(f) }
end
