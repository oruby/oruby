# Hard cases for IO (no # class: header)
require "tmpdir"

TMP_IO = Dir.mktmpdir("oruby-io-hard-")
at_exit { FileUtils.remove_entry(TMP_IO) if File.exist?(TMP_IO) }

class ToPathOk
  def initialize(p); @p = p; end
  def to_path; @p; end
end

def io_path(name)
  File.join(TMP_IO, name)
end

# --- IO.write / IO.read / IO.binwrite / IO.binread ---
t("write: returns byte count written") { IO.write(io_path("w1"), "hello") }
t("read: basic read after write") { IO.write(io_path("r1"), "hello"); IO.read(io_path("r1")) }
t("read: with length") { IO.write(io_path("r2"), "abcdef"); IO.read(io_path("r2"), 3) }
t("read: with length and offset") { IO.write(io_path("r3"), "abcdef"); IO.read(io_path("r3"), 3, 2) }
t("read: offset past EOF returns empty or nil") { IO.write(io_path("r4"), "abc"); IO.read(io_path("r4"), 2, 10) }
t("read: length 0 returns empty string") { IO.write(io_path("r5"), "abc"); IO.read(io_path("r5"), 0) }
t("read: negative length raises ArgumentError") { IO.write(io_path("r6"), "abc"); IO.read(io_path("r6"), -1) }
t("read: negative offset raises Errno::EINVAL") { IO.write(io_path("r7"), "abc"); IO.read(io_path("r7"), 2, -1) }
t("read: to_path object") { IO.write(io_path("r8"), "via_path"); IO.read(ToPathOk.new(io_path("r8"))) }
t("write: with offset overwrites in place") {
  p = io_path("w2")
  IO.write(p, "abcdef")
  IO.write(p, "XY", 2)
  IO.read(p)
}
t("write: append mode") {
  p = io_path("w3")
  IO.write(p, "ab")
  IO.write(p, "cd", mode: "a")
  IO.read(p)
}
t("binwrite: and binread preserve raw bytes") {
  p = io_path("bin1")
  data = "\x00\xFF\x01\xFE".b
  IO.binwrite(p, data)
  IO.binread(p).bytes
}
t("binread: with length and offset") {
  p = io_path("bin2")
  IO.binwrite(p, "\x01\x02\x03\x04\x05".b)
  IO.binread(p, 2, 2).bytes
}
t("read: UTF-8 multibyte content") {
  p = io_path("utf8")
  IO.write(p, "aé🌍")
  IO.read(p, encoding: "UTF-8")
}

# --- IO.readlines / IO.foreach ---
t("readlines: chomp true") {
  p = io_path("rl1")
  IO.write(p, "a\nb\r\nc")
  IO.readlines(p, chomp: true)
}
t("readlines: custom separator") {
  p = io_path("rl2")
  IO.write(p, "a:b:c")
  IO.readlines(p, ":")
}
t("readlines: paragraph mode empty separator") {
  p = io_path("rl3")
  IO.write(p, "a\nb\n\nc\n\n\nd")
  IO.readlines(p, "")
}
t("readlines: nil separator returns single element") {
  p = io_path("rl4")
  IO.write(p, "a\nb\nc")
  IO.readlines(p, nil)
}
t("foreach: chomp true yields chomped lines") {
  p = io_path("fe1")
  IO.write(p, "x\ny\n")
  out = []
  IO.foreach(p, chomp: true) { |l| out << l }
  out
}
t("foreach: break with value") {
  p = io_path("fe2")
  IO.write(p, "1\n2\n3\n")
  IO.foreach(p) { |l| break l.strip if l.strip == "2" }
}
t("foreach: without block returns Enumerator") {
  p = io_path("fe3")
  IO.write(p, "a\nb\n")
  e = IO.foreach(p)
  [e.class, e.next, e.next]
}
t("foreach: missing file raises Errno::ENOENT") {
  begin
    IO.foreach(io_path("no_such_file")) { }
  rescue Errno::ENOENT => e
    e.class
  end
}

# --- IO.pipe ---
t("pipe: basic write and read after close_write") {
  r, w = IO.pipe
  w.write("hello pipe")
  w.close
  res = r.read
  r.close
  res
}
t("pipe: read(n) partial reads then EOF") {
  r, w = IO.pipe
  w.write("abcdef")
  w.close
  res = [r.read(2), r.read(2), r.read(10), r.read(2), r.read]
  r.close
  res
}
t("pipe: read(0) returns empty string") {
  r, w = IO.pipe
  w.write("abc")
  w.close
  res = r.read(0)
  r.close
  res
}
t("pipe: read(n, buf) reuses destination buffer") {
  r, w = IO.pipe
  w.write("hello")
  w.close
  buf = +"xxxxxxxx"
  ret = r.read(3, buf)
  r.close
  [ret.equal?(buf), buf]
}
t("pipe: gets and eof?") {
  r, w = IO.pipe
  w.write("line1\nline2\n")
  w.close
  res = [r.eof?, r.gets, r.gets, r.eof?, r.gets]
  r.close
  res
}
t("pipe: readline raises EOFError at EOF") {
  r, w = IO.pipe
  w.close
  begin
    r.readline
  ensure
    r.close
  end
}
t("pipe: getc and readchar") {
  r, w = IO.pipe
  w.write("ab")
  w.close
  res = [r.getc, r.readchar, r.getc]
  r.close
  res
}
t("pipe: readchar raises EOFError at EOF") {
  r, w = IO.pipe
  w.close
  begin
    r.readchar
  ensure
    r.close
  end
}
t("pipe: getbyte and readbyte") {
  r, w = IO.pipe
  w.write("AZ")
  w.close
  res = [r.getbyte, r.readbyte, r.getbyte]
  r.close
  res
}
t("pipe: readbyte raises EOFError at EOF") {
  r, w = IO.pipe
  w.close
  begin
    r.readbyte
  ensure
    r.close
  end
}
t("pipe: ungetc pushes back character") {
  r, w = IO.pipe
  w.write("bc")
  w.close
  r.ungetc("a")
  res = r.read
  r.close
  res
}
t("pipe: ungetbyte pushes back byte") {
  r, w = IO.pipe
  w.write("bc")
  w.close
  r.ungetbyte(65)
  res = r.read
  r.close
  res
}
t("pipe: close twice is no-op") {
  r, w = IO.pipe
  w.close
  r.close
  r.close
  r.closed?
}

# --- IO.copy_stream ---
t("copy_stream: file to file returns byte count") {
  src = io_path("cs1_src")
  dst = io_path("cs1_dst")
  IO.write(src, "copy me!")
  n = IO.copy_stream(src, dst)
  [n, IO.read(dst)]
}
t("copy_stream: with copy_length and src_offset") {
  src = io_path("cs2_src")
  dst = io_path("cs2_dst")
  IO.write(src, "0123456789")
  n = IO.copy_stream(src, dst, 4, 3)
  [n, IO.read(dst)]
}
t("copy_stream: IO to IO") {
  r, w = IO.pipe
  w.write("streamed")
  w.close
  dst = io_path("cs3_dst")
  n = File.open(dst, "w") { |f| IO.copy_stream(r, f) }
  r.close
  [n, IO.read(dst)]
}

# --- File-backed IO instance methods ---
t("seek: SEEK_SET SEEK_CUR SEEK_END") {
  p = io_path("seek1")
  IO.write(p, "0123456789")
  File.open(p, "r") do |f|
    f.seek(2, IO::SEEK_SET)
    a = f.read(2)
    f.seek(2, IO::SEEK_CUR)
    b = f.read(2)
    f.seek(-2, IO::SEEK_END)
    c = f.read
    [a, b, c]
  end
}
t("seek: negative position raises Errno::EINVAL") {
  p = io_path("seek2")
  IO.write(p, "abc")
  File.open(p, "r") do |f|
    begin
      f.seek(-1, IO::SEEK_SET)
    rescue Errno::EINVAL => e
      e.class
    end
  end
}
t("pos: pos= tell and rewind") {
  p = io_path("pos1")
  IO.write(p, "abcdef")
  File.open(p, "r") do |f|
    f.read(2)
    p1 = f.pos
    p2 = f.tell
    f.pos = 4
    c = f.read(1)
    f.rewind
    [p1, p2, c, f.pos, f.read(2)]
  end
}
t("lineno: increments on gets and resets on rewind") {
  p = io_path("ln1")
  IO.write(p, "a\nb\nc\n")
  File.open(p, "r") do |f|
    l0 = f.lineno
    f.gets
    l1 = f.lineno
    f.lineno = 10
    f.gets
    l2 = f.lineno
    f.rewind
    [l0, l1, l2, f.lineno]
  end
}
t("lineno=: on write-only raises IOError") {
  File.open(io_path("ln2"), "w") { |f| f.lineno = 5 }
}
t("each_line: chomp true returns self") {
  p = io_path("el1")
  IO.write(p, "a\nb\n")
  File.open(p, "r") do |f|
    out = []
    ret = f.each_line(chomp: true) { |l| out << l }
    [ret.equal?(f), out]
  end
}
t("each_line: with break value") {
  p = io_path("el2")
  IO.write(p, "a\nb\nc\n")
  File.open(p, "r") { |f| f.each_line { |l| break :stop if l == "b\n" } }
}
t("each_byte: yields bytes and returns self") {
  p = io_path("eb1")
  IO.write(p, "aé")
  File.open(p, "rb") do |f|
    out = []
    ret = f.each_byte { |b| out << b }
    [ret.equal?(f), out]
  end
}
t("each_char: UTF-8 multibyte chars") {
  p = io_path("ec1")
  IO.write(p, "aé🌍")
  File.open(p, "r:UTF-8") { |f| f.each_char.to_a }
}
t("each_codepoint: UTF-8 multibyte codepoints") {
  p = io_path("ecp1")
  IO.write(p, "aé🌍")
  File.open(p, "r:UTF-8") { |f| f.each_codepoint.to_a }
}
t("each_codepoint: break with value") {
  p = io_path("ecp2")
  IO.write(p, "abc")
  File.open(p, "r:UTF-8") { |f| f.each_codepoint { |cp| break cp if cp == 98 } }
}
t("gets: with limit and chomp true") {
  p = io_path("gets1")
  IO.write(p, "abcdef\n")
  File.open(p, "r") { |f| f.gets(3, chomp: true) }
}
t("gets: with sep and limit") {
  p = io_path("gets2")
  IO.write(p, "ab:cd:ef")
  File.open(p, "r") { |f| [f.gets(":", 4), f.gets(":", 2)] }
}
t("write: multiple args returns total byte count") {
  p = io_path("wm1")
  n = File.open(p, "w") { |f| f.write("ab", "cde", 12) }
  [n, IO.read(p)]
}
t("<<: chains and returns self") {
  p = io_path("lsh1")
  File.open(p, "w") { |f| (f << "a" << 1 << "b").equal?(f) }
  IO.read(p)
}
t("puts: handles nil array and trailing newline") {
  p = io_path("puts1")
  File.open(p, "w") { |f| f.puts("a", "b\n", nil, [1, 2]) }
  IO.read(p)
}
t("print: and printf") {
  p = io_path("pr1")
  File.open(p, "w") { |f| f.print("x=", 1); f.printf(" y=%03d", 7) }
  IO.read(p)
}
t("putc: integer codepoint and string first char") {
  p = io_path("pc1")
  File.open(p, "w") { |f| f.putc(65); f.putc("xyz") }
  IO.read(p)
}
t("sync: default and setter") {
  File.open(io_path("sy1"), "w") do |f|
    f.sync = true
    r1 = f.sync
    f.sync = false
    [r1, f.sync]
  end
}
t("binmode: sets binmode?") {
  File.open(io_path("bm1"), "w") do |f|
    f.binmode
    f.binmode?
  end
}
t("read: on write-only raises IOError") {
  File.open(io_path("wo1"), "w") { |f| f.read }
}
t("write: on read-only raises IOError") {
  p = io_path("ro1")
  IO.write(p, "abc")
  File.open(p, "r") { |f| f.write("x") }
}
t("read: on closed IO raises IOError") {
  p = io_path("cl1")
  IO.write(p, "abc")
  f = File.open(p, "r")
  f.close
  f.read
}
t("write: on closed IO raises IOError") {
  f = File.open(io_path("cl2"), "w")
  f.close
  f.write("x")
}
t("to_io: returns self") {
  File.open(io_path("tio1"), "w") { |f| f.to_io.equal?(f) }
}
t("truncate: instance method shrinks open file") {
  p = io_path("tr1")
  IO.write(p, "abcdef")
  File.open(p, "r+") { |f| f.truncate(3) }
  IO.read(p)
}
t("closed?: false inside block true after") {
  f_ref = nil
  inside = File.open(io_path("cl3"), "w") { |f| f_ref = f; f.closed? }
  [inside, f_ref.closed?]
}
