require "fileutils"
require "stringio"
require "tmpdir"

TMP_FU = Dir.mktmpdir("oruby-fu-hard-")
at_exit { FileUtils.remove_entry(TMP_FU) if File.exist?(TMP_FU) }

def fup(name)
  File.join(TMP_FU, name)
end

# --- mkdir / mkdir_p / makedirs / mkpath / rmdir ---
t("mkdir: single dir") {
  p = fup("d1")
  FileUtils.mkdir(p)
  Dir.exist?(p)
}
t("mkdir: array of dirs") {
  dirs = [fup("d2a"), fup("d2b")]
  FileUtils.mkdir(dirs)
  dirs.all? { |d| Dir.exist?(d) }
}
t("mkdir: existing raises Errno::EEXIST") {
  p = fup("d3")
  FileUtils.mkdir(p)
  begin FileUtils.mkdir(p); rescue Errno::EEXIST => e; e.class; end
}
t("mkdir_p: nested dirs") {
  p = fup("nest/a/b/c")
  FileUtils.mkdir_p(p)
  Dir.exist?(p)
}
t("mkdir_p: existing is no-op") {
  p = fup("nest_ok/a")
  FileUtils.mkdir_p(p)
  FileUtils.mkdir_p(p)
  Dir.exist?(p)
}
t("makedirs: alias for mkdir_p") {
  p = fup("md1/x/y")
  FileUtils.makedirs(p)
  Dir.exist?(p)
}
t("mkpath: alias for mkdir_p") {
  p = fup("mp1/x/y")
  FileUtils.mkpath(p)
  Dir.exist?(p)
}
t("mkdir_p: with mode option") {
  p = fup("dmode")
  FileUtils.mkdir_p(p, mode: 0o755)
  File.stat(p).mode & 0o755
}
t("rmdir: empty dir") {
  p = fup("rd1")
  FileUtils.mkdir(p)
  FileUtils.rmdir(p)
  Dir.exist?(p)
}
t("rmdir: parents true removes empty parents") {
  root = fup("rdp")
  leaf = File.join(root, "a", "b")
  FileUtils.mkdir_p(leaf)
  FileUtils.rmdir(leaf, parents: true)
  [Dir.exist?(leaf), Dir.exist?(File.join(root, "a"))]
}
t("rmdir: non-empty raises Errno::ENOTEMPTY") {
  p = fup("rd_ne")
  FileUtils.mkdir(p)
  File.write(File.join(p, "f"), "1")
  begin FileUtils.rmdir(p); rescue Errno::ENOTEMPTY => e; e.class; end
}

# --- touch ---
t("touch: creates new file") {
  p = fup("t1")
  FileUtils.touch(p)
  File.exist?(p)
}
t("touch: multiple files") {
  ps = [fup("t2a"), fup("t2b")]
  FileUtils.touch(ps)
  ps.all? { |p| File.exist?(p) }
}
t("touch: nocreate true skips missing") {
  p = fup("t3_missing")
  begin
    FileUtils.touch(p, nocreate: true)
    File.exist?(p)
  rescue Errno::ENOENT => e
    e.class
  end
}
t("touch: explicit fixed mtime") {
  p = fup("t4")
  ts = Time.utc(2025, 1, 2, 3, 4, 5)
  FileUtils.touch(p, mtime: ts)
  File.mtime(p).utc.to_i
}

# --- cp / copy / cp_r ---
t("cp: file to file") {
  a = fup("cp1_a"); b = fup("cp1_b")
  File.write(a, "hello")
  FileUtils.cp(a, b)
  File.read(b)
}
t("cp: file to dir") {
  a = fup("cp2.txt"); d = fup("cp2_dir")
  File.write(a, "in_dir")
  FileUtils.mkdir(d)
  FileUtils.cp(a, d)
  File.read(File.join(d, "cp2.txt"))
}
t("cp: array of files to dir") {
  a = fup("cp3_a"); b = fup("cp3_b"); d = fup("cp3_dir")
  File.write(a, "1"); File.write(b, "2")
  FileUtils.mkdir(d)
  FileUtils.cp([a, b], d)
  [File.read(File.join(d, "cp3_a")), File.read(File.join(d, "cp3_b"))]
}
t("cp: preserve true keeps mtime") {
  a = fup("cp4_a"); b = fup("cp4_b")
  File.write(a, "ts")
  ts = Time.utc(2024, 6, 1, 12, 0, 0)
  File.utime(ts, ts, a)
  FileUtils.cp(a, b, preserve: true)
  File.mtime(b).utc.to_i
}
t("cp: missing source raises Errno::ENOENT") {
  begin FileUtils.cp(fup("no_src"), fup("no_dst")); rescue Errno::ENOENT => e; e.class; end
}
t("copy: alias for cp") {
  a = fup("cp5_a"); b = fup("cp5_b")
  File.write(a, "copy")
  FileUtils.copy(a, b)
  File.read(b)
}
t("cp_r: recursive directory tree") {
  src = fup("cpr_src"); dst = fup("cpr_dst")
  FileUtils.mkdir_p(File.join(src, "sub"))
  File.write(File.join(src, "a"), "1")
  File.write(File.join(src, "sub", "b"), "2")
  FileUtils.cp_r(src, dst)
  [File.read(File.join(dst, "a")), File.read(File.join(dst, "sub", "b"))]
}

# --- mv / move ---
t("mv: renames file") {
  a = fup("mv1_a"); b = fup("mv1_b")
  File.write(a, "moved")
  FileUtils.mv(a, b)
  [File.exist?(a), File.read(b)]
}
t("mv: overwrites existing file") {
  a = fup("mv2_a"); b = fup("mv2_b")
  File.write(a, "new"); File.write(b, "old")
  FileUtils.mv(a, b)
  [File.exist?(a), File.read(b)]
}
t("mv: file into directory") {
  a = fup("mv3.txt"); d = fup("mv3_dir")
  File.write(a, "into")
  FileUtils.mkdir(d)
  FileUtils.mv(a, d)
  [File.exist?(a), File.read(File.join(d, "mv3.txt"))]
}
t("move: alias for mv") {
  a = fup("mv4_a"); b = fup("mv4_b")
  File.write(a, "mv")
  FileUtils.move(a, b)
  File.read(b)
}

# --- rm / rm_f / rm_r / rm_rf / rmtree / safe_unlink ---
t("rm: removes file") {
  a = fup("rm1")
  File.write(a, "1")
  FileUtils.rm(a)
  File.exist?(a)
}
t("rm: array of files") {
  ps = [fup("rm2a"), fup("rm2b")]
  ps.each { |p| File.write(p, "1") }
  FileUtils.rm(ps)
  ps.map { |p| File.exist?(p) }
}
t("rm: missing raises Errno::ENOENT") {
  begin FileUtils.rm(fup("rm_missing")); rescue Errno::ENOENT => e; e.class; end
}
t("rm: force true ignores missing") {
  FileUtils.rm(fup("rm_missing_f"), force: true)
  true
}
t("rm_f: ignores missing") {
  FileUtils.rm_f(fup("rmf_missing"))
  true
}
t("safe_unlink: alias for rm_f") {
  a = fup("su1")
  File.write(a, "1")
  FileUtils.safe_unlink(a, fup("su_missing"))
  File.exist?(a)
}
t("rm_r: removes recursive tree") {
  root = fup("rmr1")
  FileUtils.mkdir_p(File.join(root, "sub"))
  File.write(File.join(root, "sub", "f"), "1")
  FileUtils.rm_r(root)
  Dir.exist?(root)
}
t("rm_r: missing raises Errno::ENOENT") {
  begin FileUtils.rm_r(fup("rmr_missing")); rescue Errno::ENOENT => e; e.class; end
}
t("rm_rf: ignores missing") {
  FileUtils.rm_rf(fup("rmrf_missing"))
  true
}
t("rmtree: alias for rm_rf") {
  root = fup("rt1")
  FileUtils.mkdir_p(File.join(root, "a"))
  FileUtils.rmtree(root)
  Dir.exist?(root)
}

# --- ln / ln_s / ln_sf ---
t("ln: creates hard link") {
  a = fup("ln1_a"); b = fup("ln1_b")
  File.write(a, "hard")
  FileUtils.ln(a, b)
  [File.read(b), File.identical?(a, b)]
}
t("ln: force true replaces existing") {
  a = fup("ln2_a"); b = fup("ln2_b")
  File.write(a, "new"); File.write(b, "old")
  FileUtils.ln(a, b, force: true)
  File.read(b)
}
t("ln_s: creates symlink") {
  a = fup("lns1_a"); b = fup("lns1_b")
  File.write(a, "sym")
  FileUtils.ln_s(a, b)
  [File.symlink?(b), File.read(b)]
}
t("ln_sf: replaces existing symlink") {
  a1 = fup("lnsf_1"); a2 = fup("lnsf_2"); b = fup("lnsf_b")
  File.write(a1, "one"); File.write(a2, "two")
  FileUtils.ln_s(a1, b)
  FileUtils.ln_sf(a2, b)
  File.read(b)
}

# --- chmod / chmod_R / compare_* / install / cd / uptodate? / noop ---
t("chmod: changes file mode") {
  a = fup("cm1")
  File.write(a, "x")
  FileUtils.chmod(0o444, a)
  m = File.stat(a).mode & 0o777
  FileUtils.chmod(0o644, a)
  m
}
t("chmod_R: changes mode recursively") {
  d = fup("cmr")
  FileUtils.mkdir(d)
  f = File.join(d, "f")
  File.write(f, "x")
  FileUtils.chmod_R(0o755, d)
  File.stat(f).mode & 0o777
}
t("compare_file: same content true") {
  a = fup("cf1_a"); b = fup("cf1_b")
  File.write(a, "same"); File.write(b, "same")
  FileUtils.compare_file(a, b)
}
t("compare_file: different content false") {
  a = fup("cf2_a"); b = fup("cf2_b")
  File.write(a, "aaa"); File.write(b, "bbb")
  FileUtils.compare_file(a, b)
}
t("cmp: alias for compare_file") {
  a = fup("cmp_a"); b = fup("cmp_b")
  File.write(a, "123"); File.write(b, "123")
  FileUtils.cmp(a, b)
}
t("identical?: empty files true") {
  a = fup("id_a"); b = fup("id_b")
  File.write(a, ""); File.write(b, "")
  FileUtils.identical?(a, b)
}
t("compare_stream: StringIO equal and unequal") {
  [
    FileUtils.compare_stream(StringIO.new("abc"), StringIO.new("abc")),
    FileUtils.compare_stream(StringIO.new("abc"), StringIO.new("xyz"))
  ]
}
t("copy_stream: StringIO to StringIO") {
  dst = StringIO.new
  FileUtils.copy_stream(StringIO.new("stream"), dst)
  dst.string
}
t("copy_file: copies file content") {
  a = fup("cpf_a"); b = fup("cpf_b")
  File.write(a, "cpf")
  FileUtils.copy_file(a, b)
  File.read(b)
}
t("install: copies with mode") {
  a = fup("ins_a"); b = fup("ins_b")
  File.write(a, "inst")
  FileUtils.install(a, b, mode: 0o644)
  [File.read(b), File.stat(b).mode & 0o777]
}
t("cd: block restores cwd and returns value") {
  before = FileUtils.pwd
  inside = nil
  d = fup("cd_dir")
  FileUtils.mkdir(d)
  ret = FileUtils.cd(d) { inside = File.basename(FileUtils.pwd); :ok }
  [ret, inside, FileUtils.pwd == before]
}
t("uptodate?: newer true older false missing false") {
  old_f = fup("ut_old"); new_f = fup("ut_new"); miss_f = fup("ut_miss")
  File.write(old_f, "o"); File.write(new_f, "n")
  t1 = Time.utc(2025, 1, 1); t2 = Time.utc(2025, 1, 2)
  File.utime(t1, t1, old_f)
  File.utime(t2, t2, new_f)
  [
    FileUtils.uptodate?(new_f, [old_f]),
    FileUtils.uptodate?(old_f, [new_f]),
    FileUtils.uptodate?(miss_f, [old_f])
  ]
}
t("noop: touch does not create file") {
  p = fup("noop_t")
  FileUtils.touch(p, noop: true)
  File.exist?(p)
}
t("noop: mkdir does not create dir") {
  p = fup("noop_d")
  FileUtils.mkdir(p, noop: true)
  Dir.exist?(p)
}
t("noop: cp does not copy") {
  a = fup("noop_cp_a"); b = fup("noop_cp_b")
  File.write(a, "x")
  FileUtils.cp(a, b, noop: true)
  File.exist?(b)
}
t("noop: rm does not delete") {
  a = fup("noop_rm")
  File.write(a, "x")
  FileUtils.rm(a, noop: true)
  File.exist?(a)
}
t("NoWrite: touch does not create file") {
  p = fup("nw_t")
  FileUtils::NoWrite.touch(p)
  File.exist?(p)
}
t("NoWrite: mkdir_p does not create dir") {
  p = fup("nw_d")
  FileUtils::NoWrite.mkdir_p(p)
  Dir.exist?(p)
}
t("pwd: equals getwd") { FileUtils.pwd == FileUtils.getwd }
t("rm_r: array of dirs") {
  a = fup("rmra"); b = fup("rmrb")
  FileUtils.mkdir_p(a); FileUtils.mkdir_p(b)
  FileUtils.rm_r([a, b])
  [Dir.exist?(a), Dir.exist?(b)]
}
