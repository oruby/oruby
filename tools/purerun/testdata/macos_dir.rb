require "tmpdir"
require "fileutils"
require "tempfile"
require "pathname"
GD = Dir.mktmpdir("oruby-gl-")
at_exit { FileUtils.rm_rf(GD) }
Dir.chdir(GD) { FileUtils.mkdir_p(%w[Sub/Deep other .Hid]); FileUtils.touch(%w[UPPER.RB a.rb B.rb c.Txt Sub/X.RB Sub/y.rb Sub/Deep/Z.rb other/Q.RB .Hid/h.RB .Dot.rb É.rb é2.rb]) }
["*.rb", "*.RB", "upper.rb", "UPPER.rb", "Upper.*", "[a-c]*", "[A-C]*", "[^a-c]*", "u*", "?.RB", "sub/*.rb", "SUB/x.rb", "sub/X.rb", "SUB", "sub", "sub/", "s*/", "S*/x.*", "**/*.rb", "**/x.rb", "**/deep/*", "**/DEEP", "sub/**/z.RB", "{a,b}.RB", "{UPPER,upper}.rb", "{Sub,OTHER}/*.rb", ".dot.rb", ".d*", ".h*/*.rb", "a.\\rb", "A.\\RB", "\\a.RB", "é.rb", "É*", "é*", "a.rb", "A.RB", "nope", "./a.RB", "./*.txt", "Sub/../*/y.RB", "Sub/../A.rb", "sub/../a.r?", "*/*/*.RB"].each { |g|
  t("glob #{g}") { Dir.glob(g, base: GD).sort } }
t("dotmatch") { Dir.glob("*.rb", File::FNM_DOTMATCH, base: GD).sort }
t("casefold") { Dir.glob("*.rb", File::FNM_CASEFOLD, base: GD).sort }
t("abs") { Dir.glob("#{GD}/SUB/*.rb").map { |x| x.sub(GD, "D") }.sort }
t("abs other case dir") { Dir.glob("#{GD}/sub").map { |x| x.sub(GD, "D") } }
t("abs parent case") { Dir.glob("#{GD.upcase}/a.rb").map { |x| x.sub(/.*\//, "") } }
t("chdir") { Dir.chdir(GD) { [Dir["*.RB"].sort, Dir["SUB/Y.rb"], Dir["a.RB"]] } }
t("many") { Dir.glob(["A.rb", "*.txt"], base: GD) }
t("fnmatch") { [File.fnmatch("*.rb", "A.RB"), File.fnmatch("a", "A"), File.fnmatch("[a-z]", "B"), File.fnmatch("*.rb", "A.RB", File::FNM_SYSCASE), File::FNM_SYSCASE] }
t("Pathname glob") { [Pathname(GD).glob("*.RB").map { |x| x.basename.to_s }.sort, Pathname.glob("*.txt", base: GD).map(&:to_s)] }
t("chmod bits") { [04755, 02755, 01755, 07777, 0644, 010644].map { |m| f = "#{GD}/a.rb"; File.chmod(m, f); "%o" % (File.stat(f).mode & 07777) } }
t("File#chmod") { File.open("#{GD}/a.rb") { |f| [01644, 02644, 04600].map { |m| f.chmod(m); "%o" % (f.stat.mode & 07777) } } }
t("chmod dir") { File.chmod(01777, "#{GD}/other"); s = File.stat("#{GD}/other"); ["%o" % (s.mode & 07777), s.sticky?, s.setuid?] }
t("lchmod") { File.lchmod(01600, "#{GD}/a.rb"); "%o" % (File.stat("#{GD}/a.rb").mode & 07777) }
t("Pathname chmod") { Pathname("#{GD}/a.rb").chmod(02600); Pathname("#{GD}/a.rb").stat.setgid? }
t("open perm") { File.open("#{GD}/op", "w", 01640) { }; "%o" % (File.stat("#{GD}/op").mode & 07777) }
t("umask") { [File.umask(022), File.umask].size }
t("Tempfile.create <<") { Tempfile.create { |f| (f << "a").equal?(f) } }
[nil, 1, :a, [], "a\0b", Object].each { |v| t("Pathname.new #{v.inspect}") { Pathname.new(v) } ; t("Pathname() #{v.inspect}") { Pathname(v) } }
class TP; def to_path = "tp"; end
class TS; def to_str = "ts"; end
class TB; def to_path = 1; end
class TM; def to_path = TS.new; end
t("Pathname conv") { [Pathname.new(TP.new), Pathname.new(TS.new), Pathname.new(Pathname("x"))].map(&:to_s) }
t("Pathname bad to_path") { Pathname.new(TB.new) }
t("Pathname to_path to_str") { Pathname.new(TM.new).to_s }
t("Pathname + nil") { Pathname("a") + nil }
t("Pathname join nil") { Pathname("a").join(nil) }
t("Pathname join 1") { Pathname("a").join("b", 1) }
t("Pathname no args") { Pathname.new }
t("enum next") { %i[each each_child].map { |m| e = Dir.new("#{GD}/Sub").send(m); a = []; begin; loop { a << e.next }; end; a.sort } }
t("enum next class") { [Dir.foreach("#{GD}/Sub"), Dir.each_child("#{GD}/Sub")].map { |e| a = [e.next, e.peek, e.next]; e.rewind; [a.size, a[1] == a[2], e.next == a[0]] } }
t("enum inspect") { [Dir.foreach(GD), Dir.each_child(GD), Dir.new(GD).each_child].map { |e| e.inspect.gsub(GD, "D") } }
t("enum ops") { e = Dir.each_child("#{GD}/Sub"); [e.with_index.map { |x, i| i }, e.each_slice(2).map(&:size), e.lazy.map(&:upcase).first(1).size, e.size, e.include?("Deep")] }
t("enum break") { Dir.foreach(GD) { |x| break 5 } }
t("each raise") { Dir.each_child(GD) { |x| raise "z" } }
t("each returns") { [Dir.foreach(GD) { }, Dir.each_child(GD) { }, Dir.new(GD).each { }.class, Dir.new(GD).each_child { }.class] }
t("enum missing") { Dir.foreach("#{GD}/nope").next rescue $!.class }
t("fnmatch letters") { cf = File::FNM_CASEFOLD; [File.fnmatch("é*", "É", cf), File.fnmatch("[é]", "É", cf), File.fnmatch("[à-ü]", "É", cf), File.fnmatch("[a-c]", "B", cf), File.fnmatch("ж", "Ж", cf), File.fnmatch("[^é]", "É", cf)] }
t("Enumerator text") { ["a".enum_for(:x, "s", :y, nil), "a".to_enum(:x, "s", k: "v"), [1].each_slice(2)].map(&:inspect) }
