# Encoding & Encoding::Converter hard cases (no # class: header)

# --- Encoding.find / aliases / list ---
t("find: UTF-8 case insensitive") { Encoding.find("utf-8").name }
t("find: BINARY alias resolves to ASCII-8BIT") { Encoding.find("BINARY").name }
t("find: ISO-8859-1") { Encoding.find("ISO-8859-1").name }
t("find: Windows-1252") { Encoding.find("Windows-1252").name }
t("find: UTF-16LE") { Encoding.find("UTF-16LE").name }
t("find: UTF-16BE") { Encoding.find("UTF-16BE").name }
t("find: UTF-32LE") { Encoding.find("UTF-32LE").name }
t("find: Shift_JIS") { Encoding.find("Shift_JIS").name }
t("find: EUC-JP") { Encoding.find("EUC-JP").name }
t("find: unknown encoding raises ArgumentError") { Encoding.find("NO-SUCH-ENC") }
t("aliases: contains BINARY -> ASCII-8BIT") { Encoding.aliases["BINARY"] }
t("name_list: includes UTF-8 and ISO-8859-1") {
  l = Encoding.name_list
  [l.include?("UTF-8"), l.include?("ISO-8859-1"), l.include?("ASCII-8BIT")]
}
t("list: returns Encoding objects") { Encoding.list.all? { |e| e.is_a?(Encoding) } }

# --- Encoding instance metadata ---
t("ascii_compatible?: UTF-8 true") { Encoding::UTF_8.ascii_compatible? }
t("ascii_compatible?: ASCII-8BIT true") { Encoding::ASCII_8BIT.ascii_compatible? }
t("ascii_compatible?: UTF-16LE false") { Encoding::UTF_16LE.ascii_compatible? }
t("ascii_compatible?: UTF-32BE false") { Encoding::UTF_32BE.ascii_compatible? }
t("dummy?: UTF-8 false") { Encoding::UTF_8.dummy? }
t("dummy?: ISO-2022-JP true") { Encoding::ISO_2022_JP.dummy? }
t("names: ASCII-8BIT includes BINARY") { Encoding::ASCII_8BIT.names.include?("BINARY") }
t("to_s: matches name") { Encoding::UTF_8.to_s }
t("inspect: format") { Encoding::UTF_8.inspect }
t("==: same encoding equal") { Encoding.find("BINARY") == Encoding::ASCII_8BIT }

# --- Encoding.compatible? ---
t("compatible?: UTF-8 and UTF-8") { Encoding.compatible?("a", "b").name }
t("compatible?: ASCII-only UTF-8 and ISO-8859-1") {
  s = "x".force_encoding("ISO-8859-1")
  Encoding.compatible?("abc", s).name
}
t("compatible?: multibyte UTF-8 and ISO-8859-1 is nil") {
  s = "é".encode("ISO-8859-1")
  Encoding.compatible?("é", s)
}
t("compatible?: ASCII-8BIT and multibyte UTF-8 is nil") {
  Encoding.compatible?("\xFF".b, "é")
}
t("compatible?: non-string returns nil") { Encoding.compatible?(1, 2) }

# --- String#encode / encode! ---
t("encode: UTF-8 to ISO-8859-1") { "é".encode("ISO-8859-1").bytes }
t("encode: ISO-8859-1 to UTF-8") { "\xE9".force_encoding("ISO-8859-1").encode("UTF-8") }
t("encode: UTF-8 to Windows-1252 euro sign") { "€".encode("Windows-1252").bytes }
t("encode: Windows-1252 to UTF-8 euro sign") { "\x80".force_encoding("Windows-1252").encode("UTF-8") }
t("encode: UTF-8 to UTF-16LE bytes") { "Aé".encode("UTF-16LE").bytes }
t("encode: UTF-8 to UTF-16BE bytes") { "Aé".encode("UTF-16BE").bytes }
t("encode: UTF-16LE to UTF-8 roundtrip") {
  s = "héllo 🌍"
  s.encode("UTF-16LE").encode("UTF-8") == s
}
t("encode: UTF-16BE to UTF-8 roundtrip") {
  s = "héllo 🌍"
  s.encode("UTF-16BE").encode("UTF-8") == s
}
t("encode: UTF-8 to UTF-32LE bytes") { "A".encode("UTF-32LE").bytes }
t("encode: UTF-8 to UTF-32BE bytes") { "A".encode("UTF-32BE").bytes }
t("encode: UTF-8 to Shift_JIS") { "あ".encode("Shift_JIS").bytes }
t("encode: Shift_JIS to UTF-8") { "\x82\xA0".force_encoding("Shift_JIS").encode("UTF-8") }
t("encode: UTF-8 to EUC-JP") { "あ".encode("EUC-JP").bytes }
t("encode: EUC-JP to UTF-8") { "\xA4\xA2".force_encoding("EUC-JP").encode("UTF-8") }
t("encode: undef replace default") { "🌍".encode("ISO-8859-1", undef: :replace) }
t("encode: undef replace custom char") { "a🌍b".encode("ISO-8859-1", undef: :replace, replace: "_") }
t("encode: invalid replace on bad UTF-8") { "a\xFFb".dup.force_encoding("UTF-8").encode("UTF-8", invalid: :replace, replace: "?") }
t("encode: undef raises UndefinedConversionError") { "🌍".encode("ISO-8859-1") }
t("encode: invalid raises InvalidByteSequenceError") { "\xFF".dup.force_encoding("UTF-8").encode("ISO-16LE") rescue :skip_bad_name }
t("encode: invalid UTF-8 to ISO-8859-1 raises InvalidByteSequenceError") { "\xFF".dup.force_encoding("UTF-8").encode("ISO-8859-1") }
t("encode: fallback hash") { "a🌍b".encode("ISO-8859-1", fallback: { "🌍" => "WORLD" }) }
t("encode: fallback proc") { "a🌍b".encode("ISO-8859-1", fallback: ->(c) { "[#{c.ord}]" }) }
t("encode: universal_newline converts CRLF and CR") { "a\r\nb\rc\n".encode("UTF-8", universal_newline: true) }
t("encode: crlf_newline converts LF to CRLF") { "a\nb\n".encode("UTF-8", crlf_newline: true) }
t("encode: cr_newline converts LF to CR") { "a\nb\n".encode("UTF-8", cr_newline: true) }
t("encode: xml text escapes angle and amp") { "a<b>&c".encode("UTF-8", xml: :text) }
t("encode: xml attr quotes and escapes") { "a\"b<c>&d".encode("UTF-8", xml: :attr) }
t("encode!: mutates string in place") {
  s = +"é"
  s.encode!("ISO-8859-1")
  [s.encoding.name, s.bytes]
}

# --- force_encoding / valid_encoding? / ascii_only? / b ---
t("force_encoding: changes encoding without converting bytes") {
  s = +"é"
  s.force_encoding("ASCII-8BIT")
  [s.encoding.name, s.bytes]
}
t("valid_encoding?: valid vs invalid UTF-8") {
  ["é".valid_encoding?, "\xFF".dup.force_encoding("UTF-8").valid_encoding?]
}
t("ascii_only?: ASCII vs multibyte") { ["abc".ascii_only?, "é".ascii_only?] }
t("b: returns ASCII-8BIT copy") {
  s = "é"
  b = s.b
  [s.encoding.name, b.encoding.name, b.bytes]
}
t("concat: incompatible encodings raises CompatibilityError") {
  "é".encode("ISO-8859-1") + "é"
}

# --- Encoding::Converter ---
t("Converter: source and destination encodings") {
  c = Encoding::Converter.new("UTF-8", "ISO-8859-1")
  [c.source_encoding.name, c.destination_encoding.name]
}
t("Converter: convert UTF-8 to ISO-8859-1") {
  c = Encoding::Converter.new("UTF-8", "ISO-8859-1")
  c.convert("café").bytes
}
t("Converter: primitive_convert returns finished") {
  c = Encoding::Converter.new("UTF-8", "ISO-8859-1")
  src = +"café"
  dst = +"".b
  st = c.primitive_convert(src, dst)
  [st, dst.bytes]
}
t("Converter: asciicompat_encoding for UTF-16LE") {
  Encoding::Converter.asciicompat_encoding("UTF-16LE").name
}
t("Converter: search_convpath UTF-8 to Shift_JIS non-empty") {
  !Encoding::Converter.search_convpath("UTF-8", "Shift_JIS").empty?
}
