# class: Dir
require "tmpdir"

def with_tmp
  Dir.mktmpdir do |d|
    File.write("#{d}/a.txt", "a")
    File.write("#{d}/b.rb", "b")
    Dir.mkdir("#{d}/sub")
    yield d
  end
end

t("[]: glob") { with_tmp { |d| Dir["#{d}/*.rb"].map { |p| File.basename(p) } } }
t("chdir: block") { with_tmp { |d| orig = Dir.pwd; r = Dir.chdir(d) { File.basename(Dir.pwd) == File.basename(d) }; [r, Dir.pwd == orig] } }
t("children: basic") { with_tmp { |d| Dir.children(d).sort } }
t("close: and read") { with_tmp { |d| dir = Dir.open(d); dir.close; dir.read } }
t("delete: alias") { with_tmp { |d| p = "#{d}/empty"; Dir.mkdir(p); Dir.delete(p); Dir.exist?(p) } }
t("each: basic") { with_tmp { |d| r = []; Dir.open(d) { |dir| dir.each { |e| r << e } }; r.sort } }
t("each_child: basic") { with_tmp { |d| r = []; Dir.open(d) { |dir| dir.each_child { |e| r << e } }; r.sort } }
t("empty?: basic") { with_tmp { |d| e = "#{d}/empty"; Dir.mkdir(e); [Dir.empty?(e), Dir.empty?(d)] } }
t("entries: basic") { with_tmp { |d| Dir.entries(d).sort } }
t("exist?: basic") { with_tmp { |d| [Dir.exist?(d), Dir.exist?("#{d}/nope")] } }
t("foreach: basic") { with_tmp { |d| r = []; Dir.foreach(d) { |e| r << e }; r.sort } }
t("getwd: alias") { Dir.getwd == Dir.pwd }
t("glob: basic") { with_tmp { |d| Dir.glob("#{d}/*").map { |p| File.basename(p) }.sort } }
t("home: is string") { Dir.home.is_a?(String) }
t("inspect: basic") { with_tmp { |d| Dir.open(d) { |dir| dir.inspect.include?("Dir") } } }
t("mkdir: basic") { with_tmp { |d| p = "#{d}/newdir"; Dir.mkdir(p); Dir.exist?(p) } }
t("open: basic") { with_tmp { |d| Dir.open(d) { |dir| File.basename(dir.path) == File.basename(d) } } }
t("path: basic") { with_tmp { |d| Dir.open(d) { |dir| File.basename(dir.path) == File.basename(d) } } }
t("pos: and tell") { with_tmp { |d| Dir.open(d) { |dir| p0 = dir.pos; dir.read; [p0.is_a?(Integer), dir.tell.is_a?(Integer)] } } }
t("pos=: basic") { with_tmp { |d| Dir.open(d) { |dir| p0 = dir.pos; e1 = dir.read; dir.pos = p0; dir.read == e1 } } }
t("pwd: is string") { Dir.pwd.is_a?(String) }
t("read: basic") { with_tmp { |d| Dir.open(d) { |dir| a = []; while (e = dir.read); a << e; end; a.sort } } }
t("rewind: basic") { with_tmp { |d| Dir.open(d) { |dir| e1 = dir.read; dir.rewind; dir.read == e1 } } }
t("rmdir: basic") { with_tmp { |d| p = "#{d}/empty"; Dir.mkdir(p); Dir.rmdir(p); Dir.exist?(p) } }
t("scan: basic") { with_tmp { |d| Dir.scan(d).sort } }
t("seek: basic") { with_tmp { |d| Dir.open(d) { |dir| p0 = dir.tell; e1 = dir.read; dir.seek(p0); dir.read == e1 } } }
t("tell: alias") { with_tmp { |d| Dir.open(d) { |dir| dir.tell == dir.pos } } }
t("to_path: alias") { with_tmp { |d| Dir.open(d) { |dir| dir.to_path == dir.path } } }
t("unlink: alias") { with_tmp { |d| p = "#{d}/empty"; Dir.mkdir(p); Dir.unlink(p); Dir.exist?(p) } }
