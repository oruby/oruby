# How programs end by a signal, with a trap("EXIT"), and with a signal ignored
RB = ENV.fetch("RB")
CASES = []
def r(*args) = CASES << args
def run(name, code, sig = nil)
  rd, wr = IO.pipe
  pid = spawn(RB, "-W0", "-e", code, out: wr, err: wr); wr.close
  if sig then rd.readpartial(3); Process.kill(sig, pid) end
  dl = Thread.new { sleep 6; Process.kill(:KILL, pid) rescue 0 }
  out = rd.read; _, st = Process.wait2(pid); dl.kill
  "#{name}: #{st.signaled? ? "SIG#{Signal.signame(st.termsig)}" : "exit #{st.exitstatus}"} #{out.lines.reject { |x| x =~ /-e:1/ }.first(3).inspect}"
end
W = '$stdout.sync = true; puts "up"; '
%w[INT TERM HUP QUIT ALRM USR1 USR2].each do |s|
  r("raise #{s}", "at_exit { puts :ae }; raise SignalException, '#{s}'")
  r("self #{s}", "at_exit { puts :ae }; Process.kill('#{s}', $$); puts :no")
  r("sleep #{s}", "$stdout.sync = true; begin; puts :up; sleep; ensure; puts :ens; end", s)
  r("sysdef #{s}", W + "trap('#{s}', 'SYSTEM_DEFAULT'); at_exit { puts :ae }; puts :r; sleep 0.05; Process.kill('#{s}', $$); sleep 1; puts :alive")
end
%w[XCPU PROF TRAP SYS XFSZ PIPE CHLD WINCH URG CONT ABRT TTIN].each do |s|
  r("untrapped #{s}", W + "Process.kill('#{s}', $$); sleep 0.3; puts :alive") unless %w[PROF ABRT].include?(s) # Go's here: the profiler's, a crash report
  r("sysdef #{s}", "trap('#{s}', 'SYSTEM_DEFAULT'); Process.kill('#{s}', $$); sleep 0.3; puts :alive") unless s == "TTIN"
  r("default #{s}", "trap('#{s}', 'DEFAULT'); Process.kill('#{s}', $$); sleep 0.3; puts :alive") unless s == "TTIN"
  r("trapped #{s}", "trap('#{s}') { puts :got }; Process.kill('#{s}', $$); sleep 0.05; puts :alive") unless s == "URG" # Go sends it to itself
end
r("raise CHLD", "raise SignalException.new(Signal.list['CHLD'])")
r("raise WINCH", "raise SignalException, 'WINCH'")
r("raise KILL", "raise SignalException, 'KILL'")
r("raise 0", "raise SignalException.new(0)")
r("exit trap", "trap('EXIT') { puts :t }; at_exit { puts :ae }; puts 1")
r("exit trap arg", "trap('EXIT') { |*a| p a }; exit 4")
r("exit trap exits", "trap('EXIT') { exit 9 }; at_exit { puts :ae }; exit 4")
r("exit trap on sig", "trap('EXIT') { puts :t }; Process.kill('TERM', $$)")
r("exit trap in exit", "trap('EXIT') { trap('EXIT') { puts :two }; puts :one }")
r("exit trap exit!", "trap('EXIT') { puts :t }; exit! 3")
r("cmd EXIT", "trap('TERM', 'EXIT'); at_exit { puts :ae }; Process.kill('TERM', $$); puts :no")
r("exit in handler", "trap('TERM') { exit 7 }; at_exit { puts :ae }; Process.kill('TERM', $$); puts :no")
r("raise in handler", "trap('TERM') { raise 'hh' }; Process.kill('TERM', $$); puts :no")
r("sleep in thread", "$stdout.sync = true; Thread.new { sleep }; trap('TERM') { puts :h; exit }; puts :up; sleep", "TERM")
r("thread join", "$stdout.sync = true; t = Thread.new { sleep }; trap('TERM') { puts :h; exit 5 }; puts :up; t.join", "TERM")
r("gets", W + "begin; r, w = IO.pipe; r.gets; rescue SignalException => e; p e.message; end", "TERM")
r("cpu loop", W + "i = 0; i += 1 while true", "TERM")
r("recursion", W + "def f(n) = n < 2 ? n : f(n-1) + f(n-2); f(60)", "TERM")
%w[INT TERM HUP QUIT USR1].each do |s|
  r("unignored #{s}", "trap('#{s}', 'IGNORE'); trap('#{s}', 'SYSTEM_DEFAULT'); system('sh', '-c', 'kill -#{s} $$; echo alive'); $stdout.flush; Process.kill('#{s}', $$); sleep 0.3; puts :alive")
  r("default again #{s}", "trap('#{s}', 'IGNORE'); trap('#{s}', 'DEFAULT'); at_exit { puts :ae }; Process.kill('#{s}', $$); puts :alive")
end
r("ignored inherit", "trap('TERM','IGNORE'); system('sh', '-c', 'kill -TERM $$; echo alive')")
r("pipe default inherit", "trap('PIPE', 'DEFAULT'); system('sh', '-c', 'kill -PIPE $$; echo alive'); p $?.termsig")
r("pipe ignored inherit", "trap('PIPE', 'IGNORE'); system('sh', '-c', 'kill -PIPE $$; echo alive'); p $?.termsig")
r("trapped inherit", "trap('TERM') { }; system('sh', '-c', 'kill -TERM $$; echo alive'); p $?.termsig")
r("pipe sysdef write", "p trap('PIPE', 'SYSTEM_DEFAULT'); r, w = IO.pipe; r.close; loop { w.write('a' * 1024) }")
r("pipe write", "r, w = IO.pipe; r.close; begin; w.write('a'); w.flush; rescue SystemCallError => e; p e.class; end")
CASES.each_slice(6) { |c| puts c.map { |a| Thread.new { run(*a) } }.map(&:value) }
%w[HUP INT].each { |s| puts "ignored #{s}: " + `sh -c "trap '' #{s}; #{RB} -W0 -e 'Process.kill(:#{s}, \\$\\$); p trap(:#{s}, nil)'"`.inspect }
