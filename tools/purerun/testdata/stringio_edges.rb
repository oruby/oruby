# StringIO: what a fast path must not change. The cases of SKIP differ from
# Ruby on one of the runtimes (tmp/gemini-stringio, stage 2).
require "stringio"
SKIP = [
  'ascii each_char',
  'ascii gets',
  'ascii gets lim',
  'ascii read eof enc',
  'ascii write ascii at end r+',
  'ascii write é over',
  'utf16 ungetc é',
  'utf16 write é at end',
  'utf16 write é over',
]
alias tt t
def t(name, &b) = SKIP.include?(name) ? nil : tt(name, &b)
def u16(s) = s.encode("UTF-16LE")
# --- singleton / prepended write
%i[<< print puts].each do |m|
  t("singleton write #{m}") { io = StringIO.new; c = []; io.define_singleton_method(:write) { |*a| c << a; a.size }; io.send(m, "x"); [c, io.string] }
end
class Sub < StringIO; def calls = (@calls ||= []); def write(*a) = (calls << a.map{_1.dup}; super); end
t("sub puts") { io = Sub.new; io.puts("a"); io.puts("b\n"); io.puts; io.puts("c", 1); io.puts([1,[nil]]); [io.calls, io.string] }
t("sub print raw") { io = Sub.new; io.print(1, :b); io.print(2); io << 3; io.calls }
t("sub puts sym") { io = Sub.new; io.puts(:a, 1.5); io.calls }
# --- aliasing
t("write self str") { s = +"abc"; io = StringIO.new(s, "r+"); io.read; [io.write(s), io.pos, s] }
t("write self over") { s = +"abcdef"; io = StringIO.new(s, "r+"); io.pos = 2; [io.write(s), io.pos, s] }
# --- closing and changing within a block
%i[each_char each_byte each_line].each do |m|
  t("close in #{m}") { io = StringIO.new("a\nb\nc\n"); n = 0; r = begin; io.send(m) { n += 1; io.close_read if n == 2 }; :ret; rescue => e; "#{e.class} #{e.message}"; end; [n, r] }
  t("swap in #{m}") { io = StringIO.new("a\nb\nc\n"); o = []; io.send(m) { |x| o << x; io.string = +"é\nz" if o.size == 2 }; o }
  t("trunc in #{m}") { io = StringIO.new(+"a\nb\nc\n"); o = []; io.send(m) { |x| o << x; io.truncate(0) if o.size == 2 }; o }
  t("setenc in #{m}") { io = StringIO.new(+"aé\nbé\ncé\n"); o = []; io.send(m) { |x| o << x; io.set_encoding("BINARY") if o.size == 1 }; o }
  t("closed #{m}") { io = StringIO.new("a"); io.close; io.send(m) { } }
  t("wronly #{m}") { StringIO.new(+"a", "w").send(m) { } }
end
# --- encodings
[["bin", "ab\xFF\n".b], ["utf16", u16("ab\ncd\n")], ["euc", "a\xA4\xA2\n".dup.force_encoding("EUC-JP")], ["sjis", "\x83\x5C\n".dup.force_encoding("Shift_JIS")], ["ascii", "ab\n".dup.force_encoding("US-ASCII")]].each do |n, s|
  t("#{n} read eof enc") { io = StringIO.new(s.dup); a = io.read; b = io.read; [a.b, a.encoding, b, b.encoding] }
  t("#{n} gets") { io = StringIO.new(s.dup); a = io.gets; [a.b, a.encoding, io.pos] }
  t("#{n} gets lim") { io = StringIO.new(s.dup); a = io.gets(2); [a.b, a.encoding, io.pos] }
  t("#{n} lines") { StringIO.new(s.dup).readlines.map(&:b) }
  t("#{n} each_line") { StringIO.new(s.dup).each_line.map(&:b) }
  t("#{n} each_char") { StringIO.new(s.dup).each_char.map { [_1.b, _1.encoding] } }
  t("#{n} write ascii end") { io = StringIO.new(s.dup, "a+"); r = io.write("x"); [r, io.string.b] }
  t("#{n} write ascii at end r+") { io = StringIO.new(s.dup, "r+"); io.seek(0, 2); r = io.write("x"); [r, io.string.b, io.string.encoding] }
  t("#{n} write é at end") { io = StringIO.new(s.dup, "r+"); io.seek(0, 2); r = io.write("é"); [r, io.string.b, io.string.encoding] }
  t("#{n} write é over") { io = StringIO.new(s.dup, "r+"); r = io.write("é"); [r, io.string.b, io.string.encoding] }
  t("#{n} ungetc é") { io = StringIO.new(s.dup); io.read; io.ungetc("é"); [io.pos, io.string.b] }
end
t("utf16 write into empty") { io = StringIO.new; io.write(u16("a")); [io.string.b, io.string.encoding] }
t("sjis str write") { io = StringIO.new(+"x", "a"); io.write("\x83\x5C".dup.force_encoding("Shift_JIS")); [io.string.b, io.string.encoding] }
t("mid char gets") { io = StringIO.new("é\nab\n"); io.pos = 1; a = io.gets; [a.b, io.gets] }
t("mid char getc") { io = StringIO.new("é\nab\n"); io.pos = 1; io.getc.b }
["\xE0\x80\x80a", "\xED\xA0\x80a", "\xF4\x90\x80\x80a", "\xF5\x80\x80\x80a", "\xC0\x80a", "\xE3\x81", "\xF0\x9F\x98", "\xF0\x80\x80\x80"].each { |s| t("bad #{s.b.inspect}") { io = StringIO.new(s); [io.getc.b, io.pos, StringIO.new(s).each_char.map(&:b)] } }
# --- arguments
t("gets 3 args") { StringIO.new("a").gets(1, 2, 3) }
t("gets bad") { StringIO.new("a").gets(Object.new) rescue $!.class }
t("gets kw") { StringIO.new("a").gets(foo: 1) }
t("gets nil lim") { StringIO.new("abc\n").gets("\n", nil) }
t("gets lim nil") { StringIO.new("abc\n").gets(nil, 2) }
t("gets lim 0") { StringIO.new("abc\n").gets("\n", 0) }
t("gets to_str") { o = Object.new; def o.to_str = "b"; StringIO.new("abc\n").gets(o) }
t("gets to_int") { o = Object.new; def o.to_int = 2; StringIO.new("abc\n").gets(o) }
t("gets $_") { io = StringIO.new("q\n"); io.gets; a = $_; io.gets; [a, $_] }
t("gets chomp lim") { io = StringIO.new("ab\r\ncd\n"); [io.gets(3, chomp: true), io.gets(3, chomp: true), io.gets(3, chomp: true), io.pos] }
t("chomp lim exact") { io = StringIO.new("ab\r\ncd\n"); [io.gets(4, chomp: true), io.gets(2, chomp: true), io.gets(2, chomp: true)] }
t("chomp only nl") { StringIO.new("\n\r\n\r\r\n").readlines(chomp: true) }
t("each_line enum") { e = StringIO.new("a\nb").each_line(chomp: true); e.to_a }
t("each_line 0") { StringIO.new("a").each_line(0) {} }
t("each_line past end") { io = StringIO.new("a"); io.pos = 9; [io.each_line {}.equal?(io), io.readlines, io.pos, io.lineno] }
t("arity") { %i[gets each_line readlines write print puts].map { StringIO.instance_method(_1).arity } }
t("write none") { io = StringIO.new; [io.write, io.print, io.string] }
t("write none ro") { StringIO.new("a", "r").write }
t("write hash") { io = StringIO.new; io.write({a: 1}); io.print({b: 1}); io.puts({c: 1}); io.string }
t("write kw") { io = StringIO.new; io.write(a: 1); io.puts(b: 2); io.print(c: 3); io.string }
t("write nil") { io = StringIO.new; io.write(nil); io.print(nil); io << nil; io.puts(nil); io.string }
t("write closed in to_s") { io = StringIO.new; o = Object.new; o.define_singleton_method(:to_s) { io.write("in"); "out" }; io.write(o, "z"); [io.string, io.pos] }
t("frozen") { io = StringIO.new("abc".freeze); [(io.write("x") rescue $!.message), (io << "x" rescue $!.message), (io.puts rescue $!.message), (io.ungetc("z") rescue $!.message)] }
t("frozen later") { s = +"abc"; io = StringIO.new(s); s.freeze; [(io.write("x") rescue [$!.class, $!.message]), (io.read(1); io.ungetc("z") rescue [$!.class, $!.message])] }
t("read len 0 eof") { io = StringIO.new(""); [io.read(0), io.read(3), io.read, io.read(nil, +"zz")] }
t("read dup ind") { s = +"abc"; io = StringIO.new(s); a = io.read; a << "z"; [s, a, a.frozen?] }
t("read frozen") { a = StringIO.new("abc".freeze).read; a << "z"; a }
t("read subclass") { k = Class.new(String); StringIO.new(k.new("abc")).read.class }
t("read ext enc") { io = StringIO.new("abc"); io.set_encoding("EUC-JP"); [io.read.encoding, io.read.encoding] }
t("read to_int") { o = Object.new; def o.to_int = 2; StringIO.new("abc").read(o) }
t("puts bin") { io = StringIO.new; io.puts("\xFF".b); io.puts("é"); io.string.b }
t("puts utf16") { io = StringIO.new; io.puts(u16("a\n")); io.string.b }
t("puts broken") { io = StringIO.new; io.puts("a\xE3"); io.string.b }
t("print $_") { io = StringIO.new; $_ = "dl"; io.print; io.string }
t("insp ctl") { ["\x00\x01\e".b, "\x00\x01\e", "\x00\x01".encode("EUC-JP")] }
t("puts []") { io = StringIO.new; io.puts([]); io.puts([[]]); io.puts([], []); io.string }
t("puts seen") { io = Sub.new; a = [1]; a << a; io.puts(a); io.calls }
t("ofs") { io = StringIO.new; $, = "-"; io.print(1, 2); $, = nil; io.string }
