require "stringio"

# --- new / open / modes ---
t("new: default empty read-write") { s = StringIO.new; [s.string, s.pos, s.size, s.eof?] }
t("new: frozen string defaults to read-only") {
  s = StringIO.new("abc".freeze)
  [s.closed_read?, s.closed_write?, s.read]
}
t("new: frozen string with write mode raises Errno::EACCES") {
  StringIO.new("abc".freeze, "w")
}
t("open: block returns block value and closes") {
  ref = nil
  res = StringIO.open("hi") { |s| ref = s; [s.read, :done] }
  [res, ref.closed?]
}
t("open: without block stays open") {
  s = StringIO.open("hi")
  [s.closed?, s.read]
}
t("open: mode w truncates existing string") {
  buf = +"old content"
  s = StringIO.open(buf, "w")
  [s.size, buf]
}
t("open: mode a starts writing at end") {
  buf = +"ab"
  s = StringIO.open(buf, "a")
  s.write("cd")
  buf
}
t("open: mode r+ overwrites from start") {
  buf = +"abcdef"
  s = StringIO.open(buf, "r+")
  s.write("XY")
  buf
}
t("open: mode a+ appends and allows rewind read") {
  s = StringIO.open(+"ab", "a+")
  s.write("cd")
  s.rewind
  s.read
}

# --- string / string= / reopen ---
t("string=: replaces backing string and resets pos") {
  s = StringIO.new("abc")
  s.read(2)
  s.string = "wxyz"
  [s.pos, s.string, s.read(1)]
}
t("string=: nil closes stream") {
  s = StringIO.new("abc")
  s.string = nil
  s.closed?
}
t("reopen: new string resets pos") {
  s = StringIO.new("abc")
  s.read(2)
  s.reopen("1234", "r")
  [s.pos, s.read]
}
t("reopen: another StringIO shares state") {
  a = StringIO.new("hello")
  b = StringIO.new
  b.reopen(a)
  b.read(2)
}

# --- read / readpartial / sysread / read_nonblock ---
t("read: full read then EOF returns empty string") {
  s = StringIO.new("abc")
  [s.read, s.read]
}
t("read: read(n) partial then nil at EOF") {
  s = StringIO.new("abc")
  [s.read(2), s.read(5), s.read(1)]
}
t("read: read(0) returns empty string even at EOF") {
  s = StringIO.new("abc")
  s.read
  s.read(0)
}
t("read: read(n, buf) reuses buffer") {
  s = StringIO.new("hello")
  buf = +"xxxxxxxx"
  r = s.read(3, buf)
  [r.equal?(buf), buf]
}
t("read: negative length raises ArgumentError") {
  StringIO.new("abc").read(-1)
}
t("readpartial: returns available bytes") {
  s = StringIO.new("abcdef")
  [s.readpartial(2), s.readpartial(10)]
}
t("readpartial: raises EOFError at EOF") {
  s = StringIO.new("")
  s.readpartial(1)
}
t("readpartial: length 0 returns empty string") {
  StringIO.new("abc").readpartial(0)
}
t("sysread: returns bytes and raises EOFError at EOF") {
  s = StringIO.new("xy")
  a = s.sysread(2)
  begin
    s.sysread(1)
  rescue EOFError
    [a, :eof]
  end
}
t("read_nonblock: returns bytes") {
  StringIO.new("hello").read_nonblock(3)
}

# --- write / << / puts / print / printf / putc ---
t("write: returns byte count") { StringIO.new.write("hello") }
t("write: multiple args returns total bytes") {
  s = StringIO.new
  n = s.write("ab", "cde", 12)
  [n, s.string]
}
t("write: past EOF zero-fills gap") {
  s = StringIO.new("ab")
  s.seek(5)
  s.write("z")
  s.string.bytes
}
t("write: on read-only raises IOError") {
  StringIO.new("abc", "r").write("x")
}
t("<<: chains and returns self") {
  s = StringIO.new
  [(s << "a" << 2 << "b").equal?(s), s.string]
}
t("puts: nil array and trailing newline") {
  s = StringIO.new
  s.puts("a", "b\n", nil, [1, 2])
  s.string
}
t("print: and printf") {
  s = StringIO.new
  s.print("x=", 1)
  s.printf(" y=%03d", 7)
  s.string
}
t("putc: integer codepoint and string first char") {
  s = StringIO.new
  s.putc(65)
  s.putc("xyz")
  s.string
}
t("write: UTF-8 string reports byte count") {
  s = StringIO.new
  [s.write("aé"), s.string.bytesize]
}

# --- getc / getbyte / readchar / readbyte / ungetc / ungetbyte ---
t("getc: UTF-8 multibyte chars then nil") {
  s = StringIO.new("aé🌍")
  [s.getc, s.getc, s.getc, s.getc]
}
t("getbyte: UTF-8 bytes") {
  s = StringIO.new("aé")
  [s.getbyte, s.getbyte, s.getbyte, s.getbyte]
}
t("readchar: raises EOFError at EOF") {
  s = StringIO.new("a")
  s.readchar
  s.readchar
}
t("readbyte: raises EOFError at EOF") {
  s = StringIO.new("a")
  s.readbyte
  s.readbyte
}
t("ungetc: at pos 0 prepends") {
  s = StringIO.new("bc")
  s.ungetc("a")
  s.read
}
t("ungetc: after read puts back char") {
  s = StringIO.new("ab")
  c = s.getc
  s.ungetc(c)
  [s.pos, s.read]
}
t("ungetc: nil is no-op") {
  s = StringIO.new("ab")
  s.ungetc(nil)
  s.read
}
t("ungetc: integer codepoint") {
  s = StringIO.new("bc")
  s.ungetc(65)
  s.read
}
t("ungetbyte: pushes back byte") {
  s = StringIO.new("bc")
  s.ungetbyte(65)
  s.read
}
t("ungetbyte: string argument") {
  s = StringIO.new("cd")
  s.ungetbyte("ab")
  s.read
}

# --- seek / pos / tell / rewind / truncate ---
t("seek: SEEK_SET SEEK_CUR SEEK_END") {
  s = StringIO.new("0123456789")
  s.seek(2, IO::SEEK_SET)
  a = s.read(2)
  s.seek(2, IO::SEEK_CUR)
  b = s.read(2)
  s.seek(-2, IO::SEEK_END)
  c = s.read
  [a, b, c]
}
t("seek: negative position raises Errno::EINVAL") {
  StringIO.new("abc").seek(-1, IO::SEEK_SET)
}
t("pos: pos= tell and rewind") {
  s = StringIO.new("abcdef")
  s.read(2)
  p1 = s.pos
  p2 = s.tell
  s.pos = 4
  c = s.read(1)
  s.rewind
  [p1, p2, c, s.pos]
}
t("truncate: shrinks content and returns 0") {
  s = StringIO.new("abcdef")
  r = s.truncate(3)
  [r, s.string]
}
t("truncate: grows with null bytes") {
  s = StringIO.new("ab")
  s.truncate(5)
  s.string.bytes
}
t("truncate: negative raises Errno::EINVAL") {
  StringIO.new("abc").truncate(-1)
}
t("truncate: on read-only raises IOError") {
  StringIO.new("abc", "r").truncate(1)
}

# --- size / length / eof? / each_byte / each_char / each_codepoint ---
t("size: length and eof?") {
  s = StringIO.new("abc")
  [s.size, s.length, s.eof?, (s.read; s.eof?)]
}
t("each_byte: yields bytes and returns self") {
  s = StringIO.new("aé")
  out = []
  ret = s.each_byte { |b| out << b }
  [ret.equal?(s), out]
}
t("each_char: UTF-8 multibyte") {
  StringIO.new("aé🌍").each_char.to_a
}
t("each_codepoint: UTF-8 multibyte") {
  StringIO.new("aé🌍").each_codepoint.to_a
}
t("each_byte: break with value") {
  StringIO.new("abc").each_byte { |b| break b if b == 98 }
}
t("each_char: break with value") {
  StringIO.new("abc").each_char { |c| break c if c == "b" }
}
t("each_codepoint: break with value") {
  StringIO.new("abc").each_codepoint { |cp| break cp if cp == 98 }
}
t("each_char: enumerator next and rewind") {
  e = StringIO.new("ab").each_char
  a = e.next
  b = e.next
  e.rewind
  [a, b, e.next]
}

# --- close / close_read / close_write / encoding / lineno / sync ---
t("close_read: blocks read allows write") {
  s = StringIO.new(+"ab", "r+")
  s.close_read
  err = begin s.read; rescue IOError => e; e.class; end
  s.write("c")
  [s.closed_read?, s.closed_write?, s.closed?, err]
}
t("close_write: blocks write allows read") {
  s = StringIO.new(+"ab", "r+")
  s.close_write
  err = begin s.write("c"); rescue IOError => e; e.class; end
  [s.closed_read?, s.closed_write?, s.closed?, err, s.read]
}
t("close: double close is no-op") {
  s = StringIO.new("abc")
  s.close
  s.close
  s.closed?
}
t("binmode: sets encoding to ASCII-8BIT") {
  s = StringIO.new("abc")
  s.binmode
  [s.binmode?, s.external_encoding.name]
}
t("sync: always true") {
  s = StringIO.new
  s.sync = false
  s.sync
}
t("lineno: initial 0 and setter") {
  s = StringIO.new("a\nb\n")
  l0 = s.lineno
  s.lineno = 7
  [l0, s.lineno]
}
