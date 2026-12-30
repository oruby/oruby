# Signal, SignalException and Process.kill: conversions, errors, what trap reports
def t(name); r = begin; yield; rescue Exception => e; [e.class, e.message]; end; puts "#{name}: #{r.inspect}"; end
class I; def initialize(v) = @v = v; def to_int = @v; end
class S; def initialize(v) = @v = v; def to_str = @v; end
t("signame to_int") { Signal.signame(I.new(15)) }
t("signame float") { Signal.signame(15.9) }
t("signame nil") { Signal.signame(nil) }
t("signame str") { Signal.signame("x") }
t("signame obj") { Signal.signame(Object.new) }
t("signame bad to_int") { Signal.signame(I.new("x")) }
t("signame -1") { Signal.signame(-1) }
t("signame 0") { Signal.signame(0) }
t("signame big") { Signal.signame(2**70) }
t("signame args") { Signal.signame }
t("list new") { Signal.list.equal?(Signal.list) }
t("trap to_str") { trap(S.new("USR1"), "DEFAULT") }
t("trap to_str bad") { trap(S.new(3), "DEFAULT") }
t("trap to_int") { trap(I.new(15), "DEFAULT") }
t("trap float") { trap(15.0, "DEFAULT") }
t("trap nil") { trap(nil, "DEFAULT") }
t("trap obj") { trap(Object.new, "DEFAULT") }
t("trap neg") { trap(-1, "DEFAULT") }
t("trap -INT") { trap("-INT", "DEFAULT") }
t("trap -SIGINT") { trap("-SIGINT", "DEFAULT") }
t("trap lower") { trap("int", "DEFAULT") }
t("trap empty") { trap("", "DEFAULT") }
t("trap SIG") { trap("SIG", "DEFAULT") }
t("trap SIGSIGINT") { trap("SIGSIGINT", "DEFAULT") }
t("trap nul") { trap("INT\0", "DEFAULT") }
t("trap nsig") { trap(Signal.list.values.max + 1000, "DEFAULT") }
t("trap 3 args") { trap("INT", 1, 2) }
t("trap 0 args") { trap }
%w[SEGV BUS ILL FPE VTALRM KILL STOP].each { |s| t("reserved #{s}") { trap(s, "DEFAULT") } }
t("trap SIGEXIT") { [trap("SIGEXIT", nil), trap(:EXIT) { }.class, trap("EXIT", "x = 1").class, trap("EXIT", "EXIT"), trap("EXIT", "DEFAULT"), trap("EXIT", "IGNORE"), trap("EXIT", nil)] }
t("cmd to_str") { [trap("USR1", S.new("IGNORE")), trap("USR1", S.new("foo")), trap("USR1", "DEFAULT")] }
t("cmd sym") { [trap("USR1", :IGNORE), trap("USR1", :EXIT), trap("USR1", :foo), trap("USR1", :DEFAULT)] }
t("cmd str frozen") { s = +"foo"; trap("USR1", s); s << "x"; r = trap("USR1", "DEFAULT"); [r, r.frozen?, r.equal?(s)] }
t("cmd integer") { trap("USR1", 5); begin; Process.kill("USR1", $$); ensure trap("USR1", "DEFAULT") end }
t("cmd nil+block") { [trap("USR1", nil) { }, trap("USR1", "DEFAULT")] }
t("cmd method") { trap("USR1", method(:puts)); trap("USR1", "DEFAULT").class }
t("lambda arity0") { trap("USR1", lambda { }); begin; Process.kill("USR1", $$); ensure trap("USR1", "DEFAULT") end }
t("lambda arity1") { x = nil; trap("USR1", ->(n) { x = n }); Process.kill("USR1", $$); trap("USR1", "DEFAULT"); x == Signal.list["USR1"] }
t("string cmd error") { trap("USR1", "raise 'zz'"); begin; Process.kill("USR1", $$); ensure trap("USR1", "DEFAULT") end }
t("string cmd syntax") { trap("USR1", "1 +"); begin; Process.kill("USR1", $$); rescue SyntaxError; :syn; ensure trap("USR1", "DEFAULT") end }
%w[HUP INT QUIT TRAP ABRT SYS PIPE ALRM TERM URG TSTP CONT CHLD CLD TTIN TTOU IO XCPU XFSZ PROF WINCH USR1 USR2].each { |s| t("initial #{s}") { r = [trap(s, "DEFAULT"), trap(s, "SYSTEM_DEFAULT"), trap(s, "DEFAULT"), trap(s, nil), trap(s, "DEFAULT"), trap(s) { }, trap(s, "DEFAULT").class]; r } }
t("exc") { [SignalException.ancestors.take(3), Interrupt.superclass, SignalException.instance_methods(false).sort, SignalException.instance_method(:initialize).arity, Interrupt.instance_method(:initialize).arity] }
t("exc to_int") { e = SignalException.new(I.new(15)); [e.signo, e.message] }
t("exc float") { e = SignalException.new(15.5); [e.signo, e.message] }
t("exc to_str") { e = SignalException.new(S.new("TERM")); [e.signo, e.message] }
t("exc nil") { SignalException.new(nil) }
t("exc obj") { SignalException.new(Object.new) }
t("exc neg") { SignalException.new(-1) }
t("exc 0") { e = SignalException.new(0); [e.signo, e.message] }
t("exc EXIT") { SignalException.new("EXIT") }
t("exc -INT") { SignalException.new("-INT") }
t("exc noname") { e = SignalException.new(Signal.list["EXIT"] + 100) }
t("exc msg nil") { e = SignalException.new(15, nil); [e.signo, e.message] }
t("exc msg int") { e = SignalException.new(15, 7); [e.signo, e.message, e.signm] }
t("exc 3") { SignalException.new(15, 7, 8) }
t("exc raise") { raise SignalException, "INT" }
t("exc raise int") { begin; raise SignalException, 15; rescue SignalException => e; [e.signo, e.message, e.inspect] end }
t("int nil") { e = Interrupt.new(nil); [e.signo, e.message] }
t("int 2") { Interrupt.new(1, 2) }
class MyI < Interrupt; def initialize = super("mine"); end
t("subclass") { [MyI.new.signo, MyI.new.message] }
%w[INT TERM].each { |s| t("default msg #{s}") { begin; Process.kill(s, $$); rescue SignalException => e; [e.class, e.message, e.signo, e.signm, e.backtrace_locations.class] end } }
t("kill 0") { Process.kill(0, $$) }
t("kill EXIT") { Process.kill("EXIT", $$) }
t("kill -bad") { Process.kill("-NOPE", $$) }
t("kill bad") { Process.kill("NOPE", $$) }
t("kill none") { Process.kill("INT") }
t("kill obj") { Process.kill(Object.new, $$) }
t("kill to_str") { trap("USR1") { $k = 1 }; [Process.kill(S.new("USR1"), $$), $k] }
t("kill two") { $k = 0; trap("USR1") { $k += 1 }; [Process.kill("USR1", $$, $$), $k] }
t("kill esrch") { Process.kill("TERM", 99999999) }
t("retrap in handler") { a = []; trap("USR1") { a << 1; trap("USR1") { a << 2 } }; 2.times { Process.kill("USR1", $$) }; a }
t("thread in handler") { a = []; trap("USR1") { a << Thread.new { 3 }.value }; Process.kill("USR1", $$); a }
t("mutex in handler") { m = Mutex.new; trap("USR1") { m.lock }; Process.kill("USR1", $$) }
t("synchronize in handler") { m = Mutex.new; trap("USR1") { m.synchronize { } }; Process.kill("USR1", $$) }
t("monitor in handler") { require "monitor"; m = Monitor.new; trap("USR1") { m.synchronize { $k = :mon } }; Process.kill("USR1", $$); $k }
t("$! in handler") { trap("USR1") { $k = $! }; begin; raise "a"; rescue; Process.kill("USR1", $$); [$k, $!] end }
t("$? kept") { `true`; trap("USR1") { `false` }; Process.kill("USR1", $$); $?.exitstatus }
t("return in handler") { trap("USR1") { next 5 }; Process.kill("USR1", $$) }
t("break in handler") { trap("USR1") { break 5 }; Process.kill("USR1", $$) }
t("exit in handler") { trap("USR1") { exit 3 }; begin; Process.kill("USR1", $$); rescue SystemExit => e; e.status end }
t("handler in fiber") { trap("USR1") { $k = Fiber.current.class }; Process.kill("USR1", $$); $k }
t("handle_interrupt") { trap("USR1", "DEFAULT"); a = []; begin; Thread.handle_interrupt(SignalException => :never) { Process.kill("USR1", $$); a << :in }; rescue SignalException => e; a << e.message end; a }

t("list order") { [Signal.list.keys.first(5), Signal.list.keys.map(&:object_id) == Signal.list.keys.map(&:object_id)] }
t("trapped again") { %w[PIPE USR1].map { |s| %w[IGNORE DEFAULT SYSTEM_DEFAULT].map { |c| trap(s, c); $k = nil; trap(s) { |n| $k = n }; Process.kill(s, $$); trap(s, "DEFAULT"); $k == Signal.list[s] } } }
t("lost") { %w[PIPE PROF].map { |s| $k = nil; trap(s) { |n| $k = n }; Process.kill(s, $$); trap(s, "DEFAULT"); $k == Signal.list[s] } }
module Later; end
class UsesLater; include Later; end
Later.const_set(:X, 1)
t("constant set after include") { UsesLater::X }
t("group") { [Thread.new { sleep 0.01 }.group == ThreadGroup::Default, ThreadGroup.new.add(Thread.current).list.size] }
t("null") { [IO::NULL, File::ALT_SEPARATOR, IO.include?(File::Constants)] }
