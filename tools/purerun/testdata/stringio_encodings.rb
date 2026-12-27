# StringIO between encodings: what #write, #ungetc and #puts leave in a String of
# another encoding, and lines by separator, limit and chomp. No US-ASCII, which
# pure does not have, and no UTF-32 lines from within a character.
require "stringio"
def f(s, e) = (+s).force_encoding(e)
SRC = {"u8"=>+"é\nb", "u8a"=>+"xy", "bad"=>+"a\xFFz", "bin"=>f("\xC3\xA9", "BINARY"), "bina"=>f("xy","BINARY"), "euc"=>f("\xA4\xA2","EUC-JP"), "sj"=>f("\x82\xA0","Shift_JIS"), "l1"=>f("\xE9","ISO-8859-1"), "l1a"=>f("k","ISO-8859-1"), "u16"=>"é\nb".encode("UTF-16LE"), "u16a"=>"xy".encode("UTF-16BE"), "u32"=>"日".encode("UTF-32LE"), "jp"=>+"日", "e16"=>"".encode("UTF-16LE"), "emo"=>+"😀"}
DST = {"u8"=>+"aé日\n", "e8"=>+"", "bin"=>f("ab\xFFcd","BINARY"), "euc"=>f("a\xA4\xA2b","EUC-JP"), "sj"=>f("\x83\x5Cab","Shift_JIS"), "l1"=>f("a\xE9bc","ISO-8859-1"), "u16"=>"abcd".encode("UTF-16LE"), "u32"=>"abc".encode("UTF-32BE")}
def hx(s) = s.unpack1("H*") + ":" + s.encoding.to_s
DST.each { |dn, d| SRC.each { |sn, s| [nil, "UTF-16LE"].each { |x|
  [[:write, 0], [:write, :end], [:write, 2], [:ungetc, :end], [:ungetc, 1], [:ungetc, 40], [:puts, :end], [:a, 0]].each { |m, pos|
    next if x && pos != :end
    n = "#{m} #{dn}<-#{sn} ext=#{x} @#{pos}"
    r = begin
      str = d.dup; io = StringIO.new(str, m == :a ? "a+" : "r+"); io.set_encoding(x) if x
      io.pos = pos == :end ? str.bytesize : pos
      v = io.send(m == :a ? :write : m, s.dup)
      [v, io.pos, hx(io.string)]
    rescue => e then "#{e.class}: #{e.message}" end
    puts "#{n} => #{r.inspect}" } } } }
def s_hx(s) = s && s.unpack1("H*") + ":" + s.encoding.to_s
t("ungetbyte str") { io = StringIO.new("a\xA4\xA2b".dup.force_encoding("EUC-JP")); io.pos = 3; io.ungetbyte("é"); [io.pos, s_hx(io.string)] }
t("set_encoding ro") { s = +"abc"; io = StringIO.new(s, "r"); io.set_encoding("EUC-JP"); [s.encoding, io.read.encoding, io.external_encoding] }
t("append empty") { io = StringIO.new(+"abc", "a+"); [io.write(""), io.pos, io.write("d"), io.pos] }
t("sep cr") { StringIO.new("a\rxb").gets("x", chomp: true) }
t("lim no nl") { io = StringIO.new("é" * 5); [io.gets(3), io.gets(3, chomp: true), io.gets(20), io.gets(1)] }
t("lim at nl") { io = StringIO.new("ab\r\ncd\n"); [io.gets(4, chomp: true), io.gets(3, chomp: true)] }
base = "ab\r\n\n\n\ncd\r\n\r\nxéx\n日本\n\u0a00\u000a\u0a0ae"
%w[UTF-8 UTF-16LE UTF-16BE EUC-JP Shift_JIS].each { |e|
  s = (e =~ /UTF/ ? base : "ab\r\n\n\ncd\r\n日本\nx").encode(e)
  { "def"=>[], "nl"=>["\n"], "para"=>[""], "nil"=>[nil], "x"=>["x"], "crlf"=>["\r\n"], "enc"=>["x".encode(e)], "nlenc"=>["\n".encode(e)], "l1"=>[1], "l3"=>[3], "l4"=>[4], "l7"=>[7], "x5"=>["x",5], "para5"=>["",5], "nil5"=>[nil,5], "n0"=>["\n",0], "neg"=>["\n",-1] }.each { |k, a|
    [false, true].each { |c| [0, 1].each { |p| [nil].each { |x|
      next if x && p > 0
      r = begin
        io = StringIO.new(s.dup); io.set_encoding(x) if x; io.pos = p; o = []
        6.times { l = io.gets(*a, chomp: c); o << hx(l) << io.pos; break if l.nil? }
        io.pos = p; q = (io.readlines(*a, chomp: c).map { hx(_1) } rescue $!.class)
        io.pos = p; w = []; (io.each_line(*a, chomp: c) { w << hx(_1) } rescue w << $!.class)
        [o, q.size, q == w || w]
      rescue => ex then "#{ex.class}: #{ex.message}" end
      puts "#{e} #{k} chomp=#{c} @#{p} ext=#{x} => #{r.inspect}" } } } } }
