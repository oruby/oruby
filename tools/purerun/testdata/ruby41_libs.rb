# The libraries of Ruby 4.1.0: what they say and take where it changed.
require "json"
require "zlib"
require "uri"
require "date"
require "stringio"
require "strscan"
require "shellwords"
require "csv"
require "digest"

["", "{", "[1,", "{\"a\"", "{\"a\":}", "[1 2]", "nul", "\"abc", "\"a\nb\"", "[\"\\ud800\"]", "{1:2}", "[1]x"].each do |s|
  t("json parse #{s.inspect}") { JSON.parse(s) }
end
cycle = []
cycle << cycle
t("json: cycle") { JSON.generate(cycle) }
t("json: NaN") { JSON.generate([Float::NAN]) }
t("json: binary") { JSON.generate("\xff".b) }
t("json: broken") { JSON.generate("\xff") }
t("json: script_safe") { JSON.generate("</script><!-- <script <b>", script_safe: true) }
t("json: pretty empty") { JSON.pretty_generate({ "a" => {}, "b" => [] }) }

t("zlib: dump and load") { Zlib.load(Zlib.dump([1, "a", { b: 2 }])) }
gz = Zlib.gzip("hello hello hello")
t("zlib: bad gzip") { Zlib.gunzip("not gzip at all") }
t("zlib: no footer") { Zlib.gunzip(gz[0...-8]) }
t("zlib: cut off data") { Zlib.gunzip(gz[0...14]) }
t("zlib: cut off data in an io") { Zlib::GzipReader.new(StringIO.new(gz[0...14])).read }
t("zlib: bad header") { Zlib.inflate("zz") }
t("zlib: class names") { [Zlib::GzipFile::Error, Zlib::DataError] }

t("uri: host drops userinfo") { u = URI("http://a:b@h/x"); u.host = "g"; u.to_s }
t("uri: port drops userinfo") { u = URI("http://a:b@h/x"); u.port = 81; u.to_s }
t("uri: not ascii") { URI("http://é/") }
t("uri: empty port") { URI("http://h:/x").port }
t("uri: normalize") { URI("HTTP://EXAMPLE.com").normalize.to_s }
t("uri: encode nil element") { URI.encode_www_form([["a", nil], ["b", [nil, 1]]]) }

%w[R08.12.30 H31.04.30 S64.01.07 T15.12.24 M06.01.01 2026-12-30 X01.01.01].each do |s|
  t("date jisx0301 #{s}") { Date._jisx0301(s) }
end
t("date: limit") { Date.parse("2026-12-30" + " " * 200) }
t("date: limit nil") { Date.parse("2026-12-30" + " " * 200, limit: nil) }
t("date iso8601: limit") { Date.iso8601("2" * 200) }

t("shellwords: line continuation") { Shellwords.split("a\\\nb c") }
t("shellwords: null") { Shellwords.split("a\0b") }
t("digest: nil") { Digest::MD5.hexdigest(nil) }

["\xE3\x81", "ab\xF0\x9F\x98", "\x81", "a\xE3b"].each do |s|
  t("stringio #{s.b.inspect}: getc") { StringIO.new(s).then { |i| [i.getc, i.getc, i.pos] } }
  t("stringio #{s.b.inspect}: gets(1)") { StringIO.new(s).then { |i| [i.gets(1), i.gets(3), i.pos] } }
  t("stringio #{s.b.inspect}: each_char") { StringIO.new(s).each_char.to_a }
end
t("stringio: closed in each_line") { io = StringIO.new("a\nb\nc"); io.each_line { |_| io.close } }
t("stringio: closed in each_char") { io = StringIO.new("abc"); io.each_char { |_| io.close } }
t("stringio: paragraphs") { StringIO.new("a\n\n\n\nb\nc\n\n").each_line("").to_a }

t("strscan: dup") { s = StringScanner.new("a b"); s.scan(/(?<w>a)/); d = s.dup; [d[:w], d.pos, d.pre_match, d.rest] }
t("strscan: dup scans alone") { s = StringScanner.new("ab"); d = s.dup; d.getch; [s.pos, d.pos] }
t("strscan: broken") { StringScanner.new("\xE3\x81").scan(/./) }

t("csv: broken text") { CSV.parse("x\ny\xff,z\n") }
t("csv: row separators mixed") { CSV.parse("a\rb\n") }
t("csv: quoting") { CSV.parse("a,b\"c\n") }
t("csv: unclosed") { CSV.parse("a,\"b\nc") }
t("csv: generate") { CSV.generate_line(["a", nil, "b,c", "q\"", "\n", ""]) }
t("csv: headers") { CSV.parse("a,b\n1,2\n", headers: true, converters: :numeric).map(&:to_h) }
t("csv: filter") { CSV.filter("a,b\n1,2\n", +"", headers: true) { |r| r["a"] = 3 if r["a"] == "1" }.class }
t("csv: EUC-JP") { CSV.parse("a,\xA4\xA2\n".dup.force_encoding("EUC-JP")).flatten.map(&:b) }
t("csv: tsv") { CSV::TSV.parse("a\tb\n") }

t("json: coder") { JSON::Coder.new { |o| o.to_s }.dump([1r, :a]) }
t("json: coder keys") { JSON::Coder.new { |o, key| key ? "k#{o}" : [o.to_s] }.dump({ 1 => 2r }) }
t("json: coder strict") { JSON::Coder.new.dump([1r]) }
t("json: coder nan") { JSON::Coder.new { |o| "n" }.dump([Float::NAN]) }
t("json: coder binary") { JSON::Coder.new { |o| "b#{o.bytesize}" }.dump(["\xff".b, "a".b]) }
t("json: coder nesting") { JSON::Coder.new(max_nesting: 3) { |o| [o] }.dump(1r) }
t("json: coder load") { JSON::Coder.new(symbolize_names: true).load('{"a":[1]}') }
t("json: coder duplicate") { [(JSON::Coder.new.load('{"a":1,"a":2}') rescue $!.class), (JSON::Coder.new.dump({ "a" => 1, a: 2 }) rescue $!.message)] }
t("json: coder options") { [{ foo: 1 }, { strict: false }, { space: 1 }].map { |o| JSON::Coder.new(**o) rescue $!.class } }
t("json: fragment") { [JSON::Coder.new.dump([JSON::Fragment.new("[1 ]")]), JSON::Fragment.new("a") == JSON::Fragment.new("a"), JSON::Fragment.new("{}").to_json] }
t("json: parser") { [JSON::Parser.new("[1]").parse, JSON::Parser.parse('{"a":1}', { symbolize_names: true })] }
require "tmpdir"
t("tmpname") { File.basename(Dir::Tmpname.create(["a/b", ".x"]) {}).match?(/\Aab\d+-\d+-\w+\.x\z/) }
require "syslog/logger"
t("syslog") { [Syslog::VERSION, Syslog::Level.constants.size, Syslog::Option::LOG_PID, Syslog::Logger::VERSION, Syslog.opened?] }
require "tempfile"; require "find"; require "tsort"; require "prime"; require "weakref"; require "observer"; require "abbrev"; require "getoptlong"
t("versions") { [Find::VERSION, TSort::VERSION, Prime::VERSION, WeakRef::VERSION, GetoptLong::VERSION, Tempfile::VERSION] }
t("prime") { [Prime.first(5), 97.prime?, 12.prime_division] }
t("find") { Dir.mktmpdir { |d| File.write("#{d}/b", ""); Dir.mkdir("#{d}/a"); File.write("#{d}/a/c", ""); Find.find(d).map { |f| f.delete_prefix(d) } } }
t("unlink recursive") { Dir.mktmpdir { |d| Dir.mkdir("#{d}/a"); File.write("#{d}/a/c", ""); [File.unlink("#{d}/a", recursive: true), Dir.children(d), (File.unlink(d, recursive: 1) rescue $!.message)] } }
