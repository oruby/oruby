def t(s)
  r = s.undump
  puts "#{s.dump} #{s.encoding} => #{r.inspect} #{r.encoding} #{r.bytes}"
rescue Exception => e
  puts "#{s.dump} #{s.encoding} => #{e.class}: #{e.message}"
end
['"abc"', '"a\\nb\\r\\t\\f\\v\\b\\a\\e"', '"\\\\ \\" \\#{x} \\#$a"', '"\\q\\0\\7"', '"\\u00e9"', '"\\u{e9 1F600}"', '"\\u{e9}x"',
 '"\\xE9"', '"\\xC5\\xBD"', '"\\xe9\\u00e9"', '"\\u00e9\\xe9"', '"\\x"', '"\\xZ1"', '"\\x4"', '"\\u12"', '"\\u{}"', '"\\u{110000}"', '"\\u{12"', '"\\u{zz}"',
 '"\\uD800"', '"\\u{1234567}"', '"\\u{ e9 }"', '"\\u{e9  ea}"', '', 'abc', '"abc', '"abc\\', '"abc\\"', '"abc"x', '"a"b"', '""', '"',
 '"\\xE9".force_encoding("ISO-8859-1")', '"\\xE9".dup.force_encoding("ISO-8859-1")', '"a".force_encoding("nope")', '"a".force_encoding("UTF-8"', '"a".force_encoding("UTF-8', '"a".force_encoding(UTF-8)', '"a".force_encoding("UTF-8")x', '"a".dup', '"a".force_encoding("")',
 '"\\u00e9".force_encoding("UTF-8")', '"\\u00e9".force_encoding("ISO-8859-1")', "\"\u00e9\"", "\"a\0b\"", "\"a\"\0", '"\\xFE\\xFF\\x00a".dup.force_encoding("UTF-16BE")', '\'a\'', ' "a"', '"\\M"', '"\\u00"', '"\\u"', '"\\'].each { |s| t(s) }
t('"a\\u00e9"'.b); t('"\\xE9"'.b); t('"\\xE9"'.dup.force_encoding("ISO-8859-1")); t('"\\u00e9"'.dup.force_encoding("ISO-8859-1"))
t("\"\u3042\"".encode("EUC-JP")); t('"a"'.encode("UTF-16LE")); t('"abc"'.dup.force_encoding("Shift_JIS"))
t('"\\u3042"'.dup.force_encoding("Shift_JIS"))
[ "", "h\u00e9llo \u{1F600}", "a\xFFb", "\x00\x7f\e", "\#{a} \#$b \#@c #d", "\xE9".b, "\u017D".encode("ISO-8859-2"), "h\u00e9".encode("UTF-16LE"), (0..255).map(&:chr).join.b].each { |s|
  u = s.dump.undump
  puts "#{s.dump} #{u == s} #{u.encoding}"
}
class S < String; end
p S.new('"a"').undump.class
p '"a"'.freeze.undump.frozen?
["ab\u3042", "\u3042".encode("Shift_JIS"), "\u3042".encode("EUC-JP"), "\u00e9".encode("ISO-8859-1"), "a\u{1F600}".encode("UTF-16BE"), "a".encode("UTF-32LE"), "\xE9".b].each { |s|
  p s.dump, s.dump.encoding, s.dump.undump == s, s.dump.undump.encoding
}
