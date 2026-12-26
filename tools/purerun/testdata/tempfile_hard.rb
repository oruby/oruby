require "tempfile"
require "tmpdir"

TMP_TF = Dir.mktmpdir("oruby-tf-hard-")
at_exit { FileUtils.remove_entry(TMP_TF) if File.exist?(TMP_TF) }

def with_tf(*args, **kw)
  tf = Tempfile.new(*args, **kw)
  begin
    yield tf
  ensure
    tf.close! unless tf.path.nil? && tf.closed?
  end
end

# --- Construction & naming ---
t("new: default creates existing file") {
  with_tf("t1", TMP_TF) { |tf| [tf.path.is_a?(String), File.exist?(tf.path), tf.closed?] }
}
t("new: string prefix appears in basename") {
  with_tf("myprefix", TMP_TF) { |tf| File.basename(tf.path).start_with?("myprefix") }
}
t("new: [prefix, suffix] array sets extname") {
  with_tf(["pre_", ".json"], TMP_TF) do |tf|
    base = File.basename(tf.path)
    [base.start_with?("pre_"), base.end_with?(".json")]
  end
}
t("new: empty string basename") {
  with_tf("", TMP_TF) { |tf| File.exist?(tf.path) }
}
t("new: binmode true option") {
  with_tf("bin", TMP_TF, binmode: true) { |tf| tf.binmode? }
}
t("new: encoding option") {
  with_tf("enc", TMP_TF, encoding: "UTF-8") do |tf|
    tf.write("aé")
    tf.rewind
    tf.read
  end
}
t("create: block auto-unlinks and returns value") {
  created_path = nil
  res = Tempfile.create("cr1", TMP_TF) do |f|
    created_path = f.path
    f.write("hi")
    [File.exist?(f.path), :ok]
  end
  [res, File.exist?(created_path)]
}
t("create: non-block returns open File") {
  f = Tempfile.create("cr2", TMP_TF)
  p = f.path
  ok = [f.is_a?(File), !f.closed?, File.exist?(p)]
  f.close
  File.delete(p) if File.exist?(p)
  ok
}
t("open: block closes and returns value") {
  ref = nil
  res = Tempfile.open("op1", TMP_TF) do |tf|
    ref = tf
    tf.write("abc")
    tf.rewind
    [tf.read, :done]
  end
  [res, ref.closed?]
}
t("open: non-block returns open Tempfile") {
  tf = Tempfile.open("op2", TMP_TF)
  ok = [tf.is_a?(Tempfile), !tf.closed?]
  tf.close!
  ok
}

# --- I/O operations ---
t("write: returns byte count") {
  with_tf("w1", TMP_TF) { |tf| tf.write("hello") }
}
t("write: and read after rewind") {
  with_tf("w2", TMP_TF) { |tf| tf.write("hello tf"); tf.rewind; tf.read }
}
t("write: multiple args") {
  with_tf("w3", TMP_TF) { |tf| n = tf.write("ab", "cd", 12); tf.rewind; [n, tf.read] }
}
t("<<: chains and returns self") {
  with_tf("lsh", TMP_TF) { |tf| r = (tf << "a" << 1 << "b").equal?(tf); tf.rewind; [r, tf.read] }
}
t("puts: writes lines with newline") {
  with_tf("puts1", TMP_TF) { |tf| tf.puts("a", "b"); tf.rewind; tf.read }
}
t("print: writes without newline") {
  with_tf("pr1", TMP_TF) { |tf| tf.print("a", 1, "b"); tf.rewind; tf.read }
}
t("printf: formatted output") {
  with_tf("prf1", TMP_TF) { |tf| tf.printf("%03d:%s", 7, "ok"); tf.rewind; tf.read }
}
t("putc: char and codepoint") {
  with_tf("pc1", TMP_TF) { |tf| tf.putc(65); tf.putc("xyz"); tf.rewind; tf.read }
}
t("gets: reads line by line") {
  with_tf("g1", TMP_TF) { |tf| tf.write("l1\nl2\n"); tf.rewind; [tf.gets, tf.gets, tf.gets] }
}
t("readlines: chomp true") {
  with_tf("rl1", TMP_TF) { |tf| tf.write("a\nb\nc"); tf.rewind; tf.readlines(chomp: true) }
}
t("each_line: collects lines") {
  with_tf("el1", TMP_TF) do |tf|
    tf.write("x\ny\n")
    tf.rewind
    out = []
    tf.each_line(chomp: true) { |l| out << l }
    out
  end
}
t("each_line: break with value") {
  with_tf("el2", TMP_TF) do |tf|
    tf.write("1\n2\n3\n")
    tf.rewind
    tf.each_line { |l| break l.strip if l.strip == "2" }
  end
}
t("read: partial reads then nil") {
  with_tf("rp1", TMP_TF) do |tf|
    tf.write("abcdef")
    tf.rewind
    [tf.read(2), tf.read(2), tf.read(10), tf.read(1)]
  end
}
t("read: read(0) returns empty string") {
  with_tf("r0", TMP_TF) { |tf| tf.write("abc"); tf.rewind; tf.read(0) }
}
t("read: read(n, buf) reuses buffer") {
  with_tf("rbuf", TMP_TF) do |tf|
    tf.write("hello")
    tf.rewind
    buf = +"xxxxxxxx"
    r = tf.read(3, buf)
    [r.equal?(buf), buf]
  end
}
t("seek: SEEK_SET SEEK_CUR SEEK_END") {
  with_tf("sk1", TMP_TF) do |tf|
    tf.write("0123456789")
    tf.seek(2, IO::SEEK_SET)
    a = tf.read(2)
    tf.seek(2, IO::SEEK_CUR)
    b = tf.read(2)
    tf.seek(-2, IO::SEEK_END)
    c = tf.read
    [a, b, c]
  end
}
t("pos: pos= and tell") {
  with_tf("pos1", TMP_TF) do |tf|
    tf.write("abcdef")
    tf.rewind
    tf.read(2)
    p1 = tf.pos
    p2 = tf.tell
    tf.pos = 4
    [p1, p2, tf.read(1)]
  end
}
t("eof?: before and after read") {
  with_tf("eof1", TMP_TF) do |tf|
    tf.write("ab")
    tf.rewind
    e0 = tf.eof?
    tf.read
    [e0, tf.eof?]
  end
}
t("getc: reads single chars") {
  with_tf("gc1", TMP_TF) { |tf| tf.write("ab"); tf.rewind; [tf.getc, tf.getc, tf.getc] }
}
t("getbyte: reads single bytes") {
  with_tf("gb1", TMP_TF) { |tf| tf.write("AZ"); tf.rewind; [tf.getbyte, tf.getbyte, tf.getbyte] }
}
t("truncate: shrinks content") {
  with_tf("tr1", TMP_TF) { |tf| tf.write("abcdef"); tf.flush; tf.truncate(3); tf.rewind; tf.read }
}
t("size: and length reflect flushed bytes") {
  with_tf("sz1", TMP_TF) { |tf| tf.write("12345"); tf.flush; [tf.size, tf.length] }
}
t("flush: writes content visible to File.read") {
  with_tf("fl1", TMP_TF) { |tf| tf.write("visible"); tf.flush; File.read(tf.path) }
}
t("binmode: sets binmode?") {
  with_tf("bm1", TMP_TF) { |tf| tf.binmode; tf.binmode? }
}
t("sync: getter and setter") {
  with_tf("sy1", TMP_TF) { |tf| tf.sync = true; tf.sync }
}
t("binary: roundtrip null and 0xFF") {
  with_tf("bin2", TMP_TF, binmode: true) do |tf|
    tf.write("\x00\xFF\x01\xFE".b)
    tf.rewind
    tf.read.bytes
  end
}
t("utf8: multibyte write and read") {
  with_tf("utf8", TMP_TF, encoding: "UTF-8") do |tf|
    tf.write("héllo 🌍")
    tf.rewind
    tf.read
  end
}
t("large: 10KB write flush and readback") {
  data = "0123456789" * 1000
  with_tf("big", TMP_TF) do |tf|
    tf.write(data)
    tf.flush
    tf.rewind
    tf.read == data
  end
}

# --- Lifecycle: close / close! / unlink / delete / reopen ---
t("close: keeps file on disk") {
  with_tf("cl1", TMP_TF) do |tf|
    p = tf.path
    tf.write("keep")
    tf.close
    [tf.closed?, tf.path == p, File.exist?(p)]
  end
}
t("close!: closes and unlinks file") {
  tf = Tempfile.new("cl2", TMP_TF)
  p = tf.path
  tf.close!
  [tf.closed?, tf.path.nil?, File.exist?(p)]
}
t("close: with true unlinks file") {
  tf = Tempfile.new("cl3", TMP_TF)
  p = tf.path
  tf.close(true)
  [tf.closed?, tf.path.nil?, File.exist?(p)]
}
t("unlink: removes file while still open and readable") {
  tf = Tempfile.new("ul1", TMP_TF)
  p = tf.path
  tf.write("still here")
  tf.unlink
  tf.rewind
  res = [tf.path.nil?, File.exist?(p), tf.read]
  tf.close
  res
}
t("delete: alias for unlink") {
  tf = Tempfile.new("del1", TMP_TF)
  p = tf.path
  tf.delete
  res = [tf.path.nil?, File.exist?(p)]
  tf.close
  res
}
t("open: reopens closed tempfile preserving content") {
  with_tf("reop", TMP_TF) do |tf|
    tf.write("persisted")
    tf.close
    tf.open
    tf.read
  end
}
t("close: double close is no-op") {
  with_tf("dcl", TMP_TF) { |tf| tf.close; tf.close; tf.closed? }
}
t("close!: after close unlinks file") {
  tf = Tempfile.new("clac", TMP_TF)
  p = tf.path
  tf.close
  tf.close!
  [tf.closed?, tf.path.nil?, File.exist?(p)]
}
t("unlink: double unlink is no-op") {
  tf = Tempfile.new("dul", TMP_TF)
  tf.unlink
  tf.unlink
  res = tf.path.nil?
  tf.close
  res
}
t("read: on closed tempfile raises IOError") {
  with_tf("rcl", TMP_TF) { |tf| tf.close; tf.read }
}
t("write: on closed tempfile raises IOError") {
  with_tf("wcl", TMP_TF) { |tf| tf.close; tf.write("x") }
}
t("inspect: mentions Tempfile") {
  with_tf("ins1", TMP_TF) { |tf| tf.inspect.include?("Tempfile") }
}
t("inspect: closed mentions closed") {
  with_tf("ins2", TMP_TF) { |tf| tf.close; tf.inspect.include?("closed") }
}
t("to_io: returns File object") {
  with_tf("tio", TMP_TF) { |tf| tf.to_io.is_a?(IO) }
}
t("stat: returns File::Stat with size") {
  with_tf("st1", TMP_TF) { |tf| tf.write("1234"); tf.flush; [tf.stat.file?, tf.stat.size] }
}
t("close!: nil path returns nil safely") {
  tf = Tempfile.new("cn1", TMP_TF)
  tf.close!
  tf.close!
  tf.closed?
}
t("new: suffix only in array") {
  with_tf(["", ".log"], TMP_TF) { |tf| File.extname(tf.path) }
}
t("write: empty string returns 0") {
  with_tf("w0", TMP_TF) { |tf| tf.write("") }
}
t("rewind: resets lineno to 0") {
  with_tf("ln1", TMP_TF) do |tf|
    tf.write("a\nb\n")
    tf.rewind
    tf.gets
    l1 = tf.lineno
    tf.rewind
    [l1, tf.lineno]
  end
}
t("pos=: seeking past end then writing zero-fills") {
  with_tf("gap", TMP_TF, binmode: true) do |tf|
    tf.write("a")
    tf.pos = 4
    tf.write("z")
    tf.rewind
    tf.read.bytes
  end
}
t("chain: write rewind readlines map") {
  with_tf("ch1", TMP_TF) do |tf|
    tf.puts("one", "two", "three")
    tf.rewind
    tf.readlines(chomp: true).map(&:upcase)
  end
}
t("new: returns Tempfile instance") {
  with_tf("cls", TMP_TF) { |tf| tf.class }
}
