# Hard cases for File (no # class: header)
require "tmpdir"

TMP_F = Dir.mktmpdir("oruby-file-hard-")
at_exit { FileUtils.remove_entry(TMP_F) if File.exist?(TMP_F) }

class ToPathFile
  def initialize(p); @p = p; end
  def to_path; @p; end
end

def fpath(name)
  File.join(TMP_F, name)
end

# --- Path manipulation (pure, deterministic) ---
t("basename: strips directory") { File.basename("/a/b/c.rb") }
t("basename: strips trailing slashes") { File.basename("/a/b/c///") }
t("basename: strips exact extension") { File.basename("/a/b/c.rb", ".rb") }
t("basename: strips wildcard extension .*") { File.basename("/a/b/c.tar.gz", ".*") }
t("basename: non-matching extension kept") { File.basename("/a/b/c.rb", ".py") }
t("basename: root slash") { File.basename("/") }
t("basename: empty string") { File.basename("") }
t("dirname: default level 1") { File.dirname("/a/b/c.rb") }
t("dirname: level 2") { File.dirname("/a/b/c/d.rb", 2) }
t("dirname: level 0 returns path") { File.dirname("/a/b/c.rb", 0) }
t("dirname: negative level raises ArgumentError") { File.dirname("/a/b/c.rb", -1) }
t("dirname: root stays root") { File.dirname("/") }
t("dirname: bare filename returns dot") { File.dirname("file.txt") }
t("extname: normal extension") { File.extname("a.rb") }
t("extname: dotfile returns empty") { File.extname(".bashrc") }
t("extname: double extension returns last") { File.extname("a.tar.gz") }
t("extname: trailing dot returns empty") { File.extname("a.") }
t("extname: dot in parent dir ignored") { File.extname("a.b/c") }
t("split: directory and basename") { File.split("/a/b/c.rb") }
t("split: bare filename") { File.split("foo.rb") }
t("split: root") { File.split("/") }
t("join: nested arrays and slashes") { File.join(["a/", "/b"], "c/", "/d.rb") }
t("join: empty args returns empty string") { File.join }
t("join: to_path object") { File.join("dir", ToPathFile.new("file.rb")) }
t("join: wrong type raises TypeError") { File.join("a", 123) }
t("expand_path: with explicit base and dotdot") { File.expand_path("../c.rb", "/a/b") }
t("expand_path: empty string with base") { File.expand_path("", "/a/b") }
t("absolute_path: with base") { File.absolute_path("c.rb", "/a/b") }
t("absolute_path?: true and false") { [File.absolute_path?("/a/b"), File.absolute_path?("a/b")] }
t("path: string returns string") { File.path("abc") }
t("path: to_path returns string") { File.path(ToPathFile.new("xyz")) }
t("path: wrong type raises TypeError") { File.path(42) }

# --- fnmatch / fnmatch? ---
t("fnmatch?: wildcard star") { File.fnmatch?("*.rb", "foo.rb") }
t("fnmatch?: FNM_PATHNAME blocks slash") {
  [File.fnmatch?("a*b", "a/b"), File.fnmatch?("a*b", "a/b", File::FNM_PATHNAME)]
}
t("fnmatch?: FNM_DOTMATCH matches leading dot") {
  [File.fnmatch?("*", ".hidden"), File.fnmatch?("*", ".hidden", File::FNM_DOTMATCH)]
}
t("fnmatch?: FNM_CASEFOLD ignores case") {
  [File.fnmatch?("*.RB", "foo.rb"), File.fnmatch?("*.RB", "foo.rb", File::FNM_CASEFOLD)]
}
t("fnmatch?: FNM_EXTGLOB braces") {
  [File.fnmatch?("*.{rb,py}", "a.py", File::FNM_EXTGLOB), File.fnmatch?("*.{rb,py}", "a.go", File::FNM_EXTGLOB)]
}
t("fnmatch?: character class and negation") {
  [File.fnmatch?("[a-c]", "b"), File.fnmatch?("[^a-c]", "b"), File.fnmatch?("[^a-c]", "z")]
}
t("fnmatch?: recursive double star") {
  File.fnmatch?("a/**/*.rb", "a/x/y/z.rb", File::FNM_PATHNAME)
}
t("fnmatch: alias matches fnmatch?") { File.fnmatch("f??", "foo") }

# --- open / read / write / modes ---
t("open: block return value") {
  p = fpath("o1")
  res = File.open(p, "w") { |f| f.write("hi"); :done }
  [res, File.read(p)]
}
t("open: CREAT|EXCL raises EEXIST when file exists") {
  p = fpath("o2")
  File.write(p, "x")
  begin
    File.open(p, File::CREAT | File::EXCL | File::WRONLY) { }
  rescue Errno::EEXIST => e
    e.class
  end
}
t("open: r+ reads and overwrites") {
  p = fpath("o3")
  File.write(p, "abcdef")
  File.open(p, "r+") do |f|
    head = f.read(2)
    f.write("XY")
    head
  end
  File.read(p)
}
t("open: w+ truncates existing file") {
  p = fpath("o4")
  File.write(p, "old content")
  File.open(p, "w+") { |f| f.write("new"); f.rewind; f.read }
}
t("open: a+ appends and reads from start") {
  p = fpath("o5")
  File.write(p, "ab")
  File.open(p, "a+") { |f| f.write("cd"); f.rewind; f.read }
}
t("open: with to_path object") {
  p = fpath("o6")
  File.write(p, "tp")
  File.open(ToPathFile.new(p), "r") { |f| f.read }
}
t("new: without block stays open") {
  f = File.new(fpath("o7"), "w")
  open_state = !f.closed?
  f.write("ok")
  f.close
  [open_state, f.closed?]
}
t("path: instance method basename") {
  File.open(fpath("o8.txt"), "w") { |f| File.basename(f.path) }
}
t("size: instance method on open file") {
  p = fpath("o9")
  File.write(p, "12345")
  File.open(p, "r") { |f| f.size }
}

# --- Predicates / size / empty? / permissions ---
t("exist?: file? directory?") {
  p = fpath("p1")
  File.write(p, "hi")
  [File.exist?(p), File.file?(p), File.directory?(p), File.directory?(TMP_F)]
}
t("exist?: missing file is false") { File.exist?(fpath("missing_x")) }
t("zero?: empty? size size? on empty file") {
  p = fpath("z1")
  File.write(p, "")
  [File.zero?(p), File.empty?(p), File.size(p), File.size?(p)]
}
t("size?: returns size for non-empty nil for missing") {
  p = fpath("z2")
  File.write(p, "abcd")
  [File.size?(p), File.size?(fpath("no_such"))]
}
t("readable?: writable? on normal file") {
  p = fpath("perm1")
  File.write(p, "hi")
  [File.readable?(p), File.writable?(p)]
}
t("chmod: updates permissions and returns count") {
  p = fpath("perm2")
  File.write(p, "hi")
  n = File.chmod(0o444, p)
  mode = File.stat(p).mode & 0o777
  File.chmod(0o644, p)
  [n, mode]
}
t("world_readable?: reflects 0644 vs 0600") {
  p = fpath("perm3")
  File.write(p, "hi")
  File.chmod(0o644, p)
  r1 = !File.world_readable?(p).nil?
  File.chmod(0o600, p)
  r2 = File.world_readable?(p).nil?
  File.chmod(0o644, p)
  [r1, r2]
}

# --- rename / delete / unlink / truncate ---
t("rename: moves and overwrites target") {
  a = fpath("ren_a")
  b = fpath("ren_b")
  File.write(a, "from_a")
  File.write(b, "from_b")
  File.rename(a, b)
  [File.exist?(a), File.read(b)]
}
t("delete: multiple files returns count") {
  a = fpath("del_a")
  b = fpath("del_b")
  File.write(a, "1")
  File.write(b, "2")
  n = File.delete(a, b)
  [n, File.exist?(a), File.exist?(b)]
}
t("unlink: missing raises Errno::ENOENT") {
  begin
    File.unlink(fpath("no_del"))
  rescue Errno::ENOENT => e
    e.class
  end
}
t("truncate: shrinks file") {
  p = fpath("trunc1")
  File.write(p, "abcdef")
  File.truncate(p, 2)
  File.read(p)
}
t("truncate: grows file with null bytes") {
  p = fpath("trunc2")
  File.write(p, "ab")
  File.truncate(p, 5)
  File.binread(p).bytes
}

# --- symlink / readlink / lstat / link / identical? / realpath ---
t("symlink: creates symlink and readlink returns target") {
  tgt = fpath("sym_tgt")
  lnk = fpath("sym_lnk")
  File.write(tgt, "hello")
  File.symlink(tgt, lnk)
  [File.symlink?(lnk), File.basename(File.readlink(lnk)), File.read(lnk)]
}
t("symlink: dangling link symlink? true exist? false") {
  lnk = fpath("sym_dangle")
  File.symlink(fpath("no_target_here"), lnk)
  [File.symlink?(lnk), File.exist?(lnk), File.lstat(lnk).symlink?]
}
t("link: hard link shares content and identical?") {
  a = fpath("hl_a")
  b = fpath("hl_b")
  File.write(a, "shared")
  File.link(a, b)
  [File.read(b), File.identical?(a, b)]
}
t("realpath: resolves symlink to target basename") {
  tgt = fpath("rp_tgt")
  lnk = fpath("rp_lnk")
  File.write(tgt, "hi")
  File.symlink(tgt, lnk)
  File.basename(File.realpath(lnk))
}

# --- utime / mtime / atime / Stat / flock ---
t("utime: sets explicit fixed atime and mtime") {
  p = fpath("ut1")
  File.write(p, "hi")
  ts = Time.utc(2025, 1, 2, 3, 4, 5)
  File.utime(ts, ts, p)
  [File.atime(p).utc.to_i, File.mtime(p).utc.to_i]
}
t("stat: file? directory? ftype size") {
  p = fpath("st1")
  File.write(p, "123456")
  s = File.stat(p)
  [s.file?, s.directory?, s.ftype, s.size, s.zero?]
}
t("stat: <=> compares mtimes") {
  a = fpath("st_a")
  b = fpath("st_b")
  File.write(a, "1")
  File.write(b, "2")
  File.utime(Time.utc(2025, 1, 1), Time.utc(2025, 1, 1), a)
  File.utime(Time.utc(2025, 1, 2), Time.utc(2025, 1, 2), b)
  File.stat(a) <=> File.stat(b)
}
t("flock: LOCK_EX and LOCK_UN succeed") {
  p = fpath("flk1")
  File.open(p, "w") do |f|
    [f.flock(File::LOCK_EX | File::LOCK_NB), f.flock(File::LOCK_UN)]
  end
}
t("chain: join expand_path basename extname") {
  File.extname(File.basename(File.expand_path(File.join("a", "..", "b", "notes.md"), "/root")))
}
