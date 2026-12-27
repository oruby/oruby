# Seeded random and edge-case test for StringIO across ASCII, UTF-8, broken UTF-8,
# BINARY and EUC-JP strings, modes r/w/r+/a/a+, separators/limits/chomp, and
# subclasses overriding #write. Prints many short lines so diffs localize cleanly.
require "stringio"

class Rnd
  def initialize(seed) = @s = seed
  def n(k)
    @s = (@s * 1103515245 + 12345) & 0x7fffffff
    (@s >> 8) % k
  end
end

class SubWrite < StringIO
  attr_reader :calls
  def initialize(*a, **kw)
    @calls = []
    super
  end
  def write(*objs)
    @calls << objs.map(&:to_s)
    super
  end
end

def s_enc(str, enc)
  str.dup.force_encoding(enc)
end

def run_random(label, seed, init_str, mode)
  r = Rnd.new(seed)
  io = StringIO.new(init_str.dup, mode)
  40.times do |step|
    op = r.n(22)
    res = begin
      case op
      when 0 then io.getc
      when 1
        out = []
        io.each_char { |c| out << c; break if out.size >= 3 }
        out
      when 2
        seps = ["\n", "", nil, "ab"]
        sep = seps[r.n(seps.size)]
        io.gets(sep)
      when 3
        io.gets(r.n(6) + 1)
      when 4
        io.gets(chomp: true)
      when 5
        out = []
        io.each_line(chomp: r.n(2) == 0) { |l| out << l; break if out.size >= 2 }
        out
      when 6
        io.readlines(nil)
      when 7 then io.getbyte
      when 8
        out = []
        io.each_byte { |b| out << b; break if out.size >= 4 }
        out
      when 9 then io.read(r.n(6))
      when 10 then io.read
      when 11 then io.write(["x", "é", 12][r.n(3)])
      when 12 then io.write("ab", 9)
      when 13 then (io << "z").pos
      when 14 then io.print("p", 1)
      when 15 then io.puts("q\n", "r")
      when 16 then io.putc(["A", 66][r.n(2)])
      when 17 then io.ungetc(["u", 67, nil][r.n(3)])
      when 18 then io.ungetbyte([68, "e", nil][r.n(3)])
      when 19
        io.seek(r.n(5) - 1, [IO::SEEK_SET, IO::SEEK_CUR, IO::SEEK_END][r.n(3)])
      when 20
        io.pos = r.n(12)
      when 21
        io.rewind
      end
    rescue Exception => e
      "#{e.class}: #{e.message}"
    end
    t("#{label} #{step} op#{op}") { [res, io.pos, io.lineno, io.eof?, io.string.bytesize] } if step % 4 == 0
  end
  t("#{label} final") { [io.pos, io.lineno, io.string.b] }
end

# 1. Random mixes across encodings and modes
asc = "hello ab\nworld\r\n\nline3 ab end\n"
utf = "héllo ab\n日😀\r\n\nline3\n"
brk = "a\xFF\xFEb\ncd\n".force_encoding(Encoding::UTF_8)
bin = "ab\x80\xFF\ncd\n".force_encoding(Encoding::BINARY)
euc = "a\xA4\xA2b\ncd\n".force_encoding(Encoding::EUC_JP)

run_random("asc-r", 101, asc, "r")
run_random("asc-rp", 102, asc, "r+")
run_random("asc-a", 103, asc, "a")
run_random("asc-ap", 104, asc, "a+")
run_random("utf-r", 201, utf, "r")
run_random("utf-rp", 202, utf, "r+")
run_random("brk-r", 301, brk, "r")
run_random("bin-rp", 401, bin, "r+")
run_random("euc-r", 501, euc, "r")

# 2. Targeted edge cases for reading
t("read outbuf") do
  io = StringIO.new("abcdef")
  buf = +"XXXX"
  r1 = io.read(3, buf)
  r2 = io.read(10, buf)
  r3 = io.read(2, buf)
  [r1, r2, r3, buf]
end
t("read 0") { io = StringIO.new("abc"); [io.read(0), io.pos, io.read(0, +"x")] }
t("read eof") { io = StringIO.new("a"); io.read; [io.read, io.read(1)] }
t("read utf8 enc") { io = StringIO.new("hé"); s = io.read; [s, s.encoding.name] }

# 3. Targeted edge cases for gets / each_line / readlines
t("gets seps") do
  src = "ab1\nab2\n\npara\r\n\r\nlast"
  [
    StringIO.new(src).gets(""),
    StringIO.new(src).gets("", chomp: true),
    StringIO.new(src).gets(nil),
    StringIO.new(src).gets("ab"),
    StringIO.new(src).gets(0),
    StringIO.new(src).gets(-1),
  ]
end
t("gets limit mb") do
  s = "é日😀x"
  [StringIO.new(s).gets(1), StringIO.new(s).gets(2), StringIO.new(s).gets(3), StringIO.new(s).gets(5)]
end
t("gets chomp crlf") { StringIO.new("a\r\nb\nc").readlines(chomp: true) }
t("each_line block mut") do
  io = StringIO.new("a\nb\nc\nd\n")
  out = []
  io.each_line { |l| out << l; io.pos = io.string.bytesize if l == "b\n" }
  out
end
t("each_char block mut") do
  io = StringIO.new("abcde")
  out = []
  io.each_char { |c| out << c; io.pos = 4 if c == "b" }
  out
end
t("each_byte block mut") do
  io = StringIO.new("abcde")
  out = []
  io.each_byte { |b| out << b; io.pos = 4 if b == 98 }
  out
end

# 4. Writing: middle, past end, truncate, string=, set_encoding, print, puts, printf
t("write past end") do
  io = StringIO.new(+"ab")
  io.pos = 5
  n = io.write("cd")
  [n, io.pos, io.string.b]
end
t("write mid") do
  io = StringIO.new(+"abcdef")
  io.pos = 2
  n = io.write("XY")
  [n, io.pos, io.string]
end
t("write append") do
  io = StringIO.new(+"ab", "a+")
  io.pos = 0
  n = io.write("cd")
  [n, io.pos, io.string]
end
t("truncate") do
  io = StringIO.new(+"abcdef")
  io.truncate(3)
  s1 = io.string.b
  io.truncate(6)
  [s1, io.string.b]
end
t("string=") do
  io = StringIO.new(+"abc")
  io.pos = 2
  io.lineno = 4
  io.string = +"xy"
  [io.pos, io.lineno, io.string, io.closed?]
end
t("set_encoding") do
  io = StringIO.new(+"abc")
  io.set_encoding("BINARY")
  [io.external_encoding.name, io.getc.encoding.name]
end
t("print globals") do
  old_ofs, old_ors = $,, $\
  begin
    $, = "-"
    $\ = "!"
    io = StringIO.new
    io.print("a", "b")
    io.string
  ensure
    $, = old_ofs
    $\ = old_ors
  end
end
t("puts edges") do
  io = StringIO.new
  cyc = [1]
  cyc << cyc
  o = Object.new
  def o.to_ary; ["ta1", "ta2"]; end
  io.puts
  io.puts("x", "y\n", nil, [2, [3]], cyc, o)
  io.string
end
t("printf") { io = StringIO.new; io.printf("%d-%s\n", 7, "ok"); io.string }
t("ungetc edges") do
  io = StringIO.new(+"abcdef")
  io.ungetc("Z")
  s1 = io.string.dup
  io.pos = 3
  io.ungetc("XY")
  s2 = io.string.dup
  io.pos = 10
  io.ungetc("Q")
  [s1, s2, io.pos, io.string.b]
end

# 5. Subclass overriding #write
t("subclass write calls") do
  io = SubWrite.new
  io << "a"
  io.print("b", "c")
  io.printf("%d", 3)
  [io.string, io.calls]
end
