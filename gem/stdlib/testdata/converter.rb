# The Converter class; converter.txt is what Ruby 4.1.0 prints. ASCII results only.
def t(label)
  r = begin
    yield.inspect
  rescue StandardError => e
    "#{e.class}: #{e.message.b.inspect}"
  end
  puts "#{label}: #{r}"
end
C = Encoding::Converter
x = ->(s) { s.unpack1("H*") }
SAMPLES = {
  "ISO-8859-1" => "é", "ISO-8859-2" => "ž", "ISO-8859-15" => "€", "Windows-1250" => "š", "Windows-1251" => "Ж",
  "Windows-1252" => "€", "IBM437" => "é", "KOI8-R" => "Ж", "UTF-16BE" => "a😀", "UTF-16LE" => "a😀",
  "UTF-32BE" => "a😀", "UTF-32LE" => "a😀", "UTF-16" => "aé", "UTF-32" => "aé", "EUC-JP" => "あ漢", "Shift_JIS" => "あ漢",
  "Windows-31J" => "①", "ISO-2022-JP" => "aあb", "EUC-KR" => "한", "CP949" => "똠", "GBK" => "汉", "GB2312" => "汉",
  "GB18030" => "汉😀", "Big5" => "漢",
}
SAMPLES.each do |enc, s|
  t("to #{enc}") { ec = C.new("UTF-8", enc); x[ec.convert(s) + ec.finish.b] }
  t("round #{enc}") do
    ec = C.new("UTF-8", enc)
    b = ec.convert(s).b + ec.finish.b
    back = C.new(enc, "UTF-8")
    r = back.convert(b) + back.finish
    [r == s, r.encoding.name]
  end
end
t("two steps") { x[C.new("EUC-JP", "Shift_JIS").convert("\xA4\xA2")] }
t("result encoding") { C.new("UTF-8", "ISO-8859-1").convert("é").encoding.name }
t("empty") { C.new("UTF-8", "ISO-8859-1").convert("") }
t("inspect") { C.new("utf-8", "iso-8859-1").inspect }
t("encodings") { e = C.new("utf-8", "iso-8859-1"); [e.source_encoding.name, e.destination_encoding.name] }
t("unknown") { C.new("UTF-8", "nope") }
t("unknown src") { C.new("nope", "UTF-8") }
t("same") { C.new("UTF-8", "UTF-8") }
t("nil arg") { C.new(nil, "UTF-8") }
t("int arg") { C.new("UTF-8", 1) }
t("bad invalid:") { C.new("UTF-8", "EUC-JP", invalid: :x) }

# errors
t("undef") { C.new("UTF-8", "ISO-8859-1").convert("aあ") }
t("invalid") { C.new("UTF-8", "ISO-8859-1").convert("a\xFFb") }
t("invalid followed") { C.new("UTF-8", "EUC-JP").convert("\xF1abcd") }
t("undef two steps") { C.new("EUC-JP", "ISO-8859-1").convert("\xA4\xA2") }
t("incomplete") { e = C.new("EUC-JP", "UTF-8"); e.convert("\xA4"); e.finish }
t("undef attrs") do
  begin
    C.new("UTF-8", "ISO-8859-1").convert("あ")
  rescue Encoding::UndefinedConversionError => e
    [e.source_encoding_name, e.destination_encoding_name, e.source_encoding.name, e.destination_encoding.name, x[e.error_char], e.error_char.encoding.name]
  end
end
t("invalid attrs") do
  begin
    C.new("UTF-8", "ISO-8859-1").convert("\xF1abcd")
  rescue Encoding::InvalidByteSequenceError => e
    [e.source_encoding_name, e.destination_encoding_name, x[e.error_bytes], x[e.readagain_bytes], e.incomplete_input?]
  end
end
t("last_error none") { C.new("UTF-8", "ISO-8859-1").last_error }
t("last_error") { e = C.new("UTF-8", "ISO-8859-1"); e.primitive_convert(+"あ", +""); [e.last_error.class, e.last_error.message] }

# options
t("undef replace") { C.new("UTF-8", "US-ASCII", undef: :replace).convert("aéb") }
t("invalid replace") { C.new("UTF-8", "US-ASCII", invalid: :replace).convert("a\xFFb") }
t("replace") { C.new("UTF-8", "US-ASCII", undef: :replace, replace: "[?]").convert("aéb") }
t("replacement") { [C.new("UTF-8", "US-ASCII").replacement, x[C.new("EUC-JP", "UTF-8").replacement]] }
t("replacement=") { e = C.new("UTF-8", "US-ASCII", undef: :replace); e.replacement = "<u>"; e.convert("é") }
t("xml text") { C.new("UTF-8", "US-ASCII", xml: :text).convert("<é&>") }
t("xml attr") { e = C.new("UTF-8", "US-ASCII", xml: :attr); e.convert("<\"é") + e.finish }
t("crlf") { C.new("", "", crlf_newline: true).convert("a\nb\n") }
t("universal") { e = C.new("", "", universal_newline: true); e.convert("a\r\nb\rc\n") + e.finish }
t("newline: :cr") { C.new("UTF-8", "EUC-JP", newline: :cr).convert("a\nb") }
t("flags") { C.new("UTF-8", "US-ASCII", C::UNDEF_REPLACE | C::CRLF_NEWLINE_DECORATOR).convert("é\n") }

# state across calls
t("split char") { e = C.new("UTF-8", "EUC-JP"); [x[e.convert("\xE3\x81")], x[e.convert("\x82")], x[e.finish]] }
t("stateful") { e = C.new("UTF-8", "ISO-2022-JP"); [x[e.convert("あ")], x[e.convert("い")], x[e.finish]] }
t("source kept") { s = "é".freeze; C.new("UTF-8", "ISO-8859-1").convert(s); [s, s.encoding.name].inspect.b }

# primitive_convert
t("primitive") { e = C.new("UTF-8", "ISO-8859-1"); s = +"aéb"; d = +""; [e.primitive_convert(s, d), s, x[d], d.encoding.name] }
t("primitive partial") { e = C.new("UTF-8", "EUC-JP"); s = "\xE3".dup; d = +""; [e.primitive_convert(s, d, nil, nil, partial_input: true), x[s], e.primitive_convert("\x81\x82".dup, d), x[d]] }
t("primitive offset") { e = C.new("UTF-8", "ISO-8859-1"); d = +"xyz"; [e.primitive_convert(+"ab", d, 1), d] }
t("primitive nil source") { e = C.new("UTF-8", "ISO-2022-JP"); d = +""; [e.primitive_convert(+"あ", d, nil, nil, partial_input: true), e.primitive_convert(nil, d), x[d]] }
t("primitive frozen") { C.new("UTF-8", "ISO-8859-1").primitive_convert(+"a", "".freeze) }
t("errinfo") { e = C.new("UTF-8", "ISO-8859-1"); s = "\xF1abcd".dup; r = e.primitive_convert(s, +""); [r, s, e.primitive_errinfo] }
t("errinfo ok") { e = C.new("UTF-8", "ISO-8859-1"); e.primitive_convert(+"a", +""); e.primitive_errinfo }
t("putback") { e = C.new("EUC-JP", "ISO-8859-1"); e.primitive_convert("abc\xA1def".dup, +"", nil, 10); [e.putback, e.putback] }
t("insert_output") do
  e = C.new("UTF-8", "ISO-8859-1"); s = +"aあb"; d = +""
  [e.primitive_convert(s, d), e.insert_output("?"), e.primitive_convert(s, d), d]
end

# class methods and constants
t("search_convpath") { C.search_convpath("ISO-8859-1", "EUC-JP", universal_newline: true) }
t("search_convpath none") { C.search_convpath("ISO-8859-1", "nope") }
t("asciicompat") { [C.asciicompat_encoding("UTF-16BE"), C.asciicompat_encoding("UTF-8"), C.asciicompat_encoding("nope")] }
t("constants") { C.constants.sort.map { |k| [k, C.const_get(k)] } }
t("superclass") { [C.superclass, C.name] }

# what must stay as it is
t("encode") { [x["é".encode("ISO-8859-1")], x["あ".encode("Shift_JIS")], x["é".encode("UTF-16LE")]] }
t("encode undef") { "あ".encode("ISO-8859-1") }
t("scrub") { "a\xFFb".scrub("?") }
t("valid") { ["\xFF".valid_encoding?, "é".valid_encoding?] }
