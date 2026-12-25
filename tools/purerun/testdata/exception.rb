# class: Exception
def make_exc_with_cause
  begin
    raise ArgumentError, "inner"
  rescue => e
    raise RuntimeError, "outer"
  end
rescue => outer
  outer
end

E1 = RuntimeError.new("boom")
E2 = RuntimeError.new("boom")
E3 = ArgumentError.new("boom")
EC = make_exc_with_cause

t("==: equal") { [E1 == E2, E1 == E3, E1 == "boom"] }
t("backtrace: nil and set") { [E1.backtrace, EC.backtrace.is_a?(Array)] }
t("backtrace_locations: array") { EC.backtrace_locations.is_a?(Array) }
t("cause: nested") { [E1.cause, EC.cause.class, EC.cause.message] }
t("detailed_message: basic") { [E1.detailed_message(highlight: false), RuntimeError.new.detailed_message(highlight: false)] }
t("exception: self and new msg") { [E1.exception.equal?(E1), E1.exception("other").message, Exception.exception("x").message] }
t("full_message: basic") { E1.full_message(highlight: false).include?("boom") }
t("inspect: basic") { E1.inspect }
t("message: basic") { [E1.message, RuntimeError.new.message] }
t("respond_to?: basic") { [E1.respond_to?(:message), E1.respond_to?(:nope)] }
t("set_backtrace: basic") { e = RuntimeError.new("x"); e.set_backtrace(["a.rb:1"]); e.backtrace }
t("to_s: basic") { [E1.to_s, RuntimeError.new.to_s] }
t("to_tty?: missing check") { Exception.respond_to?(:to_tty?) }
