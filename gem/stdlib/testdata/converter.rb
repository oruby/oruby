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

# arguments, finished converters, buffer limits
t("no args") { C.new }
t("bad newline:") { C.new("UTF-8", "EUC-JP", newline: :x) }
t("replacement= bad") { C.new("UTF-8", "ISO-8859-1").replacement = "あ" }
t("after finish") { e = C.new("UTF-8", "EUC-JP"); e.finish; e.convert("a") }
t("primitive bad offset") { C.new("UTF-8", "ISO-8859-1").primitive_convert(+"ab", +"", 5) }
t("convpath") { C.new("EUC-JP", "Shift_JIS", crlf_newline: true).convpath }
["abc", "a😀b"].each do |str|
  [0, 1, 2, 3, 4, 5].each do |n|
    t("limit #{n} #{str.size}") do
      e = C.new("UTF-8", "UTF-16BE"); s = str.dup
      Array.new(5) { d = +""; [e.primitive_convert(s, d, nil, n), x[s], x[d]] }
    end
  end
end
t("after_output") do
  e = C.new("UTF-8", "ISO-8859-1"); s = +"aéb"
  Array.new(4) { d = +""; [e.primitive_convert(s, d, nil, nil, after_output: true), x[s], x[d]] }
end
t("decorator order") { C.search_convpath("ISO-8859-1", "UTF-8", crlf_newline: true, xml: :attr) }
t("decorator order2") { C.search_convpath("ISO-8859-1", "UTF-8", universal_newline: true, xml: :text) }
t("private const") { C.constants.grep(/DECORATOR_NAMES/) }
t("deco enc") { d = +""; e = C.new("", "", crlf_newline: true); [e.primitive_convert(+"a\n", d), d.encoding.name, e.convert("b").encoding.name, e.source_encoding, e.inspect] }
t("deco putback enc") { C.new("", "", crlf_newline: true).putback.encoding.name }
t("putback enc") { C.new("EUC-JP", "UTF-8").putback.encoding.name }
t("big5 convpath") { C.new("UTF-8", "Big5").convpath.size }
t("big5 search") { C.search_convpath("EUC-KR", "Big5").size }
t("big5 obj") { C.new("UTF-8", "Big5").inspect }
t("big5 undef") { C.new("UTF-8", "Big5").convert("😀") }
t("big5 err") { begin; C.new("Big5", "UTF-8").convert("\xFF\xFF"); rescue => e; [e.class, e.message, e.source_encoding_name]; end }
t("big5 repl") { C.new("UTF-8", "Big5", undef: :replace).convert("a😀").bytes }
t("big5 insert") { e = C.new("UTF-8", "Big5"); d = +""; e.primitive_convert(+"😀", d); e.insert_output("漢"); e.primitive_convert(+"", d); d.bytes }
t("big5 replacement=") { e = C.new("UTF-8", "Big5", undef: :replace); e.replacement = "漢"; e.convert("😀").bytes }
t("dup") { C.allocate.convert("a") }
t("big") { C.new("UTF-8", "Shift_JIS").convert("あ" * 100_000).bytesize }
t("subclass") { Class.new(C).new("UTF-8", "EUC-JP").convert("あ").bytes }
t("frozen opts") { C.new("UTF-8", "EUC-JP", {undef: :replace}.freeze).convert("😀") }
t("deco inspect") { C.new("", "", crlf_newline: true).inspect }
t("deco convpath") { C.new("", "", crlf_newline: true).convpath }
t("finish twice") { e = C.new("UTF-8", "ISO-2022-JP"); e.convert("あ"); [e.finish.b, e.finish.b, (e.convert("a") rescue $!.message)] }
t("prim after") { e = C.new("UTF-8", "EUC-JP"); e.finish; s = +"abc"; [e.primitive_convert(s, d = +""), s, d] }
t("xml sym") { C.new("UTF-8", "EUC-JP", xml: :x) }
t("xml str") { C.new("UTF-8", "EUC-JP", xml: "x") }
t("nl str") { C.new("UTF-8", "EUC-JP", newline: "x") }
t("neg off") { C.new("UTF-8", "EUC-JP").primitive_convert(+"a", +"", -1) }
t("neg size") { C.new("UTF-8", "EUC-JP").primitive_convert(+"a", +"", nil, -1) }
t("flags+opts") { C.new("UTF-8", "EUC-JP", 0, undef: :replace) }
t("4 args") { C.new("UTF-8", "EUC-JP", 0, 0) }
t("float") { C.new("UTF-8", "EUC-JP", 2.5).class }
t("str flag") { C.new("UTF-8", "EUC-JP", "x") }
t("nil flag") { C.new("UTF-8", "EUC-JP", nil).class }
t("nil flag opts") { C.new("UTF-8", "EUC-JP", nil, undef: :replace).convert("😀") }
t("encode xml") { "a".encode("EUC-JP", xml: :x) }
t("encode direct") { "\x8F\xB0\xA1".dup.force_encoding("EUC-JP").encode("Shift_JIS") }
t("encode direct2") { "\xA4\xA2".dup.force_encoding("EUC-JP").encode("Shift_JIS").bytes }
t("inspect decorators") { [C.new("UTF-8","EUC-JP",crlf_newline: true), C.new("UTF-8","EUC-JP",universal_newline: true, xml: :attr), C.new("","",newline: :lf), C.new("","",cr_newline: true, xml: :text), C.new("","",universal_newline: true), C.new("","")].map(&:inspect) }

t("limit 0, then more input") do
  e = C.new("UTF-8", "ISO-8859-1"); d = +"aa"
  [0, 1, 2].map { |n| [e.primitive_convert(+"b", d, nil, n), d.dup] }
end

# String#encode
%i[xml newline invalid undef].each { |k| [:x, "x", 1, nil, false, true].each { |v| t("#{k} #{v.inspect}") { "a\n".encode("EUC-JP", k => v) } } }
t("euc undef") { "\x8F\xB0\xA1".dup.force_encoding("EUC-JP").encode("Shift_JIS") }
t("sjis undef utf8") { "\x81\xAD".dup.force_encoding("Shift_JIS").encode("UTF-8") }
t("sjis iso") { "\x81\xAD".dup.force_encoding("Shift_JIS").encode("ISO-8859-1") }
t("sjis bad") { "\xFF".dup.force_encoding("Shift_JIS").encode("EUC-JP") }
t("encode names") { %w[Windows-31J Shift_JIS].map { |n| "😀".encode(n) rescue $!.message } }

# what must stay as it is
t("encode") { [x["é".encode("ISO-8859-1")], x["あ".encode("Shift_JIS")], x["é".encode("UTF-16LE")]] }
t("encode undef") { "あ".encode("ISO-8859-1") }
t("scrub") { "a\xFFb".scrub("?") }
t("valid") { ["\xFF".valid_encoding?, "é".valid_encoding?] }
