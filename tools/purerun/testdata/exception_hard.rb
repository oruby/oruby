# Hard cases for Exception (no # class: header)

class CustomErr < StandardError; end
class SubCustomErr < CustomErr; end
class MsgOverrideErr < RuntimeError
  def to_s; "custom:#{super}"; end
end
class AlwaysMatch
  def self.===(other); other.is_a?(RuntimeError) && other.message.start_with?("hit"); end
end

# --- Constructors & exception() ---
t("new: no arg uses class name as message") { e = RuntimeError.new; [e.message, e.to_s] }
t("new: string arg sets message") { RuntimeError.new("boom").message }
t("new: nil arg uses class name as message") { e = RuntimeError.new(nil); [e.message, e.to_s] }
t("exception: no arg returns self") { e = RuntimeError.new("x"); e.exception.equal?(e) }
t("exception: same object arg returns self") { e = RuntimeError.new("x"); e.exception(e).equal?(e) }
t("exception: new message returns copy with new message") {
  e = RuntimeError.new("old")
  e2 = e.exception("new")
  [!e2.equal?(e), e.message, e2.message]
}
t("exception: preserves class on subclass") { CustomErr.new("a").exception("b").class }
t("exception: frozen receiver with new message") {
  e = RuntimeError.new("old").freeze
  e2 = e.exception("new")
  [e2.message, e2.frozen?]
}
t("exception: frozen receiver with no arg returns self") {
  e = RuntimeError.new("old").freeze
  e.exception.equal?(e)
}
t("exception: class method with message") { RuntimeError.exception("hi").message }

# --- Equality (==) ---
t("==: same class and message and nil backtrace") {
  RuntimeError.new("a") == RuntimeError.new("a")
}
t("==: different message") { RuntimeError.new("a") == RuntimeError.new("b") }
t("==: different class same message") { RuntimeError.new("a") == ArgumentError.new("a") }
t("==: subclass not equal to superclass") { CustomErr.new("a") == StandardError.new("a") }
t("==: different backtrace not equal") {
  e1 = RuntimeError.new("a"); e1.set_backtrace(["f1:1"])
  e2 = RuntimeError.new("a"); e2.set_backtrace(["f2:2"])
  e1 == e2
}
t("==: same backtrace equal") {
  e1 = RuntimeError.new("a"); e1.set_backtrace(["f1:1"])
  e2 = RuntimeError.new("a"); e2.set_backtrace(["f1:1"])
  e1 == e2
}
t("==: non-exception returns false") { RuntimeError.new("a") == "a" }

# --- cause ---
t("cause: default is nil") { RuntimeError.new("x").cause }
t("cause: nested raise inside rescue sets cause") {
  begin
    begin
      raise "inner"
    rescue
      raise "outer"
    end
  rescue => e
    [e.message, e.cause.class, e.cause.message]
  end
}
t("cause: explicit cause keyword") {
  c = ArgumentError.new("root")
  begin
    raise RuntimeError.new("wrap"), cause: c
  rescue => e
    [e.cause.equal?(c), e.cause.message]
  end
}
t("cause: explicit cause nil suppresses auto cause") {
  begin
    begin
      raise "inner"
    rescue
      raise "outer", cause: nil
    end
  rescue => e
    [e.message, e.cause]
  end
}
t("cause: three-level chain") {
  begin
    begin
      begin
        raise "c1"
      rescue
        raise "c2"
      end
    rescue
      raise "c3"
    end
  rescue => e
    [e.message, e.cause.message, e.cause.cause.message]
  end
}

# --- message / to_s / detailed_message / full_message ---
t("to_s: overridden subclass affects message") {
  e = MsgOverrideErr.new("x")
  [e.to_s, e.message]
}
t("detailed_message: includes class and message") {
  RuntimeError.new("bad").detailed_message(highlight: false)
}
t("detailed_message: base Exception with empty message") {
  Exception.new("").detailed_message(highlight: false)
}
t("full_message: highlight false includes message") {
  e = RuntimeError.new("boom")
  e.set_backtrace(["a.rb:1:in 'foo'"])
  e.full_message(highlight: false, order: :top).include?("boom")
}
t("full_message: order bottom includes backtrace") {
  e = RuntimeError.new("boom")
  e.set_backtrace(["a.rb:1:in 'foo'"])
  e.full_message(highlight: false, order: :bottom).include?("a.rb:1")
}

# --- backtrace / set_backtrace ---
t("backtrace: nil before raise") { RuntimeError.new("x").backtrace }
t("set_backtrace: string wraps in array") {
  e = RuntimeError.new("x")
  e.set_backtrace("file.rb:10")
  e.backtrace
}
t("set_backtrace: array of strings") {
  e = RuntimeError.new("x")
  e.set_backtrace(["a.rb:1", "b.rb:2"])
  e.backtrace
}
t("set_backtrace: nil clears backtrace") {
  e = RuntimeError.new("x")
  e.set_backtrace(["a.rb:1"])
  e.set_backtrace(nil)
  e.backtrace
}
t("set_backtrace: empty array") {
  e = RuntimeError.new("x")
  e.set_backtrace([])
  e.backtrace
}
t("set_backtrace: invalid type raises TypeError") {
  RuntimeError.new("x").set_backtrace(123)
}
t("set_backtrace: array with non-string raises TypeError") {
  RuntimeError.new("x").set_backtrace([123])
}
t("set_backtrace: frozen raises FrozenError") {
  RuntimeError.new("x").freeze.set_backtrace(["a.rb:1"])
}

# --- Specific exception subclasses ---
t("KeyError: key and receiver accessors") {
  e = KeyError.new("missing", key: :foo, receiver: { a: 1 })
  [e.key, e.receiver, e.message]
}
t("KeyError: from Hash#fetch") {
  h = { a: 1 }
  begin
    h.fetch(:b)
  rescue KeyError => e
    [e.key, e.receiver.equal?(h)]
  end
}
t("NameError: name and receiver") {
  e = NameError.new("nope", :foo, receiver: 42)
  [e.name, e.receiver]
}
t("NoMethodError: name args private_call?") {
  e = NoMethodError.new("no", :bar, [1, 2], true)
  [e.name, e.args, e.private_call?]
}
t("NoMethodError: private_call? true on private call") {
  obj = Object.new
  def obj.secret; 1; end
  obj.instance_eval { class << self; private :secret; end }
  begin
    obj.secret
  rescue NoMethodError => e
    [e.name, e.private_call?]
  end
}
t("StopIteration: result accessor") {
  e = StopIteration.new("done")
  e.result
}
t("FrozenError: receiver accessor") {
  s = "abc".freeze
  begin
    s << "d"
  rescue FrozenError => e
    e.receiver.equal?(s)
  end
}
t("FrozenError: explicit receiver keyword") {
  arr = [1]
  e = FrozenError.new("frozen", receiver: arr)
  e.receiver.equal?(arr)
}
t("SystemCallError: errno with numeric arg") {
  e = SystemCallError.new("fail", 2)
  [e.is_a?(SystemCallError), e.errno]
}
t("UncaughtThrowError: tag and value") {
  begin
    throw :abort, 42
  rescue UncaughtThrowError => e
    [e.tag, e.value]
  end
}

# --- Hierarchy ---
t("hierarchy: StandardError < Exception") { StandardError < Exception }
t("hierarchy: NoMethodError < NameError") { NoMethodError < NameError }
t("hierarchy: KeyError < IndexError") { KeyError < IndexError }
t("hierarchy: FrozenError < RuntimeError") { FrozenError < RuntimeError }
t("hierarchy: SystemExit not a StandardError") { SystemExit < StandardError }
t("hierarchy: LoadError < ScriptError") { LoadError < ScriptError }
t("hierarchy: SyntaxError not a StandardError") { SyntaxError < StandardError }

# --- Control flow: rescue / ensure / retry / $! ---
t("rescue: matches multiple classes") {
  begin
    raise TypeError, "t"
  rescue ArgumentError, TypeError => e
    e.class
  end
}
t("rescue: matches custom === object") {
  begin
    raise "hit me"
  rescue AlwaysMatch => e
    e.message
  end
}
t("rescue: skips non-matching custom ===") {
  begin
    raise "miss me"
  rescue AlwaysMatch
    :wrong
  rescue RuntimeError
    :right
  end
}
t("rescue: retry re-executes begin block") {
  tries = 0
  begin
    tries += 1
    raise "once" if tries == 1
    tries
  rescue RuntimeError
    retry
  end
}
t("ensure: runs when exception raised") {
  log = []
  begin
    begin
      log << :in
      raise "x"
    ensure
      log << :ensure
    end
  rescue RuntimeError
    log << :rescue
  end
  log
}
t("ensure: return in ensure overrides exception") {
  f = -> {
    begin
      raise "boom"
    ensure
      return :safe
    end
  }
  f.call
}
t("ensure: runs on break") {
  log = []
  1.times do
    begin
      log << :in
      break
    ensure
      log << :ensure
    end
  end
  log
}
t("global $!: nil outside rescue") { $! }
t("global $!: set inside rescue and cleared after") {
  inside = nil
  begin
    raise "hi"
  rescue => e
    inside = $!.equal?(e)
  end
  [inside, $!]
}
t("dup: copies message and class") {
  e = CustomErr.new("dupme")
  d = e.dup
  [!d.equal?(e), d.class, d.message]
}
t("clone: preserves frozen state") {
  e = RuntimeError.new("f").freeze
  c = e.clone
  [c.frozen?, c.message]
}
t("inspect: format for RuntimeError") { RuntimeError.new("hi").inspect }
