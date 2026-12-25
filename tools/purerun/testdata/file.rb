# class: File
require "tmpdir"

def with_tmp
  Dir.mktmpdir do |d|
    yield d
  end
end

t("absolute_path: basic") { File.absolute_path("b", "/a") }
t("absolute_path?: basic") { [File.absolute_path?("/a/b"), File.absolute_path?("a/b")] }
t("atime: is Time") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.atime(p).is_a?(Time) } }
t("basename: basic") { [File.basename("/a/b/c.rb"), File.basename("/a/b/c.rb", ".rb"), File.basename("/a/b/c.rb", ".*")] }
t("birthtime: is Time") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.birthtime(p).is_a?(Time) } }
t("blockdev?: false") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.blockdev?(p) } }
t("chardev?: false") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.chardev?(p) } }
t("chmod: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.chmod(0644, p); File.stat(p).mode & 0777 } }
t("ctime: is Time") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.ctime(p).is_a?(Time) } }
t("delete: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); n = File.delete(p); [n, File.exist?(p)] } }
t("directory?: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); [File.directory?(d), File.directory?(p)] } }
t("dirname: basic") { [File.dirname("/a/b/c.rb"), File.dirname("c.rb"), File.dirname("/a")] }
t("empty?: basic") { with_tmp { |d| e = "#{d}/e"; f = "#{d}/f"; File.write(e, ""); File.write(f, "x"); [File.empty?(e), File.empty?(f)] } }
t("executable?: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.chmod(0755, p); File.executable?(p) } }
t("executable_real?: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.chmod(0644, p); File.executable_real?(p) } }
t("exist?: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); [File.exist?(p), File.exist?("#{d}/nope")] } }
t("expand_path: basic") { [File.expand_path("c", "/a/b"), File.expand_path("../c", "/a/b")] }
t("extname: basic") { [File.extname("a.rb"), File.extname("a.tar.gz"), File.extname(".hidden"), File.extname("noext")] }
t("file?: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); [File.file?(p), File.file?(d)] } }
t("flock: basic") { with_tmp { |d| p = "#{d}/f"; File.open(p, "w") { |f| f.flock(File::LOCK_EX | File::LOCK_NB) } } }
t("fnmatch: basic") { [File.fnmatch("*.rb", "foo.rb"), File.fnmatch("*.rb", "foo.txt"), File.fnmatch("a/*", "a/b")] }
t("fnmatch?: alias") { File.fnmatch?("*.go", "main.go") }
t("ftype: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); [File.ftype(p), File.ftype(d)] } }
t("grpowned?: bool") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); [true, false].include?(File.grpowned?(p)) } }
t("identical?: basic") { with_tmp { |d| a = "#{d}/a"; b = "#{d}/b"; File.write(a, "x"); File.write(b, "x"); [File.identical?(a, a), File.identical?(a, b)] } }
t("join: basic") { [File.join("a", "b", "c"), File.join("a/", "/b"), File.join] }
t("link: hardlink") { with_tmp { |d| a = "#{d}/a"; b = "#{d}/b"; File.write(a, "hi"); File.link(a, b); [File.identical?(a, b), File.read(b)] } }
t("lstat: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "ab"); File.lstat(p).size } }
t("mtime: is Time") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.mtime(p).is_a?(Time) } }
t("owned?: bool") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.owned?(p) } }
t("path: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.basename(File.open(p) { |f| f.path }) } }
t("pipe?: false") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.pipe?(p) } }
t("readable?: true") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.readable?(p) } }
t("readable_real?: true") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.readable_real?(p) } }
t("readlink: basic") { with_tmp { |d| a = "#{d}/a"; l = "#{d}/l"; File.write(a, "x"); File.symlink("a", l); File.readlink(l) } }
t("realdirpath: basic") { with_tmp { |d| File.basename(File.realdirpath("a", d)) } }
t("realpath: basic") { with_tmp { |d| a = "#{d}/a"; l = "#{d}/l"; File.write(a, "x"); File.symlink("a", l); File.basename(File.realpath(l)) } }
t("rename: basic") { with_tmp { |d| a = "#{d}/a"; b = "#{d}/b"; File.write(a, "z"); File.rename(a, b); [File.exist?(a), File.read(b)] } }
t("setgid?: false") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.setgid?(p) } }
t("setuid?: false") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.setuid?(p) } }
t("size: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "abcd"); File.size(p) } }
t("size?: basic") { with_tmp { |d| e = "#{d}/e"; f = "#{d}/f"; File.write(e, ""); File.write(f, "ab"); [File.size?(e), File.size?(f)] } }
t("socket?: false") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.socket?(p) } }
t("split: basic") { [File.split("/a/b/c.rb"), File.split("foo")] }
t("stat: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "123"); File.stat(p).size } }
t("sticky?: false") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.sticky?(p) } }
t("symlink: basic") { with_tmp { |d| a = "#{d}/a"; l = "#{d}/l"; File.write(a, "ok"); File.symlink("a", l); [File.symlink?(l), File.read(l)] } }
t("symlink?: basic") { with_tmp { |d| a = "#{d}/a"; l = "#{d}/l"; File.write(a, "ok"); File.symlink("a", l); [File.symlink?(l), File.symlink?(a)] } }
t("to_path: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.basename(File.open(p) { |f| f.to_path }) } }
t("truncate: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "abcdef"); File.truncate(p, 3); File.read(p) } }
t("umask: get") { File.umask.is_a?(Integer) }
t("unlink: alias") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); [File.unlink(p), File.exist?(p)] } }
t("utime: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); t = Time.utc(2020, 1, 1); File.utime(t, t, p); File.mtime(p).to_i } }
t("world_readable?: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.chmod(0644, p); File.world_readable?(p) } }
t("world_writable?: basic") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.chmod(0644, p); File.world_writable?(p) } }
t("writable?: true") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.writable?(p) } }
t("writable_real?: true") { with_tmp { |d| p = "#{d}/f"; File.write(p, "x"); File.writable_real?(p) } }
t("zero?: basic") { with_tmp { |d| e = "#{d}/e"; f = "#{d}/f"; File.write(e, ""); File.write(f, "x"); [File.zero?(e), File.zero?(f)] } }
