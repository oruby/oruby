# Waits that Thread#kill and #raise end, and that let other threads run;
# a require that failed in another thread; spawn's descriptors.
require "tmpdir"
require "timeout"

def interrupted(how, fn)
  th = Thread.new do
    Thread.current.report_on_exception = false
    fn.call
  rescue ArgumentError => e
    e.message
  end
  sleep 0.1
  how == :kill ? th.kill : th.raise(ArgumentError, "hey")
  from = Process.clock_gettime(Process::CLOCK_MONOTONIC)
  th.join(5) or return :stuck
  took = Process.clock_gettime(Process::CLOCK_MONOTONIC) - from
  [th.value, took < 1]
end

Dir.mktmpdir do |dir|
  path = File.join(dir, "lock")
  held = File.open(path, "w")
  held.flock(File::LOCK_EX)
  t("flock raise") { File.open(path) { |f| interrupted(:raise, -> { f.flock(File::LOCK_EX) }) } }
  t("flock kill") { File.open(path) { |f| interrupted(:kill, -> { f.flock(File::LOCK_EX) }) } }
  t("flock timeout") { File.open(path) { |f| Timeout.timeout(0.05) { f.flock(File::LOCK_EX) } } }
  t("flock handed over") do
    th = Thread.new { File.open(path) { |f| f.flock(File::LOCK_EX) } }
    sleep 0.05
    held.flock(File::LOCK_UN)
    th.join(3)&.value
  end

  file = File.join(dir, "fails_once.rb")
  File.write(file, "$runs = ($runs || 0) + 1; $started = true; sleep 0.2; raise 'first' if $runs == 1")
  t("require after a failed one") do
    a = Thread.new { require file rescue $!.message }
    Thread.pass until $started
    b = Thread.new { require file }
    [a.value, b.value, $runs, require(file)]
  end
  slow = File.join(dir, "slow.rb")
  File.write(slow, "$slow = :begun; sleep 0.2; $slow = :done")
  t("require waits") do
    a = Thread.new { require slow }
    Thread.pass until $slow
    [require(slow), $slow, a.value]
  end
end

t("system raise") { interrupted(:raise, -> { system("sleep 2", out: File::NULL, err: File::NULL) }) }
t("system kill") { interrupted(:kill, -> { system("sleep 2", out: File::NULL, err: File::NULL) }) }
t("wait raise") do
  pid = spawn("sleep 4")
  r = interrupted(:raise, -> { Process.wait(pid) })
  Process.kill(:KILL, pid)
  [r, Process.wait(pid) == pid, $?.termsig]
end

Process.waitall # what the interrupted ones above left
{ "system" => -> { system("sleep 0.5", out: File::NULL) }, "backtick" => -> { `sleep 0.5` },
  "wait" => -> { spawn("sleep 0.5", out: File::NULL); Process.wait }, "waitall" => -> { spawn("sleep 0.5", out: File::NULL); Process.waitall },
  "popen" => -> { IO.popen("sleep 0.5").close } }.each do |name, fn|
  t("a wait after an interrupted #{name}") do
    [interrupted(:raise, fn), Process.wait.positive?, $?.success?, (Process.wait rescue $!.class)]
  end
end
t("timeout of system") { Timeout.timeout(0.1) { system("sleep 0.5", out: File::NULL) } }
t("wait with WNOHANG later") do
  Process.waitall
  pid = spawn("sleep 0.3", out: File::NULL)
  r = [interrupted(:raise, -> { Process.wait(-1, Process::WUNTRACED) }), Process.wait(pid, Process::WNOHANG)]
  sleep 0.5
  r << (Process.wait(pid, Process::WNOHANG) == pid)
end

t("spawn descriptor") do
  r, w = IO.pipe
  Process.wait spawn("echo to 7 >&7", 7 => w)
  Process.wait spawn("echo same >/dev/fd/#{w.fileno}", w => w)
  w.close
  r.read
end
t("close_others") do
  r, w = IO.pipe
  w.close_on_exec = false
  Process.wait spawn("(echo leaked >/dev/fd/#{w.fileno}) 2>/dev/null", close_others: true)
  Process.wait spawn("(echo kept >/dev/fd/#{w.fileno}) 2>/dev/null")
  w.close
  r.read
end
t("thread backtrace") { Thread.new { caller(0).size }.value }
t("fiber backtrace") { Fiber.new { caller(0).size }.resume }
t("errno") { [(File.open("/nonexistent") rescue $!.errno), Errno::EPERM.new.errno, SystemCallError.new("x").errno] }
t("hash of an IO") { r, w = IO.pipe; [{ w => 1 }[w], r.hash == r.hash, r.hash == w.hash, [1].each.hash == [1].each.hash] }
t("Process.kill converts") { o = Object.new; def o.to_int = $$; def o.to_str = "CONT"; [Process.kill(0, o), Process.kill(o, $$), (Process.kill(0, "1") rescue $!.class)] }
