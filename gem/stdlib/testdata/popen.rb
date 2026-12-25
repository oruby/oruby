# IO.popen, and the redirections system and spawn share with it
def t(l); r = yield; puts "#{l}: #{r.inspect}"; rescue Exception => e; puts "#{l}: #{e.class}: #{e.message}"; end
t("string") { io = IO.popen("echo hi"); r = io.read; io.close; [r, $?.exitstatus, $?.class, $?.pid.is_a?(Integer)] }
t("shell") { IO.popen("echo a; echo b >&2 2>/dev/null; exit 3") { |f| f.readlines } + [$?.exitstatus] }
t("array") { IO.popen(["echo", "a  b", "$HOME"]) { |f| f.gets } }
t("argv0") { IO.popen([["/bin/sh", "myname"], "-c", "echo $0"], &:read) }
t("array one") { IO.popen(["echo hi"], &:read) }
t("env") { IO.popen({ "PX" => "1" }, "echo $PX", &:read) }
t("env array") { IO.popen([{ "PX" => "2" }, "sh", "-c", "echo $PX"], &:read) }
t("env both") { IO.popen({ "PA" => "1", "PX" => "1" }, [{ "PX" => "2" }, "sh", "-c", "echo $PA$PX"], &:read) }
t("env unset") { ENV["PZ"] = "z"; IO.popen({ "PZ" => nil }, "echo [$PZ]", &:read) }
t("chdir") { IO.popen("pwd", chdir: "/usr") { |f| f.read } }
t("chdir array") { IO.popen(["pwd", chdir: "/usr"], &:read) }
t("chdir missing") { IO.popen("pwd", chdir: "/nonexistent-popen") }
t("missing") { IO.popen("nonexistent-popen-x") }
t("missing args") { IO.popen(["nonexistent-popen-x", "a"]) }
t("missing status") { (IO.popen("nonexistent-popen-x") rescue 0); $?.exitstatus }
t("missing shell") { IO.popen("nonexistent-popen-x 2>/dev/null; true", &:read) }
t("w") { r = IO.popen("cat > /dev/null; exit 2", "w") { |f| f.puts "x"; f.write("y", "z") }; [r, $?.exitstatus] }
t("w out") { IO.popen(["sh", "-c", "exit $(cat)"], "w") { |f| f.print 7 }; $?.exitstatus }
t("w read") { IO.popen("cat >/dev/null", "w") { |f| f.read } }
t("r write") { IO.popen("echo", "r") { |f| f.write "x" } }
t("r+") { IO.popen("cat", "r+") { |f| f.puts "a"; f.close_write; f.read } }
t("r+ talk") { IO.popen(["cat"], "r+") { |f| f.puts "a"; x = f.gets; f.puts "b"; [x, f.gets] } }
t("r+ close_read") { IO.popen("cat >/dev/null", "r+") { |f| f.close_read; f.write "x"; (f.read rescue $!.class) } }
t("r+ both") { f = IO.popen("cat", "r+"); f.close_write; a = f.closed?; f.close_read; [a, f.closed?, $?.exitstatus] }
t("r+ write closed") { IO.popen("cat", "r+") { |f| f.close_write; f.write "x" } }
t("w+") { IO.popen("cat", "w+") { |f| f << "q"; f.close_write; f.read } }
t("close_write r") { IO.popen("echo") { |f| f.close_write } }
t("close_read r") { f = IO.popen("exit 4"); f.close_read; [f.closed?, $?.exitstatus] }
t("close_write w") { f = IO.popen("exit 3", "w"); [f.close_write, f.closed?, $?.exitstatus] }
t("pos") { IO.popen("echo") { |f| f.pos } }
t("inspect") { IO.popen("echo") { |f| x = f.inspect; f.close; [x.sub(/\d+/, "N"), f.inspect] } }
t("rb") { IO.popen(["printf", "é"], "rb") { |f| x = f.read; [x.encoding, x.bytesize, f.external_encoding] } }
t("mode kw") { IO.popen(["printf", "é"], mode: "rb") { |f| f.read.encoding } }
t("enc") { IO.popen(["printf", "\xe9"], "r:iso-8859-1") { |f| x = f.read; [x.encoding, x.valid_encoding?, f.external_encoding] } }
t("enc kw") { IO.popen(["printf", "a"], external_encoding: "euc-jp") { |f| f.read.encoding } }
t("enc default") { IO.popen(["printf", "é"]) { |f| [f.read, f.external_encoding] } }
t("int mode") { IO.popen("cat", File::RDWR) { |f| f << "q"; f.close_write; f.read } }
t("int mode w") { IO.popen("cat >/dev/null; exit 5", File::WRONLY) { |f| f << "q" }; $?.exitstatus }
t("err child out") { IO.popen(["sh", "-c", "echo o; echo e >&2", err: [:child, :out]], &:read) }
t("err child out kw") { IO.popen("echo o; echo e >&2", err: %i[child out]) { |f| f.read } }
t("err null") { IO.popen("echo o; echo e >&2", err: File::NULL, &:read) }
t("err path mode") { IO.popen("echo o; echo e >&2", err: ["/dev/null", "w"], &:read) }
t("err close") { IO.popen("echo o; echo e 2>/dev/null >&2", err: :close, &:read) }
t("in null") { IO.popen("cat; echo done", in: File::NULL, &:read) }
t("in io") { r, w = IO.pipe; w << "piped"; w.close; IO.popen("cat", in: r, &:read) }
t("fd keys") { IO.popen("echo o; echo e >&2", 2 => %i[child out], &:read) }
t("unsetenv") { IO.popen(["/usr/bin/env", unsetenv_others: true], &:read) }
t("unsetenv env") { IO.popen([{ "A" => "b" }, "/usr/bin/env", unsetenv_others: true], &:read) }
t("bad opt") { IO.popen("echo", foo: 1, &:read) }
t("bad mode") { IO.popen("echo", "q") }
t("no args") { IO.popen }
t("many") { IO.popen("a", "b", "c", "d") }
t("nil") { IO.popen(nil) }
t("empty array") { IO.popen([]) }
t("empty") { IO.popen("") }
t("nul") { IO.popen("a\0b") }
t("int") { IO.popen(3) }
t("pid") { f = IO.popen("sleep 0"); x = f.pid.is_a?(Integer); w = Process.wait(f.pid) == f.pid; s = $?.pid == f.pid; f.close; [x, w, s, $?] }
t("pid closed") { f = IO.popen("echo"); f.close; f.pid }
t("pid status") { f = IO.popen("exit 9"); pid = f.pid; f.close; [$?.pid == pid, $?.exitstatus] }
t("pid none") { r, w = IO.pipe; r.pid }
t("closed twice") { f = IO.popen("exit 1"); [f.close, f.close, f.closed?] }
t("block value") { IO.popen("echo x") { |f| f.close; 42 } }
t("block raise") { IO.popen("exit 6") { |f| $f = f; raise "boom" } }
t("after raise") { [$f.closed?, $?.exitstatus] }
t("block break") { [IO.popen("exit 7") { |f| $f = f; break :brk }, $f.closed?, $?.exitstatus] }
t("throw") { [catch(:x) { IO.popen("exit 8") { |f| $f = f; throw :x, 1 } }, $f.closed?, $?.exitstatus] }
class SubIO < IO; end
t("subclass") { SubIO.popen("echo") { |f| f.class } }
t("each_line") { IO.popen("printf 'a\\nb\\nc'") { |f| f.each_line.map(&:chomp) } }
t("getc") { IO.popen("printf 'éa'") { |f| [f.getc, f.getc, f.getc, f.eof?] } }
t("readpartial") { IO.popen("printf abc") { |f| [f.readpartial(2), f.readpartial(10), (f.readpartial(1) rescue $!.class)] } }
t("sync") { [IO.popen("cat >/dev/null", "w") { |f| f.sync }, IO.popen("echo") { |f| f.sync }] }
t("fileno") { IO.popen("echo") { |f| [f.fileno > 2, f.tty?, f.stat.pipe?, f.to_io.equal?(f)] } }
t("select") { IO.popen("echo x") { |f| IO.select([f], nil, nil, 10)[0] == [f] } }
t("nonblock") { IO.popen("sleep 5", "r") { |f| x = f.read_nonblock(1, exception: false); Process.kill(:KILL, f.pid); x } }
t("signaled") { [$?.signaled?, $?.termsig] }
t("big") { IO.popen("cat", "r+") { |f| w = Thread.new { f.write("x" * 1_000_000); f.close_write }; n = f.read.size; w.join; n } }
t("thread") { a = []; x = Thread.new { IO.popen("sleep 0.3; echo t", &:read) }; 5.times { |i| a << i; sleep 0.01 }; [a.size, x.value] }
t("epipe") { IO.popen("exit 0", "w") { |f| sleep 0.2; f.write "x" * 100_000 } }
t("binmode") { IO.popen("printf é") { |f| f.binmode; f.read.encoding } }
t("copy_stream") { require "stringio"; s = StringIO.new; IO.popen("echo cs") { |f| IO.copy_stream(f, s) }; s.string }
t("seek") { IO.popen("echo") { |f| f.seek(0) } }
t("system err out") { r, w = IO.pipe; system("echo o; echo e >&2", out: w, err: [:child, :out]); w.close; r.read }
t("system 2=>1") { r, w = IO.pipe; system("echo o; echo e >&2", out: w, 2 => %i[child out]); w.close; r.read }
t("system both") { r, w = IO.pipe; system("echo o; echo e >&2", %i[out err] => w); w.close; r.read }
t("system fd") { r, w = IO.pipe; system("echo o", out: w.fileno); w.close; r.read }
t("spawn append") { f = "/tmp/popen-append-#{$$}"; 2.times { Process.wait spawn("echo l", out: [f, "a"]) }; x = File.read(f); File.delete(f); x }
t("system bad") { system("echo", out: 1.5) }
