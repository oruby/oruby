# class: String
class SubStr < String; end

class ToStr
  def initialize(s) = @s = s
  def to_str = @s
end

class ToInt
  def initialize(n) = @n = n
  def to_int = @n
end

# Operators
t("%: format") { ["%s=%d" % ["x", 42], "%04d" % 7, "%s" % "hi"] }
t("*: repeat") { ["ab" * 3, "ab" * 0, "" * 5] }
t("*: negative") { "ab" * -1 }
t("*: to_int") { "x" * ToInt.new(3) }
t("+: concat") { ["ab" + "cd", "" + "x", (SubStr.new("a") + "b").class] }
t("+: wrong type") { "a" + 1 }
t("+@: unfrozen") { s = "abc".freeze; u = +s; [u.frozen?, u] }
t("-@: frozen") { s = +"abc"; f = -s; [f.frozen?, f] }
t("<<: append") { s = +"a"; [s << "b" << 65, s] }
t("<<: frozen") { "a".freeze << "b" }
t("<=>: compare") { ["a" <=> "b", "b" <=> "b", "c" <=> "b", "a" <=> 1] }
t("==: equal and enc") { ["abc" == "abc", "abc" == "def", "abc" == ToStr.new("abc"), "\xC3\xA9" == "\xC3\xA9".b] }
t("===: case eq") { ["abc" === "abc", "abc" === :abc] }
t("=~: regexp") { ["hello" =~ /l+/, "hello" =~ /z/, "hello" =~ nil] }

# Indexing
t("[]: index, len, range, re, str") { s = "hello"; [s[1], s[-1], s[10], s[1, 3], s[1..3], s[/l+/], s["el"], s["zz"]] }
t("[]: subclass returns String") { SubStr.new("abc")[0, 2].class }
t("[]=: index, range, str") { s = +"hello"; s[1] = "a"; s[2..3] = "LL"; s["o"] = "!"; s }
t("[]=: frozen") { "ab".freeze[0] = "x" }

# Bytes & encoding
t("append_as_bytes: basic") { s = +"a"; [s.append_as_bytes("b", 67).b, s.bytes] }
t("ascii_only?: basic") { ["abc".ascii_only?, "é".ascii_only?, "".ascii_only?] }
t("b: binary") { s = "é".b; [s.encoding.name, s.bytesize] }
t("bytes: basic") { ["ab".bytes, "".bytes] }
t("bytesize: utf8") { ["é".bytesize, "a".bytesize, "".bytesize] }
t("byteslice: basic") { ["éa".byteslice(0, 2).b.bytes, "abc".byteslice(1..2), "abc".byteslice(-1)] }
t("bytesplice: basic") { s = +"abcdef"; [s.bytesplice(1, 2, "XY"), s] }
t("byteindex: basic") { ["hello".byteindex("l"), "hello".byteindex("z"), "hello".byteindex(/l/, 3)] }
t("byterindex: basic") { ["hello".byterindex("l"), "hello".byterindex("z")] }
t("getbyte: basic") { ["ab".getbyte(0), "ab".getbyte(-1), "ab".getbyte(9)] }
t("setbyte: basic and frozen") { s = +"ab"; s.setbyte(1, 67); s }
t("setbyte: frozen") { "ab".freeze.setbyte(0, 65) }
t("encoding: basic") { ["a".encoding.name, "a".b.encoding.name] }
t("force_encoding: basic") { s = +"é"; [s.force_encoding("BINARY").encoding.name, s.bytesize] }
t("encode: basic") { ["é".encode("ISO-8859-1").bytes, "é".encode("UTF-8").encoding.name] }
t("encode!: basic") { s = +"é"; s.encode!("ISO-8859-1"); [s.bytes, s.encoding.name] }
t("valid_encoding?: basic") { ["é".valid_encoding?, "\xFF".valid_encoding?, "\xFF".b.valid_encoding?] }
t("scrub: basic") { ["a\xFFb".scrub("?"), "abc".scrub("?")] }
t("scrub!: basic") { s = +"a\xFFb"; [s.scrub!("?"), s, (+"abc").scrub!("?")] }

# Missing bit_* / bitwise_* / crypt / to_c
t("bit_clear: missing check") { "a".b.bit_clear(0) }
t("bit_count: missing check") { "a".b.bit_count }
t("bit_flip: missing check") { "a".b.bit_flip(0) }
t("bit_get: missing check") { "a".b.bit_get(0) }
t("bit_set: missing check") { "a".b.bit_set(0) }
t("bit_set?: missing check") { "a".b.bit_set?(0) }
t("bitwise_and: missing check") { "a".b.bitwise_and("b".b) }
t("bitwise_and!: missing check") { (+"a".b).bitwise_and!("b".b) }
t("bitwise_not: missing check") { "a".b.bitwise_not }
t("bitwise_not!: missing check") { (+"a".b).bitwise_not! }
t("bitwise_or: missing check") { "a".b.bitwise_or("b".b) }
t("bitwise_or!: missing check") { (+"a".b).bitwise_or!("b".b) }
t("bitwise_xor: missing check") { "a".b.bitwise_xor("b".b) }
t("bitwise_xor!: missing check") { (+"a".b).bitwise_xor!("b".b) }
t("crypt: missing check") { "pw".crypt("sa") }
t("to_c: missing check") { "1+2i".to_c }

# Case & transform
t("capitalize: basic") { ["hello".capitalize, "hELLO".capitalize, "".capitalize] }
t("capitalize!: changed and unchanged") { a = +"hi"; b = +"Hi"; [a.capitalize!, a, b.capitalize!, b] }
t("casecmp: basic") { ["abc".casecmp("ABC"), "a".casecmp("b"), "a".casecmp(1)] }
t("casecmp?: basic") { ["abc".casecmp?("ABC"), "a".casecmp?("b"), "a".casecmp?(1)] }
t("downcase: basic") { ["HeLLo".downcase, "É".downcase, "".downcase] }
t("downcase!: changed and unchanged") { a = +"HI"; b = +"hi"; [a.downcase!, a, b.downcase!, b] }
t("upcase: basic") { ["HeLLo".upcase, "é".upcase, "".upcase] }
t("upcase!: changed and unchanged") { a = +"hi"; b = +"HI"; [a.upcase!, a, b.upcase!, b] }
t("swapcase: basic") { ["aBc".swapcase, "".swapcase] }
t("swapcase!: changed and unchanged") { a = +"aB"; b = +""; [a.swapcase!, a, b.swapcase!, b] }

# Alignment & padding
t("center: basic") { ["hi".center(6), "hi".center(6, "-"), "hello".center(2)] }
t("ljust: basic") { ["hi".ljust(5), "hi".ljust(5, "0"), "hello".ljust(2)] }
t("rjust: basic") { ["hi".rjust(5), "hi".rjust(5, "0"), "hello".rjust(2)] }

# Chomp / chop / strip / delete / squeeze / tr
t("chomp: basic") { ["a\n".chomp, "a\r\n".chomp, "abc".chomp("c"), "a".chomp("")] }
t("chomp!: changed and unchanged") { a = +"a\n"; b = +"a"; [a.chomp!, a, b.chomp!, b] }
t("chop: basic") { ["abc".chop, "a\r\n".chop, "".chop] }
t("chop!: changed and unchanged") { a = +"ab"; b = +""; [a.chop!, a, b.chop!, b] }
t("strip: basic") { ["  hi \n ".strip, "".strip] }
t("strip!: changed and unchanged") { a = +" hi "; b = +"hi"; [a.strip!, a, b.strip!, b] }
t("lstrip: basic") { ["  hi  ".lstrip, "".lstrip] }
t("lstrip!: changed and unchanged") { a = +" hi"; b = +"hi"; [a.lstrip!, a, b.lstrip!, b] }
t("rstrip: basic") { ["  hi  ".rstrip, "".rstrip] }
t("rstrip!: changed and unchanged") { a = +"hi "; b = +"hi"; [a.rstrip!, a, b.rstrip!, b] }
t("delete: basic") { ["hello".delete("lo"), "hello".delete("a-z", "^aeiou")] }
t("delete!: changed and unchanged") { a = +"hello"; b = +"abc"; [a.delete!("l"), a, b.delete!("z"), b] }
t("delete_prefix: basic") { ["hello".delete_prefix("he"), "hello".delete_prefix("xx")] }
t("delete_prefix!: changed and unchanged") { a = +"hello"; b = +"hi"; [a.delete_prefix!("he"), a, b.delete_prefix!("xx"), b] }
t("delete_suffix: basic") { ["hello".delete_suffix("lo"), "hello".delete_suffix("xx")] }
t("delete_suffix!: changed and unchanged") { a = +"hello"; b = +"hi"; [a.delete_suffix!("lo"), a, b.delete_suffix!("xx"), b] }
t("squeeze: basic") { ["yellow moon".squeeze, "putters shoot".squeeze("m-z")] }
t("squeeze!: changed and unchanged") { a = +"aab"; b = +"ab"; [a.squeeze!, a, b.squeeze!, b] }
t("tr: basic") { ["hello".tr("el", "ip"), "hello".tr("^aeiou", "*")] }
t("tr!: changed and unchanged") { a = +"hello"; b = +"hi"; [a.tr!("l", "x"), a, b.tr!("z", "x"), b] }
t("tr_s: basic") { ["hello".tr_s("l", "r"), "hello".tr_s("el", "*")] }
t("tr_s!: changed and unchanged") { a = +"hello"; b = +"hi"; [a.tr_s!("l", "r"), a, b.tr_s!("z", "r"), b] }

# Inspection & misc
t("chr: basic") { ["abc".chr, "é".chr, "".chr] }
t("clear: basic") { s = +"abc"; [s.clear, s] }
t("clear: frozen") { "abc".freeze.clear }
t("concat: basic") { s = +"a"; [s.concat("b", "c"), s] }
t("count: basic") { ["hello".count("lo"), "hello".count("a-z", "^l")] }
t("dedup: frozen") { s = +"abc"; d = s.dedup; [d.frozen?, d] }
t("dump: basic") { ["a\nb\t\"c".dump, "".dump] }
t("undump: basic") { ["a\nb".dump.undump, "".dump.undump] }
t("dup: basic") { s = +"abc"; d = s.dup; [d == s, d.equal?(s)] }
t("empty?: basic") { ["".empty?, " ".empty?] }
t("end_with?: basic") { ["hello".end_with?("lo"), "hello".end_with?("x", "lo"), "hello".end_with?("x")] }
t("start_with?: basic") { ["hello".start_with?("he"), "hello".start_with?(/^h/), "hello".start_with?("x")] }
t("eql?: basic") { ["ab".eql?("ab"), "ab".eql?("cd"), "ab".eql?(:ab)] }
t("freeze: basic") { s = +"a"; [s.freeze.frozen?, s.equal?(s.freeze)] }
t("hash: stable") { ["abc".hash == "abc".hash, "abc".hash.is_a?(Integer)] }
t("hex: basic") { ["0x10".hex, "ff".hex, "-a".hex, "xyz".hex] }
t("oct: basic") { ["10".oct, "0x10".oct, "-7".oct, "xyz".oct] }
t("ord: basic") { ["a".ord, "é".ord] }
t("include?: basic") { ["hello".include?("ell"), "hello".include?("z"), "".include?("")] }
t("index: basic") { ["hello".index("l"), "hello".index("l", 3), "hello".index(/e./), "hello".index("z")] }
t("rindex: basic") { ["hello".rindex("l"), "hello".rindex("l", 2), "hello".rindex(/l/), "hello".rindex("z")] }
t("insert: basic") { s = +"abcd"; [s.insert(2, "XY"), s.insert(-1, "!")] }
t("inspect: basic") { ["hi\n".inspect, "".inspect] }
t("intern: alias") { "foo".intern }
t("to_sym: basic") { "bar".to_sym }
t("length: basic") { ["é".length, "".length] }
t("size: alias") { "hello".size }
t("new: basic") { [String.new, String.new("hi"), String.new("hi", capacity: 16)] }
t("try_convert: basic") { [String.try_convert("a"), String.try_convert(ToStr.new("b")), String.try_convert(1)] }

# Iteration & splitting
t("chars: basic") { ["aé".chars, "".chars] }
t("codepoints: basic") { ["aé".codepoints, "".codepoints] }
t("grapheme_clusters: basic") { ["aé".grapheme_clusters, "".grapheme_clusters] }
t("each_byte: basic") { r = []; "ab".each_byte { |b| r << b }; [r, "ab".each_byte.to_a] }
t("each_char: basic") { r = []; "aé".each_char { |c| r << c }; [r, "aé".each_char.to_a] }
t("each_codepoint: basic") { r = []; "aé".each_codepoint { |c| r << c }; [r, "aé".each_codepoint.to_a] }
t("each_grapheme_cluster: basic") { r = []; "aé".each_grapheme_cluster { |c| r << c }; [r, "ab".each_grapheme_cluster.to_a] }
t("each_line: basic") { r = []; "a\nb\n".each_line { |l| r << l }; [r, "a\nb".each_line(chomp: true).to_a] }
t("lines: basic") { ["a\nb\n".lines, "a\nb".lines(chomp: true), "".lines] }
t("partition: basic") { ["hello".partition("l"), "hello".partition("z"), "hello".partition(/l+/)] }
t("rpartition: basic") { ["hello".rpartition("l"), "hello".rpartition("z")] }
t("split: basic") { ["a b  c".split, "a,b,".split(","), "a,b,".split(",", -1), "a,b,c".split(",", 2), "".split] }
t("scan: basic") { ["a1b2".scan(/\d/), "a1b2".scan(/(\w)(\d)/), "ab".scan(/\d/)] }
t("gsub: basic") { ["hello".gsub("l", "L"), "hello".gsub(/[aeiou]/, &:upcase), "a1b2".gsub(/\d/) { |m| m.to_i * 2 }] }
t("gsub!: changed and unchanged") { a = +"hello"; b = +"hi"; [a.gsub!("l", "x"), a, b.gsub!("z", "x"), b] }
t("sub: basic") { ["hello".sub("l", "L"), "hello".sub(/[aeiou]/) { |m| m.upcase }] }
t("sub!: changed and unchanged") { a = +"hello"; b = +"hi"; [a.sub!("l", "x"), a, b.sub!("z", "x"), b] }
t("match: basic") { m = "hello".match(/(l+)/); [m[0], m[1], "hello".match(/z/), "hello".match(/l/, 3)[0]] }
t("match?: basic") { ["hello".match?(/ll/), "hello".match?(/z/), "hello".match?(/l/, 4)] }

# Mutating / other
t("prepend: basic") { s = +"cd"; [s.prepend("a", "b"), s] }
t("replace: basic") { s = +"ab"; [s.replace("xyz"), s] }
t("reverse: basic") { ["abc".reverse, "aé".reverse, "".reverse] }
t("reverse!: basic") { s = +"abc"; [s.reverse!, s] }
t("slice: basic") { ["hello".slice(1, 3), "hello".slice(9)] }
t("slice!: basic") { s = +"hello"; [s.slice!(1, 2), s] }
t("next: basic") { ["a".next, "z".next, "9".next, "a9".next] }
t("next!: basic") { s = +"ab"; [s.next!, s] }
t("succ: alias") { "az".succ }
t("succ!: alias") { s = +"a"; [s.succ!, s] }
t("sum: basic") { ["abc".sum, "abc".sum(8), "".sum] }
t("to_f: basic") { ["3.14".to_f, "x".to_f, "1e2".to_f] }
t("to_i: basic") { ["42".to_i, "ff".to_i(16), "x".to_i] }
t("to_r: basic") { ["3/4".to_r, "0.5".to_r] }
t("to_s: self and subclass") { s = "hi"; [s.to_s.equal?(s), SubStr.new("hi").to_s.class] }
t("to_str: self") { s = "hi"; s.to_str.equal?(s) }
t("unicode_normalize: basic") { ["e\u0301".unicode_normalize.bytes, "é".unicode_normalize(:nfd).bytes] }
t("unicode_normalize!: basic") { s = +"e\u0301"; [s.unicode_normalize!.bytes, s.bytes] }
t("unicode_normalized?: basic") { ["é".unicode_normalized?, "e\u0301".unicode_normalized?] }
t("unpack: basic") { ["AB".unpack("CC"), "hi".unpack("H*")] }
t("unpack1: basic") { ["AB".unpack1("C"), "hi".unpack1("H*")] }
t("upto: basic") { ["a".upto("d").to_a, "a".upto("d", true).to_a] }
