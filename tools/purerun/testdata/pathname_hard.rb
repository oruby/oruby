require "pathname"
require "tmpdir"

TMP_PN = Dir.mktmpdir("oruby-pn-hard-")
at_exit { FileUtils.remove_entry(TMP_PN) if File.exist?(TMP_PN) }

def pn(rel)
  Pathname.new(File.join(TMP_PN, rel))
end

# --- Pure path operations ---
t("new: string and Kernel Pathname()") { [Pathname.new("a/b").to_s, Pathname("a/b").to_s] }
t("new: nil raises TypeError") { Pathname.new(nil) }
t("+: joins relative path") { (Pathname("a/b") + "c/d").to_s }
t("+: absolute rhs overrides lhs") { (Pathname("a/b") + "/x/y").to_s }
t("+: with dotdot") { (Pathname("a/b") + "../c").to_s }
t("join: multiple parts") { Pathname("a").join("b", Pathname("c"), "d.rb").to_s }
t("join: empty args returns self") { p = Pathname("a"); p.join.to_s }
t("basename: with and without ext") { [Pathname("/a/b/c.rb").basename.to_s, Pathname("/a/b/c.rb").basename(".rb").to_s] }
t("basename: wildcard .*") { Pathname("/a/b/c.tar.gz").basename(".*").to_s }
t("dirname: returns Pathname") { d = Pathname("/a/b/c.rb").dirname; [d.class, d.to_s] }
t("extname: returns string") { [Pathname("a.rb").extname, Pathname(".rc").extname] }
t("split: returns pair of Pathnames") { Pathname("/a/b/c.rb").split.map(&:to_s) }
t("cleanpath: resolves dot and dotdot") { Pathname("a/./b/../c").cleanpath.to_s }
t("cleanpath: leading dotdot on absolute") { Pathname("/../a/b/").cleanpath.to_s }
t("parent: root parent is root") { Pathname("/").parent.to_s }
t("parent: nested path") { Pathname("/a/b/c").parent.to_s }
t("root?: root vs non-root") { [Pathname("/").root?, Pathname("/a").root?] }
t("absolute?: vs relative?") { [Pathname("/a").absolute?, Pathname("a").relative?] }
t("sub: replaces pattern") { Pathname("a/b/c.rb").sub("b", "z").to_s }
t("sub_ext: replaces extension") { Pathname("a/b/c.rb").sub_ext(".py").to_s }
t("sub_ext: adds extension when none") { Pathname("a/b/c").sub_ext(".txt").to_s }
t("expand_path: with explicit base") { Pathname("../c.rb").expand_path("/a/b").to_s }
t("relative_path_from: sibling") { Pathname("/a/b/c").relative_path_from(Pathname("/a/b/d")).to_s }
t("relative_path_from: parent to child") { Pathname("/a/b/c/d").relative_path_from(Pathname("/a/b")).to_s }
t("relative_path_from: child to parent") { Pathname("/a/b").relative_path_from(Pathname("/a/b/c/d")).to_s }
t("relative_path_from: abs vs rel raises ArgumentError") {
  Pathname("/a/b").relative_path_from(Pathname("a/b"))
}
t("ascend: yields paths to root") {
  out = []
  Pathname("/a/b/c").ascend { |p| out << p.to_s }
  out
}
t("descend: yields paths from root") {
  out = []
  Pathname("/a/b/c").descend { |p| out << p.to_s }
  out
}
t("ascend: break with value") {
  Pathname("/a/b/c").ascend { |p| break p.to_s if p.to_s == "/a/b" }
}
t("each_filename: yields components") { Pathname("a/b/c.rb").each_filename.to_a }
t("==: equal Pathnames") { Pathname("a/b") == Pathname("a/b") }
t("==: Pathname not equal to String") { Pathname("a/b") == "a/b" }
t("eql?: and hash") {
  [Pathname("a/b").eql?(Pathname("a/b")), Pathname("a/b").hash == Pathname("a/b").hash]
}
t("<=>: ordering") { [Pathname("a") <=> Pathname("b"), Pathname("a") <=> "a"] }
t("to_path: matches to_s") { p = Pathname("a/b"); p.to_path == p.to_s }
t("fnmatch?: basic and FNM_PATHNAME") {
  [Pathname("a/b.rb").fnmatch?("*.rb"), Pathname("a/b.rb").fnmatch?("*.rb", File::FNM_PATHNAME)]
}
t("fnmatch: alias") { Pathname("foo.txt").fnmatch("*.txt") }

# --- Filesystem operations inside TMP_PN ---
t("mkpath: creates nested dirs") {
  d = pn("nest/a/b")
  d.mkpath
  d.directory?
}
t("mkdir: and rmdir") {
  d = pn("single_dir")
  d.mkdir
  e1 = d.directory?
  d.rmdir
  [e1, d.exist?]
}
t("rmtree: removes nested tree") {
  root = pn("rm_tree")
  (root / "sub").mkpath
  (root / "sub" / "f.txt").write("x")
  root.rmtree
  root.exist?
}
t("write: and read") {
  f = pn("w1.txt")
  f.write("hello pn")
  f.read
}
t("binwrite: and binread") {
  f = pn("b1.bin")
  f.binwrite("\x00\xFF\x01".b)
  f.binread.bytes
}
t("readlines: with chomp true") {
  f = pn("rl1.txt")
  f.write("a\nb\nc")
  f.readlines(chomp: true)
}
t("open: block returns block value") {
  f = pn("o1.txt")
  f.write("abc")
  f.open("r") { |io| io.read }
}
t("predicates: exist? file? directory? zero? empty? size size?") {
  f = pn("pred.txt")
  f.write("")
  [f.exist?, f.file?, f.directory?, f.zero?, f.empty?, f.size, f.size?]
}
t("size?: non-empty returns byte count") {
  f = pn("sz.txt")
  f.write("1234")
  f.size?
}
t("readable?: writable?") {
  f = pn("rw.txt")
  f.write("x")
  [f.readable?, f.writable?]
}
t("children: with false returns relative basenames") {
  d = pn("ch_dir")
  d.mkpath
  (d / "b.txt").write("1")
  (d / "a.txt").write("2")
  d.children(false).map(&:to_s).sort
}
t("children: with true returns full Pathnames") {
  d = pn("ch_dir2")
  d.mkpath
  (d / "x.txt").write("1")
  d.children(true).map { |c| c.basename.to_s }
}
t("each_child: with false yields basenames") {
  d = pn("ec_dir")
  d.mkpath
  (d / "m").write("1")
  (d / "n").write("2")
  out = []
  d.each_child(false) { |c| out << c.to_s }
  out.sort
}
t("entries: includes . and ..") {
  d = pn("ent_dir")
  d.mkpath
  (d / "f").write("1")
  d.entries.map(&:to_s).sort
}
t("glob: matches files under dir") {
  d = pn("gl_dir")
  d.mkpath
  (d / "a.rb").write("1")
  (d / "b.txt").write("2")
  d.glob("*.rb").map { |p| p.basename.to_s }
}
t("find: walks tree recursively") {
  d = pn("fn_dir")
  (d / "sub").mkpath
  (d / "a.txt").write("1")
  (d / "sub" / "b.txt").write("2")
  out = []
  d.find { |p| out << p.relative_path_from(d).to_s }
  out.sort
}
t("rename: moves file") {
  a = pn("ren_a")
  b = pn("ren_b")
  a.write("moved")
  a.rename(b)
  [a.exist?, b.read]
}
t("delete: removes file") {
  f = pn("del.txt")
  f.write("x")
  f.delete
  f.exist?
}
t("unlink: removes file") {
  f = pn("unl.txt")
  f.write("x")
  f.unlink
  f.exist?
}
t("truncate: shrinks file") {
  f = pn("tr.txt")
  f.write("abcdef")
  f.truncate(2)
  f.read
}
t("make_symlink: readlink and realpath") {
  tgt = pn("sym_tgt")
  lnk = pn("sym_lnk")
  tgt.write("hi")
  lnk.make_symlink(tgt)
  [lnk.symlink?, lnk.readlink.basename.to_s, lnk.realpath.basename.to_s]
}
t("stat: and lstat") {
  f = pn("st.txt")
  f.write("123")
  [f.stat.size, f.lstat.file?]
}
t("chmod: updates mode") {
  f = pn("cm.txt")
  f.write("x")
  f.chmod(0o444)
  m = f.stat.mode & 0o777
  f.chmod(0o644)
  m
}
t("utime: sets fixed mtime and atime") {
  f = pn("ut.txt")
  f.write("x")
  ts = Time.utc(2025, 1, 2, 3, 4, 5)
  f.utime(ts, ts)
  [f.atime.utc.to_i, f.mtime.utc.to_i]
}
t("chain: join cleanpath sub_ext") {
  Pathname("a/b").join("../c/file.rb").cleanpath.sub_ext(".json").to_s
}
