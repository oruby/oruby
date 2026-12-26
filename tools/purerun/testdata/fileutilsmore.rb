require "fileutils"
require "stringio"
require "tmpdir"
FD = Dir.mktmpdir("oruby-fumore-")
at_exit { FileUtils.rm_rf(FD) }
def w(n, s = n) = (File.write(File.join(FD, n), s); File.join(FD, n))
def f(n) = File.join(FD, n)
def out; s = StringIO.new; e, eo = $stderr, $stdout; $stderr = $stdout = s; yield; s.string.gsub(FD, "D"); ensure $stderr = e; $stdout = eo; end
def tree(n) = Dir.glob("**/*", File::FNM_DOTMATCH, base: f(n)).sort
t("lists") { [FileUtils.commands.sort, FileUtils.options.sort, FileUtils.options_of(:rm), FileUtils.have_option?(:cp, :noop), FileUtils.have_option?("mv", :mode), FileUtils.collect_method(:preserve).sort] }
t("have_option? bad") { FileUtils.have_option?(:nope, :noop) }
t("methods") { FileUtils.singleton_methods(false).sort - [:private_module_function] }
t("VERSION") { FileUtils::VERSION }
t("verbose texts") { a = w("v1"); out { FileUtils.cp(a, f("v2"), verbose: true); FileUtils.mv(f("v2"), f("v3"), verbose: true); FileUtils.rm(f("v3"), verbose: true); FileUtils.mkdir_p(f("vd/e"), mode: 0700, verbose: true); FileUtils.rm_rf(f("vd"), verbose: true); FileUtils.touch(a, verbose: true, nocreate: true); FileUtils.chmod(0600, a, verbose: true); FileUtils.chmod("u=rw,go+r", a, verbose: true); FileUtils.ln_s(a, f("vl"), verbose: true, force: true); FileUtils.rm_f(f("vl"), verbose: true); FileUtils.cd(FD, verbose: true) { } } }
t("Verbose") { out { FileUtils::Verbose.mkdir(f("vb")); FileUtils::Verbose.rmdir(f("vb")) } + File.exist?(f("vb")).to_s }
t("DryRun") { a = w("dr"); [out { FileUtils::DryRun.rm(a); FileUtils::DryRun.cp_r(a, f("dr2")); FileUtils::DryRun.mkdir_p([f("x"), f("y")]) }, File.exist?(a), File.exist?(f("dr2")), File.exist?(f("x"))] }
t("NoWrite") { a = w("nw"); FileUtils::NoWrite.rm_rf(a); FileUtils::NoWrite.mv(a, f("nw2")); FileUtils::NoWrite.chmod(0, a); [File.exist?(a), File.exist?(f("nw2")), FileUtils::NoWrite.pwd, FileUtils::NoWrite.compare_file(a, a)] }
t("NoWrite bad kw") { FileUtils::NoWrite.rm("x", nope: 1) }
t("bad kw") { FileUtils.rm("x", nope: 1) }
class Inc; include FileUtils; def go(p) = (mkdir_p(p); touch(File.join(p, "a")); File.exist?(File.join(p, "a"))); end
t("include") { Inc.new.go(f("inc")) }
t("include private") { Inc.new.mkdir_p("x") }
class IncV; include FileUtils::NoWrite; def go(p) = (mkdir_p(p); File.exist?(p)); end
t("include NoWrite") { IncV.new.go(f("incn")) }
t("returns") { a = w("r1"); [FileUtils.mkdir(f("rd")), FileUtils.mkdir_p(f("rd/a/b")), FileUtils.cp(a, f("r2")), FileUtils.rm(f("r2")), FileUtils.touch(a), FileUtils.rm_rf(f("rd")), FileUtils.mkdir(f("rn"), noop: true)].inspect.gsub(FD, "D") }
t("cp to dir") { a = w("c1"); FileUtils.mkdir(f("cd")); FileUtils.cp([a, w("c2")], f("cd")); tree("cd") }
t("cp many to file") { FileUtils.cp([w("c3"), w("c4")], f("c5")) rescue $!.class }
t("cp same") { a = w("c6"); (FileUtils.cp(a, a)) rescue [$!.class, $!.message.gsub(FD, "D")] }
t("cp missing") { FileUtils.cp(f("nope"), f("c7")) rescue $!.class }
t("cp dir") { FileUtils.mkdir_p(f("cx")); FileUtils.cp(f("cx"), f("cy")) rescue $!.class }
t("cp preserve") { a = w("p1"); File.chmod(0751, a); File.utime(1000, 2000, a); FileUtils.cp(a, f("p2"), preserve: true); s = File.stat(f("p2")); ["%o" % (s.mode & 0777), s.mtime.to_i] }
t("cp keeps mode?") { a = w("p3"); File.chmod(0711, a); FileUtils.cp(a, f("p4")); "%o" % (File.stat(f("p4")).mode & 0777) }
t("cp_r tree") { FileUtils.mkdir_p(f("t1/a/.h")); w("t1/a/x"); w("t1/a/.h/y"); File.symlink("x", f("t1/a/l")); FileUtils.cp_r(f("t1"), f("t2")); [tree("t2"), File.symlink?(f("t2/a/l")), File.readlink(f("t2/a/l"))] }
t("cp_r dot") { FileUtils.mkdir_p(f("t3")); FileUtils.cp_r(f("t1/."), f("t3")); tree("t3") }
t("cp_r into") { FileUtils.mkdir_p(f("t4")); FileUtils.cp_r(f("t1"), f("t4")); tree("t4") }
t("cp_r remove_destination") { FileUtils.cp_r(f("t1/a/x"), w("rdst", "old"), remove_destination: true); File.read(f("rdst")) }
t("cp_lr") { FileUtils.cp_lr(f("t1/a/.h"), f("lr")); File.stat(f("lr/y")).nlink }
t("mv dir") { FileUtils.mv(f("t4"), f("t5")); [File.exist?(f("t4")), tree("t5").size] }
t("mv into dir") { FileUtils.mv(w("m1"), f("t5")); File.exist?(f("t5/m1")) }
t("mv over") { FileUtils.mv(w("m2", "new"), w("m3", "old")); File.read(f("m3")) }
t("mv missing") { FileUtils.mv(f("nope"), f("m4")) rescue $!.class }
t("mv missing force") { FileUtils.mv(f("nope"), f("m4"), force: true) }
t("rm missing") { FileUtils.rm(f("nope")) rescue $!.class }
t("rm force") { FileUtils.rm(f("nope"), force: true).size }
t("rm dir") { FileUtils.rm(f("t5")) rescue $!.class.ancestors.include?(SystemCallError) }
t("rm_r") { FileUtils.rm_r([f("t5"), f("t3")]); [File.exist?(f("t5")), File.exist?(f("t3"))] }
t("rm_r missing") { FileUtils.rm_r(f("nope")) rescue $!.class }
t("rm_rf secure") { FileUtils.mkdir_p(f("sec/a")); FileUtils.rm_rf(f("sec"), secure: true); File.exist?(f("sec")) }
t("rm_r link") { FileUtils.mkdir_p(f("lt/a")); File.symlink(f("lt"), f("lk")); FileUtils.rm_r(f("lk")); [File.exist?(f("lt/a")), File.symlink?(f("lk"))] }
t("remove_entry_secure") { FileUtils.mkdir_p(f("res/a")); FileUtils.remove_entry_secure(f("res")); File.exist?(f("res")) }
t("remove_dir, remove_file") { FileUtils.mkdir_p(f("rdd/a")); FileUtils.remove_dir(f("rdd")); FileUtils.remove_file(w("rff")); FileUtils.remove_file(f("nope"), true); [File.exist?(f("rdd")), File.exist?(f("rff"))] }
t("rmdir parents") { FileUtils.mkdir_p(f("pa/b/c")); Dir.chdir(FD) { FileUtils.rmdir("pa/b/c", parents: true) }; File.exist?(f("pa")) }
t("rmdir full") { FileUtils.mkdir_p(f("fu/b")); FileUtils.rmdir(f("fu")) rescue $!.class }
t("mkdir exists") { FileUtils.mkdir(f("fu")) rescue $!.class }
t("mkdir_p file") { FileUtils.mkdir_p(w("mf")) rescue $!.class }
t("mkdir mode") { FileUtils.mkdir(f("mm"), mode: 0711); "%o" % (File.stat(f("mm")).mode & 0777) }
t("mkdir slash") { FileUtils.mkdir(f("ms") + "/"); File.directory?(f("ms")) }
%w[u+x go-r a=r u=rwx,g=rx,o= +x -w u=g g+s o+t a+X].each { |m| t("chmod #{m}") { FileUtils.rm_f(f("ch")); a = w("ch"); File.chmod(0644, a); FileUtils.chmod(m, a); "%o" % (File.stat(a).mode & 07777) } }
t("chmod bad") { FileUtils.chmod("q+x", w("ch2")) }
t("chmod bad 2") { FileUtils.chmod("u+q", w("ch3")) }
t("chmod_R") { FileUtils.mkdir_p(f("cr/a")); w("cr/a/f"); FileUtils.chmod_R("go-rwx", f("cr")); ["cr", "cr/a", "cr/a/f"].map { |n| "%o" % (File.stat(f(n)).mode & 0777) } }
t("chown same") { FileUtils.chown(nil, nil, w("co")).size }
t("chown user") { FileUtils.chown(Process.uid, Process.gid.to_s, w("co")).size }
t("chown bad") { FileUtils.chown("no_such_user_x", nil, w("co")) }
t("chown_R") { FileUtils.chown_R(nil, nil, f("cr")).size }
t("ln") { a = w("l1"); FileUtils.ln(a, f("l2")); [File.stat(a).nlink, File.identical?(a, f("l2"))] }
t("ln exists") { FileUtils.ln(f("l1"), f("l2")) rescue $!.class }
t("ln force") { FileUtils.ln(f("l1"), w("l3"), force: true); File.identical?(f("l1"), f("l3")) }
t("ln_s relative") { FileUtils.mkdir_p(f("lr1/a")); FileUtils.ln_s(f("l1"), f("lr1/a/z"), relative: true); File.readlink(f("lr1/a/z")) }
t("ln_sr") { FileUtils.ln_sr(f("l1"), f("lr1/q")); File.readlink(f("lr1/q")) }
t("ln_sf") { FileUtils.ln_sf("a", f("lsf")); FileUtils.ln_sf("b", f("lsf")); File.readlink(f("lsf")) }
t("touch mtime") { a = w("to"); FileUtils.touch(a, mtime: Time.at(5000)); [File.mtime(a).to_i, File.atime(a).to_i] }
t("touch new mtime") { FileUtils.touch(f("tn"), mtime: Time.at(6000)); File.mtime(f("tn")).to_i }
t("touch list") { FileUtils.touch([f("ta"), f("tb")]); [File.exist?(f("ta")), File.size(f("tb"))] }
t("touch no dir") { FileUtils.touch(f("nodir/x")) rescue $!.class }
t("install") { FileUtils.install(w("i1"), f("i2"), mode: 0751); "%o" % (File.stat(f("i2")).mode & 0777) }
t("install text mode") { FileUtils.install(f("i1"), f("i3"), mode: "u=rwx,go=r", preserve: true); "%o" % (File.stat(f("i3")).mode & 0777) }
t("install same") { m = File.mtime(f("i2")); FileUtils.install(f("i1"), f("i2")); File.mtime(f("i2")) == m }
t("compare_file") { [FileUtils.compare_file(w("e1", "a"), w("e2", "a")), FileUtils.cmp(f("e1"), w("e3", "b")), FileUtils.identical?(f("e1"), w("e4", "aa"))] }
t("compare_file missing") { FileUtils.compare_file(f("e1"), f("nope")) rescue $!.class }
t("uptodate?") { a = w("u1"); b = w("u2"); File.utime(1, 100, a); File.utime(1, 50, b); [FileUtils.uptodate?(a, [b]), FileUtils.uptodate?(b, [a]), FileUtils.uptodate?(a, [f("nope")]), FileUtils.uptodate?(f("nope"), [a])] }
t("cd block") { d = Dir.pwd; r = FileUtils.cd(FD) { |x| [x == FD, File.realpath(Dir.pwd) == File.realpath(FD)] }; [r, Dir.pwd == d] }
t("Pathname") { require "pathname"; x = Pathname(f("pn")); FileUtils.mkdir_p(x + "a"); FileUtils.touch(x + "b"); FileUtils.cp(x + "b", x + "c"); FileUtils.rm_r([x + "a"]); tree("pn") }
t("nil path") { FileUtils.rm(nil) }
t("integer path") { FileUtils.touch(1) }
t("mktmpdir block") { d = Dir.mktmpdir { |x| File.write("#{x}/a", ""); x }; File.exist?(d) }
Dir.chdir(FD) { FileUtils.mkdir_p("en/s"); FileUtils.touch(%w[en/a en/b]) }
EN = f("en")
t("Dir enums") { [Dir.foreach(EN).sort, Dir.each_child(EN).sort, Dir.new(EN).each.sort, Dir.new(EN).each_child.sort, Dir.each_child(EN).with_index.map { |x, i| i }] }
t("Dir enum kw") { [Dir.foreach(EN, encoding: "UTF-8").sort, Dir.each_child(EN, encoding: "BINARY").map { |x| x.encoding.to_s }.uniq] }
t("Dir enum text") { [Dir.foreach(EN), Dir.each_child(EN), Dir.new(EN).each, Dir.new(EN).each_child].map { |e| e.inspect.gsub(FD, "D") } }
t("Dir enum size") { [Dir.foreach(EN).size, Dir.new(EN).each.size] }
t("Dir enum missing") { Dir.foreach(f("nope")).to_a rescue $!.class }
t("Dir enum next") { e = Dir.new(EN).each_child; a = [e.next, e.next, e.next].sort; [a, (e.next rescue $!.class)] }
require "etc"
t("Etc") { u = Etc.getpwuid; [u.uid == Process.uid, u.dir == Dir.home, Etc.getpwnam(u.name).uid == u.uid, Etc.getpwnam("root").uid, Etc.getpwuid(0).name, Etc.getgrgid(0).gid, Etc.getgrnam(Etc.getgrgid(0).name).gid, Etc.getlogin.class] }
t("Etc missing") { [(Etc.getpwnam("no_such_x") rescue $!.message), (Etc.getgrnam("no_such_x") rescue $!.message), (Etc.getpwuid(987654) rescue $!.message), (Etc.getpwnam(1) rescue $!.message)] }
t("Etc root") { r = Etc.getpwnam("root"); [r.gid, r.dir.class, r.shell.class, r.members == r.class.members] }
t("Etc iterate") { a = []; Etc.passwd { |x| a << x.name }; g = Etc::Group.each.map(&:gid); [a.include?("root"), g.include?(0), Etc.passwd.class] }
t("Etc uid of file") { Etc.getpwuid(File.stat(FD).uid).uid == Process.uid }
