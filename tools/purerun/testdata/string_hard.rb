# Hard cases for String (no # class: header)

class SubStr < String; end

class ToStrOk
  def initialize(s); @s = s; end
  def to_str; @s; end
end

class ToStrBad
  def to_str; 123; end
end

class ToIntOk
  def initialize(n); @n = n; end
  def to_int; @n; end
end

class ToIntBad
  def to_int; "bad"; end
end

class ToStrMutate
  def initialize(target, s); @target = target; @s = s; end
  def to_str; @target.clear; @s; end
end

# --- Ranges as arguments (endless, beginless, exclusive, negative, UTF-8) ---
t("[]: endless range on ASCII") { "abcdef"[2..] }
t("[]: beginless inclusive range") { "abcdef"[..2] }
t("[]: beginless exclusive range") { "abcdef"[...2] }
t("[]: negative endless range") { "abcdef"[-3..] }
t("[]: negative beginless range") { "abcdef"[..-2] }
t("[]: UTF-8 multibyte range") { "héllo 🌍!"[1..6] }
t("[]: out of bounds endless range") { "abc"[5..] }
t("[]=: replace with endless range") {
  s = +"abcdef"
  s[3..] = "X"
  s
}
t("[]=: replace with beginless range") {
  s = +"abcdef"
  s[..1] = "Y"
  s
}
t("slice!: endless range") {
  s = +"abcdef"
  r = s.slice!(3..)
  [r, s]
}
t("slice!: UTF-8 multibyte negative range") {
  s = +"aéîôu"
  r = s.slice!(-2..-1)
  [r, s]
}
t("byteslice: UTF-8 splits character returns invalid bytes") { "é".byteslice(0, 1).bytes }
t("byteslice: endless range") { "aébc".byteslice(1..).bytes }
t("byteslice: negative start and length") { "abcdef".byteslice(-3, 2) }

# --- index / rindex / byteindex / byterindex ---
t("index: negative offset") { "abcabc".index("b", -3) }
t("index: regexp with offset") { "a1b2c3".index(/\d/, 2) }
t("index: UTF-8 char index vs byte index") { "héllo".index("o") }
t("rindex: negative offset") { "abcabc".rindex("a", -4) }
t("rindex: regexp with UTF-8") { "é1é2".rindex(/é/) }
t("byteindex: UTF-8 multibyte") { "héllo".byteindex("o") }
t("byterindex: UTF-8 multibyte") { "héllo".byterindex("l") }
t("byteindex: negative offset") { "aéaé".byteindex("é", -2) }
t("byterindex: not found returns nil") { "hello".byterindex("z") }

# --- Case conversion options ---
t("upcase: ascii option leaves UTF-8 alone") { "héllo".upcase(:ascii) }
t("downcase: fold option converts sharp s") { "Straße".downcase(:fold) }
t("downcase: turkic option on dotted I") { "İ".downcase(:turkic) }
t("upcase: turkic option on dotless i") { "i".upcase(:turkic) }
t("capitalize: ascii option") { "ébc".capitalize(:ascii) }
t("swapcase: UTF-8 multibyte") { "HéLLo".swapcase }

# --- tr / tr_s / delete / squeeze / count ---
t("tr: negation and range") { "hello123".tr("^a-z", "*") }
t("tr_s: collapses replacements") { "hello   world".tr_s(" ", "-") }
t("delete: intersection of multiple args") { "hello".delete("el", "l") }
t("squeeze: specific range") { "aaabbbccc111".squeeze("a-c") }
t("count: multiple selectors intersection") { "hello world".count("a-z", "^aeiou ") }
t("tr: UTF-8 multibyte characters") { "héllo".tr("é", "e") }

# --- gsub / sub / scan / split ---
t("split: limit 0 drops trailing empties") { "a,b,,".split(",", 0) }
t("split: limit -1 keeps trailing empties") { "a,b,,".split(",", -1) }
t("split: positive limit stops early") { "a,b,c,d".split(",", 2) }
t("split: single space skips leading whitespace") { "  a  b  c  ".split(" ") }
t("split: nil separator skips leading whitespace") { "  a  b  c  ".split(nil) }
t("split: with block returns self") {
  s = "a,b,c"
  out = []
  ret = s.split(",") { |part| out << part }
  [ret.equal?(s), out]
}
t("split: empty string pattern splits UTF-8 chars") { "aé!".split("") }
t("gsub: hash replacement keeps missing match empty") { "abc".gsub(/[abc]/, { "a" => "1" }) }
t("gsub: block next without value yields empty string") { "abc".gsub(/[abc]/) { |c| next if c == "b"; c.upcase } }
t("gsub: block break stops and returns break value") { "abc".gsub(/[abc]/) { |c| break :stop if c == "b"; c.upcase } }
t("gsub: block sees $1 backref") { "a1b2".gsub(/([a-z])(\d)/) { "#{$2}#{$1}" } }
t("gsub!: returns nil when no substitution") { "abc".gsub!("z", "Z") }
t("sub: no match returns copy not self") {
  s = "abc"
  r = s.sub("z", "Z")
  [r == s, r.equal?(s)]
}
t("scan: with capturing groups returns nested arrays") { "a1b2c3".scan(/([a-z])(\d)/) }
t("scan: with block returns self") {
  s = "a1b2"
  seen = []
  ret = s.scan(/\d/) { |m| seen << m }
  [ret.equal?(s), seen]
}

# --- each_line / lines / each_char / each_byte / each_codepoint ---
t("each_line: chomp true") { "a\nb\r\nc".each_line(chomp: true).to_a }
t("lines: chomp true") { "a\nb\nc\n".lines(chomp: true) }
t("each_line: paragraph mode empty separator") { "a\nb\n\nc\n\n\nd".each_line("").to_a }
t("each_line: nil separator reads whole string") { "a\nb\nc".each_line(nil).to_a }
t("each_line: with block returns self") {
  s = "a\nb"
  ret = s.each_line { }
  ret.equal?(s)
}
t("each_char: enumerator next and rewind") {
  e = "aé".each_char
  x = e.next
  y = e.next
  e.rewind
  z = e.next
  [x, y, z]
}
t("each_byte: UTF-8 multibyte") { "aé".each_byte.to_a }
t("each_codepoint: UTF-8 multibyte") { "aé🌍".each_codepoint.to_a }
t("each_char: break with value") { "abcd".each_char { |c| break :hit if c == "c" } }
t("each_char: mutation inside block") {
  s = +"abcd"
  seen = []
  s.each_char { |c| seen << c; s.clear if c == "b" }
  [seen, s]
}

# --- scrub / invalid bytes / encoding ---
t("scrub: replaces invalid UTF-8 bytes with default") { "a\xFFb".dup.force_encoding("UTF-8").scrub.valid_encoding? }
t("scrub: replaces invalid UTF-8 with string") { "a\xFFb".dup.force_encoding("UTF-8").scrub("?") }
t("scrub: replaces invalid UTF-8 with block") { "a\xFFb".dup.force_encoding("UTF-8").scrub { |b| "<#{b.getbyte(0)}>" } }
t("valid_encoding?: ASCII-8BIT is always valid") { "\xFF\xFE".dup.force_encoding("ASCII-8BIT").valid_encoding? }
t("bytesize: vs length on UTF-8") { s = "héllo 🌍"; [s.length, s.bytesize] }

# --- unpack / unpack1 ---
t("unpack: mixed integer and string") { [1, 258, 65, 66].pack("CnA2").unpack("CnA2") }
t("unpack1: returns first element") { "AB".unpack1("C") }
t("unpack: hex string H*") { "\xDE\xAD\xBE\xEF".b.unpack1("H*") }

# --- Conversions & Float / to_str / to_int ---
t("*: to_int object") { "x" * ToIntOk.new(3) }
t("*: to_int returning wrong type") { "x" * ToIntBad.new }
t("*: float raises TypeError") { "x" * 2.9 }
t("[]: float index truncated") { "abcd"[1.9] }
t("[]: to_int object") { "abcd"[ToIntOk.new(2)] }
t("+: to_str object") { "ab" + ToStrOk.new("cd") }
t("+: to_str returning wrong type") { "ab" + ToStrBad.new }
t("<<: to_str mutating receiver") {
  s = +"abcd"
  s << ToStrMutate.new(s, "XY")
  s
}

# --- start_with? / end_with? / to_i / to_f / to_r / succ / padding / % ---
t("start_with?: regexp argument") { "hello".start_with?(/he/) }
t("start_with?: multiple arguments") { "hello".start_with?("xx", "he") }
t("end_with?: multiple arguments") { "hello".end_with?("xx", "lo") }
t("to_i: base 0 auto-detects hex") { "0xff".to_i(0) }
t("to_i: base 36") { "zz".to_i(36) }
t("to_r: decimal string") { "1.25".to_r }
t("hex: negative prefix") { "-0x10".hex }
t("oct: invalid digit stops parsing") { "078".oct }
t("succ: carries across alpha and digit") { "z9".succ }
t("ljust: UTF-8 multibyte pads by char count") { "é".ljust(4, ".") }
t("center: odd padding puts extra on right") { "a".center(4, "-") }
t("chomp: nil separator does nothing") { "hello\n".chomp(nil) }
t("chomp: empty separator strips trailing newlines") { "hello\r\n\n".chomp("") }
t("chop: strips CRLF as one") { "abc\r\n".chop }
t("%: hash named interpolation") { "%{a}=%{b}" % { a: 1, b: "two" } }
t("%: format float precision") { "%.2f" % 3.14159 }

# --- Frozen receivers (including no-ops) & subclasses ---
t("clear: frozen empty raises FrozenError") { "".freeze.clear }
t("strip!: frozen clean raises FrozenError") { "abc".freeze.strip! }
t("gsub!: frozen no match raises FrozenError") { "abc".freeze.gsub!("z", "Z") }
t("subclass: slice returns String") { SubStr.new("abc")[0, 2].class }
t("subclass: upcase returns String") { SubStr.new("abc").upcase.class }

# --- Chained combinations ---
t("chain: strip downcase gsub split sort join") {
  "  Foo, BAR; baz  ".strip.downcase.gsub(/[;,]\s*/, " ").split(" ").sort.join("-")
}
