require "tmpdir"

TMP_DIR = Dir.mktmpdir("oruby-dir-hard-")
at_exit { FileUtils.remove_entry(TMP_DIR) if File.exist?(TMP_DIR) }

def dpath(name)
  File.join(TMP_DIR, name)
end

# Populate fixture tree for glob/entries/children tests
GLOB_ROOT = dpath("glob_root")
Dir.mkdir(GLOB_ROOT)
Dir.mkdir(File.join(GLOB_ROOT, "sub"))
Dir.mkdir(File.join(GLOB_ROOT, "sub", "deep"))
File.write(File.join(GLOB_ROOT, "a.rb"), "1")
File.write(File.join(GLOB_ROOT, "b.rb"), "2")
File.write(File.join(GLOB_ROOT, "c.txt"), "3")
File.write(File.join(GLOB_ROOT, ".hidden"), "4")
File.write(File.join(GLOB_ROOT, "UPPER.RB"), "5")
File.write(File.join(GLOB_ROOT, "sub", "d.rb"), "6")
File.write(File.join(GLOB_ROOT, "sub", "deep", "e.rb"), "7")

# --- mkdir / rmdir / delete / unlink ---
t("mkdir: creates directory and returns 0") {
  p = dpath("m1")
  r = Dir.mkdir(p)
  [r, Dir.exist?(p)]
}
t("mkdir: with explicit mode") {
  p = dpath("m2")
  Dir.mkdir(p, 0o755)
  Dir.exist?(p)
}
t("mkdir: existing raises Errno::EEXIST") {
  p = dpath("m3")
  Dir.mkdir(p)
  begin Dir.mkdir(p); rescue Errno::EEXIST => e; e.class; end
}
t("rmdir: removes empty dir and returns 0") {
  p = dpath("m4")
  Dir.mkdir(p)
  [Dir.rmdir(p), Dir.exist?(p)]
}
t("rmdir: non-empty raises Errno::ENOTEMPTY") {
  p = dpath("m5")
  Dir.mkdir(p)
  File.write(File.join(p, "f"), "x")
  begin Dir.rmdir(p); rescue Errno::ENOTEMPTY => e; e.class; end
}
t("rmdir: missing raises Errno::ENOENT") {
  begin Dir.rmdir(dpath("no_such_dir")); rescue Errno::ENOENT => e; e.class; end
}
t("delete: removes empty dir") {
  p = dpath("m6")
  Dir.mkdir(p)
  [Dir.delete(p), Dir.exist?(p)]
}
t("unlink: removes empty dir") {
  p = dpath("m7")
  Dir.mkdir(p)
  [Dir.unlink(p), Dir.exist?(p)]
}

# --- exist? / empty? ---
t("exist?: dir vs file vs missing") {
  f = dpath("not_a_dir")
  File.write(f, "x")
  [Dir.exist?(GLOB_ROOT), Dir.exist?(f), Dir.exist?(dpath("nope"))]
}
t("empty?: empty dir true") {
  p = dpath("emp1")
  Dir.mkdir(p)
  Dir.empty?(p)
}
t("empty?: non-empty dir false") { Dir.empty?(GLOB_ROOT) }
t("empty?: file returns false") {
  f = dpath("emp_f")
  File.write(f, "")
  Dir.empty?(f)
}
t("empty?: missing raises Errno::ENOENT") {
  begin Dir.empty?(dpath("no_emp")); rescue Errno::ENOENT => e; e.class; end
}

# --- entries / children / foreach / each_child ---
t("entries: includes . and ..") { Dir.entries(GLOB_ROOT).sort }
t("entries: missing raises Errno::ENOENT") {
  begin Dir.entries(dpath("no_ent")); rescue Errno::ENOENT => e; e.class; end
}
t("children: omits . and ..") { Dir.children(GLOB_ROOT).sort }
t("children: empty dir returns []") {
  p = dpath("ch_empty")
  Dir.mkdir(p)
  Dir.children(p)
}
t("children: missing raises Errno::ENOENT") {
  begin Dir.children(dpath("no_ch")); rescue Errno::ENOENT => e; e.class; end
}
t("foreach: with block yields all entries") {
  out = []
  ret = Dir.foreach(GLOB_ROOT) { |e| out << e }
  [ret, out.sort]
}
t("foreach: without block returns Enumerator") {
  e = Dir.foreach(GLOB_ROOT)
  [e.class, e.to_a.sort]
}
t("foreach: break with value") {
  Dir.foreach(GLOB_ROOT) { |e| break :hit if e == "a.rb" }
}
t("each_child: with block yields children") {
  out = []
  ret = Dir.each_child(GLOB_ROOT) { |e| out << e }
  [ret, out.sort]
}
t("each_child: without block returns Enumerator") {
  e = Dir.each_child(GLOB_ROOT)
  [e.class, e.to_a.sort]
}
t("each_child: break with value") {
  Dir.each_child(GLOB_ROOT) { |e| break :hit if e == "b.rb" }
}

# --- Dir.glob / Dir[] ---
t("glob: *.rb with base") { Dir.glob("*.rb", base: GLOB_ROOT).sort }
t("glob: **/*.rb recursive with base") { Dir.glob("**/*.rb", base: GLOB_ROOT).sort }
t("glob: ? single char wildcard") { Dir.glob("?.rb", base: GLOB_ROOT).sort }
t("glob: [ab].rb character class") { Dir.glob("[ab].rb", base: GLOB_ROOT).sort }
t("glob: brace expansion {a,c}.*") { Dir.glob("{a,c}.*", base: GLOB_ROOT).sort }
t("glob: FNM_DOTMATCH includes dotfiles") {
  Dir.glob("*", File::FNM_DOTMATCH, base: GLOB_ROOT).sort
}
t("glob: FNM_CASEFOLD matches uppercase") {
  Dir.glob("*.rb", File::FNM_CASEFOLD, base: GLOB_ROOT).sort
}
t("glob: trailing slash matches dirs only") {
  Dir.glob("*/", base: GLOB_ROOT).sort
}
t("glob: array of patterns") {
  Dir.glob(["*.txt", "sub/*.rb"], base: GLOB_ROOT).sort
}
t("glob: sort true returns sorted array") {
  Dir.glob("*.rb", base: GLOB_ROOT, sort: true)
}
t("glob: block form returns nil and yields") {
  out = []
  ret = Dir.glob("*.rb", base: GLOB_ROOT) { |p| out << p }
  [ret, out.sort]
}
t("glob: no matches returns []") { Dir.glob("*.xyz", base: GLOB_ROOT) }
t("[]: shorthand with base") { Dir["*.rb", base: GLOB_ROOT].sort }

# --- Dir.open / Dir.new instance methods ---
t("open: block returns block value and closes") {
  ref = nil
  res = Dir.open(GLOB_ROOT) { |d| ref = d; d.children.sort }
  [res, ref.closed?]
}
t("new: without block stays open") {
  d = Dir.new(GLOB_ROOT)
  op = !d.closed?
  d.close
  [op, d.closed?]
}
t("read: returns entries one by one then nil") {
  Dir.open(GLOB_ROOT) do |d|
    items = []
    while (entry = d.read)
      items << entry
    end
    [items.sort, d.read]
  end
}
t("each: yields entries and returns self") {
  Dir.open(GLOB_ROOT) do |d|
    out = []
    ret = d.each { |e| out << e }
    [ret.equal?(d), out.sort]
  end
}
t("rewind: resets read position") {
  Dir.open(GLOB_ROOT) do |d|
    first = d.read
    d.read
    d.rewind
    d.read == first
  end
}
t("pos: tell and seek restore position") {
  Dir.open(GLOB_ROOT) do |d|
    d.read
    p = d.tell
    nxt = d.read
    d.seek(p)
    d.read == nxt
  end
}
t("path: returns basename") {
  Dir.open(GLOB_ROOT) { |d| File.basename(d.path) }
}
t("read: on closed dir raises IOError") {
  d = Dir.new(GLOB_ROOT)
  d.close
  d.read
}
t("close: double close is no-op") {
  d = Dir.new(GLOB_ROOT)
  d.close
  d.close
  d.closed?
}

# --- chdir / pwd / getwd / mktmpdir ---
t("pwd: equals getwd and is non-empty") { [Dir.pwd == Dir.getwd, Dir.pwd.length > 0] }
t("chdir: block changes cwd and restores") {
  before = Dir.pwd
  inside = nil
  ret = Dir.chdir(GLOB_ROOT) { inside = File.basename(Dir.pwd); :ok }
  [ret, inside, Dir.pwd == before]
}
t("chdir: missing raises Errno::ENOENT") {
  begin Dir.chdir(dpath("no_chdir")); rescue Errno::ENOENT => e; e.class; end
}
t("mktmpdir: block creates and cleans up") {
  created = nil
  ret = Dir.mktmpdir("sub-") do |td|
    created = td
    [Dir.exist?(td), :done]
  end
  [ret, Dir.exist?(created)]
}
t("mktmpdir: without block creates existing dir") {
  td = Dir.mktmpdir("keep-")
  existed = Dir.exist?(td)
  Dir.rmdir(td)
  [existed, Dir.exist?(td)]
}
t("chain: children select sort") {
  Dir.children(GLOB_ROOT).select { |n| n.end_with?(".rb") }.sort
}
t("glob: empty dir returns []") {
  p = dpath("gl_empty")
  Dir.mkdir(p)
  Dir.glob("*", base: p)
}
t("glob: FNM_EXTGLOB braces") {
  Dir.glob("*.{rb,txt}", File::FNM_EXTGLOB, base: GLOB_ROOT).sort
}
t("glob: sub/**/*.rb") {
  Dir.glob("sub/**/*.rb", base: GLOB_ROOT).sort
}
t("entries: array of strings") {
  Dir.entries(GLOB_ROOT).all? { |e| e.is_a?(String) }
}
t("children: does not include . or ..") {
  ch = Dir.children(GLOB_ROOT)
  [!ch.include?("."), !ch.include?("..")]
}
t("open: each without block returns Enumerator") {
  Dir.open(GLOB_ROOT) { |d| [d.each.class, d.each.to_a.sort] }
}
t("open: pos= restores position") {
  Dir.open(GLOB_ROOT) do |d|
    d.read
    p = d.pos
    nxt = d.read
    d.pos = p
    d.read == nxt
  end
}
t("open: children method on instance") {
  Dir.open(GLOB_ROOT) { |d| d.children.sort }
}
