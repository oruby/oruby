def t(name); r = begin; yield; rescue Exception => e; [e.class, e.message, (Signal.signame(e.signo) rescue nil)]; end; puts "#{name}: #{r.inspect}"; end
me = Process.pid
log = []
trap("USR1") { |n| log << Signal.signame(n) }
t("self kill") { Process.kill("USR1", me); log.dup }
t("default USR2") { Process.kill("USR2", me); 1 }
t("default TERM") { Process.kill(:TERM, me); 1 }
t("default INT") { Process.kill("INT", me); 1 }
t("handler raises") { trap("HUP") { raise "in handler" }; Process.kill("HUP", me); 1 }
t("EXIT cmd") { trap("HUP", "EXIT"); Process.kill("HUP", me); 1 }
t("String cmd") { $z = 0; trap("HUP", "$z = 5"); Process.kill("HUP", me); $z }
t("ignore") { trap("HUP", "IGNORE"); Process.kill("HUP", me); :alive }
t("nil") { trap("HUP", nil); Process.kill("HUP", me); :alive }
t("restore") { trap("HUP", "DEFAULT"); Process.kill("HUP", me); 1 }
t("callable") { o = Object.new; def o.call(n) = $c = Signal.signame(n); trap("USR1", o); Process.kill("USR1", me); $c }
t("prev callable") { trap("USR1", "DEFAULT").class }
t("busy loop") { hit = false; trap("USR1") { hit = true }; pid = spawn("kill -USR1 #{me}"); n = 0; n += 1 until hit; Process.wait(pid); hit }
t("busy while") { hit = false; trap("USR1") { hit = true }; pid = spawn("kill -USR1 #{me}"); while !hit; end; Process.wait(pid); hit }
t("sleep resumes") { trap("USR1") { log << :s }; log.clear; pid = spawn("sleep 0.1; kill -USR1 #{me}"); a = Time.now; sleep 0.4; e = Time.now - a; Process.wait(pid); [log, e >= 0.39, e < 0.8] }
t("sleep raises") { pid = spawn("sleep 0.1; kill -TERM #{me}"); begin; sleep 5; ensure Process.wait(pid); end }
t("sleep forever") { trap("USR1") { raise IOError, "wake" }; pid = spawn("sleep 0.1; kill -USR1 #{me}"); begin; sleep; ensure Process.wait(pid); end }
t("thread") { trap("USR1") { log << (Thread.current == Thread.main) }; log.clear; th = Thread.new { x = 0; x += 1 until log.any?; :done }; pid = spawn("sleep 0.1; kill -USR1 #{me}"); v = th.value; Process.wait(pid); [v, log] }
t("from thread") { log.clear; Thread.new { Process.kill("USR1", me) }.join; sleep 0.05; log }
t("queue") { q = Queue.new; trap("USR1") { q << :item }; pid = spawn("sleep 0.1; kill -USR1 #{me}"); th = Thread.new { sleep 1 }; v = q.pop; Process.wait(pid); th.kill; v }
t("read") { r, w = IO.pipe; trap("USR1") { w << "x\n" }; pid = spawn("sleep 0.1; kill -USR1 #{me}"); v = r.gets; Process.wait(pid); v }
t("select") { r, w = IO.pipe; trap("USR1") { w << "x\n" }; pid = spawn("sleep 0.1; kill -USR1 #{me}"); v = IO.select([r], nil, nil, 3); Process.wait(pid); v && v[0][0].gets }
t("wait forwards") { c = spawn("sleep 5"); trap("USR1") { Process.kill("TERM", c) }; pid = spawn("sleep 0.1; kill -USR1 #{me}"); _, st = Process.wait2(c); Process.wait(pid); [st.signaled?, st.termsig] }
t("wait raises") { c = spawn("sleep 0.3"); trap("USR1") { raise IOError, "w" }; pid = spawn("sleep 0.1; kill -USR1 #{me}"); r = (Process.wait(c) rescue $!.class); Process.wait(pid); [r, Process.wait(c) == c] }
t("ensure") { a = []; trap("USR1") { raise "x" }; begin; begin; Process.kill("USR1", me); ensure a << 1; end; rescue => e; a << e.message; end; a }
t("nested") { a = []; trap("USR2") { a << 2 }; trap("USR1") { Process.kill("USR2", me); a << 1 }; Process.kill("USR1", me); sleep 0.01; a }
t("new") { [SignalException.new("INT").signo, SignalException.new("SIGTERM").message, SignalException.new(15).message, SignalException.new(15, "m").message, SignalException.new(:HUP).signm, Interrupt.new.message, Interrupt.new("z").message, Interrupt.new.signo] }
t("new bad") { SignalException.new("NOPE") }
t("new none") { SignalException.new }
t("new bad no") { SignalException.new(4000) }
t("new 2") { SignalException.new("INT", "x") }
t("reserved") { trap("SEGV") {} }
t("no block") { trap("USR1") }
t("bad no") { trap(4000) {} }
t("reports") { [trap("USR1", "SYSTEM_DEFAULT").class, trap("USR1", "DEFAULT"), trap("USR1", "EXIT"), trap("USR1", ""), trap("USR1", nil), trap("USR1", "foo"), trap("USR1", "DEFAULT"), trap("CHLD") {}, trap("PIPE") {}, trap("WINCH") {}, trap("EXIT") {}.class, trap(0, nil).class] }
t("system") { trap("USR1") { log << :sys }; log.clear; [system("kill -USR1 #{me}; sleep 0.2"), log] }
t("system raises") { trap("USR1") { raise IOError, "sys" }; system("kill -USR1 #{me}; sleep 0.3") }
t("backtick raises") { `kill -USR1 #{me}; sleep 0.3` }
t("many") { n = 0; trap("USR1") { n += 1; "x" * 1000; [1, 2, 3].map { |x| x.to_s * 20 } }; pid = spawn("for i in 1 2 3 4 5 6 7 8; do kill -USR1 #{me}; sleep 0.02; done"); a = (1..40).map { |i| i }; s = 0; until Process.wait(pid, Process::WNOHANG); s = a.inject(0) { |m, x| m + x }; b = a.map { |x| "v#{x}" }; raise "bad" unless s == 820 && b[39] == "v40"; end; n > 3 }
t("mutex") { m = Mutex.new; trap("USR1") { log << m.locked? }; log.clear; m.synchronize { Process.kill("USR1", me) }; log }
t("in fiber") { trap("USR1") { log << :f }; log.clear; Fiber.new { Process.kill("USR1", me); log.dup }.resume }
t("timeout") { require "timeout"; trap("USR1") { log << :t }; log.clear; pid = spawn("sleep 0.05; kill -USR1 #{me}"); r = (Timeout.timeout(0.3) { sleep } rescue $!.class); Process.wait(pid); [r, log] }
t("wait timeout") { c = spawn("sleep 0.6"); r = (Timeout.timeout(0.1) { Process.wait(c) } rescue $!.class); [r, Process.wait(c) == c, $?.success?] }
t("catch throw") { trap("USR1") { throw :out, 7 }; catch(:out) { Process.kill("USR1", me); 1 } }
