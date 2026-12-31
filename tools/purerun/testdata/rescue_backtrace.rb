# a class or module with a === of its own picks what it rescues; what
# set_backtrace leaves of backtrace_locations
class SK < StandardError; def self.===(e) = e.message.start_with?("s"); end
module MK; def self.===(e) = e.message == "m"; end
t("rescue") { %w[s1 m t1].map { |m| begin; raise m; rescue SK; :sk; rescue MK; :mk; rescue; :std; end } }
t("rescue_raise") { k = Class.new(StandardError) { def self.===(e) = raise("inner") }; begin; raise "a"; rescue k; end }
def r = raise("x")
t("bt1") { begin; r; rescue => e; e.set_backtrace(["a:1"]); [e.backtrace, e.backtrace_locations.size > 0, e.backtrace_locations[0].lineno]; end }
t("bt2") { begin; r; rescue => e; e.backtrace_locations; e.set_backtrace(nil); [e.backtrace, e.backtrace_locations.nil?]; end }
t("bt3") { e = RuntimeError.new("y"); l = caller_locations(0); e.set_backtrace(l); e.set_backtrace("z:1"); [e.backtrace, e.backtrace_locations.size == l.size] }
t("bt4") { e = RuntimeError.new("y"); e.set_backtrace(["q:1"]); begin; raise e; rescue => f; [f.backtrace, f.backtrace_locations]; end }
t("bt5") { begin; r; rescue => e; l = caller_locations(0); e.set_backtrace(l); e.set_backtrace(["k"]); e.backtrace_locations.map(&:lineno) == l.map(&:lineno); end }
t("bt6") { begin; r; rescue => e; (e.set_backtrace(3) rescue 0); [e.backtrace.size == e.backtrace_locations.size]; end }
# raised again after set_backtrace(nil): the new raise's
def again(e) = raise(e)
t("raised again") { e = (r rescue $!); e.set_backtrace(nil); f = (again(e) rescue $!); [f.equal?(e), f.backtrace.size == f.backtrace_locations.size, f.backtrace_locations[0].lineno == f.backtrace[0][/:(\d+)/, 1].to_i] }
# Ractor.make_shareable sends #freeze before it walks an object
class Memo
  def initialize = @a = [+"x"]
  def keys = @keys ||= [+"k"]
  def freeze = (keys; super)
end
class NotFrozen; def freeze = self; end
t("make_shareable") { n = Ractor.make_shareable(Memo.new); [n.frozen?, n.keys, n.keys[0].frozen?, Ractor.shareable?(n)] }
t("make_shareable refused") { Ractor.make_shareable(NotFrozen.new) }
