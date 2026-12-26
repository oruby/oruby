# Hard cases for Kernel (no # class: header)

class KToInt; def to_int; 7; end; end
class KToI; def to_i; 8; end; end
class KToF; def to_f; 2.5; end; end
class KToStr; def to_str; "hi"; end; end
class KToAry; def to_ary; [1, 2]; end; end
class KToA; def to_a; [3, 4]; end; end
class KToHash; def to_hash; { a: 1 }; end; end

class KObj
  attr_accessor :x
  def initialize(x = 1); @x = x; end
  def pub; :pub; end
  def prot; :prot; end
  protected :prot
  def priv; :priv; end
  private :priv
  def with_kw(a, b: 10, **rest); [a, b, rest]; end
  def callee_test; [__method__, __callee__]; end
  alias callee_alias callee_test
  def rtm_test; respond_to?(:dynamic_foo); end
  def respond_to_missing?(name, include_private = false)
    name == :dynamic_foo || (include_private && name == :dynamic_priv)
  end
  def method_missing(name, *args)
    return "dyn:#{args.inspect}" if name == :dynamic_foo
    super
  end
end

class KCopy
  attr_reader :log
  def initialize; @log = []; end
  def initialize_copy(orig); @log = orig.log + [:copy]; end
  def initialize_dup(orig); @log = orig.log + [:dup]; end
  def initialize_clone(orig, freeze: nil); @log = orig.log + [:clone, freeze]; end
end

# --- Kernel conversion functions ---
t("Integer: decimal string") { Integer("42") }
t("Integer: hex prefix auto-detected") { Integer("0xff") }
t("Integer: octal prefix") { Integer("077") }
t("Integer: underscores allowed") { Integer("1_000_000") }
t("Integer: explicit base 16") { Integer("ff", 16) }
t("Integer: exception false on invalid returns nil") { Integer("abc", exception: false) }
t("Integer: invalid raises ArgumentError") { Integer("12abc") }
t("Integer: nil raises TypeError") { Integer(nil) }
t("Integer: to_int object") { Integer(KToInt.new) }
t("Integer: to_i object") { Integer(KToI.new) }
t("Integer: float truncates") { Integer(3.9) }
t("Float: string") { Float("3.14") }
t("Float: exception false on invalid returns nil") { Float("nope", exception: false) }
t("Float: invalid raises ArgumentError") { Float("1.2x") }
t("Float: to_f object") { Float(KToF.new) }
t("String: integer") { String(123) }
t("String: to_str object") { String(KToStr.new) }
t("Array: nil returns empty array") { Array(nil) }
t("Array: scalar wraps in array") { Array(42) }
t("Array: to_ary object") { Array(KToAry.new) }
t("Array: to_a object") { Array(KToA.new) }
t("Array: range converts to array") { Array(1..3) }
t("Hash: nil returns empty hash") { Hash(nil) }
t("Hash: empty array returns empty hash") { Hash([]) }
t("Hash: to_hash object") { Hash(KToHash.new) }
t("Hash: integer raises TypeError") { Hash(42) }
t("Rational: two ints") { Rational(3, 6) }
t("Rational: string fraction") { Rational("2/5") }
t("Rational: exception false on invalid") { Rational("bad", exception: false) }
t("Complex: real and imag") { Complex(1, 2) }
t("Complex: string") { Complex("3-4i") }
t("Complex: exception false on invalid") { Complex("bad", exception: false) }

# --- sprintf / format ---
t("sprintf: width and zero pad") { sprintf("%05d", 42) }
t("sprintf: left align string") { sprintf("%-5s|", "hi") }
t("sprintf: float precision") { sprintf("%.3f", 3.14159) }
t("sprintf: dynamic width with star") { sprintf("%*d", 5, 7) }
t("sprintf: named braces") { sprintf("%{a}=%{b}", a: 1, b: "x") }
t("sprintf: named angle bracket with format") { sprintf("%<n>04d", n: 7) }
t("sprintf: binary octal hex") { sprintf("%b %o %x %X", 10, 10, 255, 255) }
t("sprintf: percent escape") { sprintf("100%%") }
t("sprintf: %p uses inspect") { sprintf("%p", "hi") }
t("sprintf: extra precision with *") { sprintf("%.*f", 2, 1.2345) }
t("format: alias matches sprintf") { format("%d+%d=%d", 1, 2, 3) }

# --- catch / throw ---
t("catch: returns block value when not thrown") { catch(:x) { 42 } }
t("throw: returns thrown value") { catch(:x) { throw :x, 99; 1 } }
t("throw: default value is nil") { catch(:x) { throw :x; 1 } }
t("catch: nested throws to outer tag") {
  catch(:outer) do
    catch(:inner) do
      throw :outer, :got_outer
    end
    :not_reached
  end
}
t("catch: without tag generates unique tag") {
  catch { |tag| throw tag, :ok }
}

# --- loop / tap / then / yield_self / itself ---
t("loop: break with value") {
  i = 0
  loop { i += 1; break i * 10 if i == 3 }
}
t("loop: StopIteration terminates loop and returns result") {
  e = [1, 2].each
  loop { e.next }
}
t("tap: yields self and returns self") {
  a = [1]
  r = a.tap { |x| x << 2 }
  [r.equal?(a), a]
}
t("then: returns block result") { 5.then { |x| x * 3 } }
t("yield_self: alias for then") { 5.yield_self { |x| x + 1 } }
t("itself: returns exact same object") { s = "abc"; s.itself.equal?(s) }

# --- __method__ / __callee__ / block_given? ---
t("__method__: inside normal method") { KObj.new.callee_test }
t("__callee__: inside alias differs from __method__") { KObj.new.callee_alias }
t("block_given?: true when block passed") {
  f = -> { def_m = Object.new; def def_m.bg; block_given?; end; [def_m.bg, def_m.bg {}] }
  f.call
}

# --- dup / clone / freeze ---
t("dup: calls initialize_dup not initialize_clone") { KCopy.new.dup.log }
t("clone: calls initialize_clone with nil freeze") { KCopy.new.clone.log }
t("clone: freeze true freezes copy") { c = KCopy.new.clone(freeze: true); [c.frozen?, c.log] }
t("clone: freeze false unfreezes frozen source") {
  s = "abc".freeze
  c = s.clone(freeze: false)
  [s.frozen?, c.frozen?]
}
t("dup: drops singleton methods") {
  o = Object.new
  def o.extra; 1; end
  o.dup.respond_to?(:extra)
}
t("clone: preserves singleton methods") {
  o = Object.new
  def o.extra; 1; end
  o.clone.respond_to?(:extra)
}

# --- respond_to? / send / public_send / ivars / eval ---
t("respond_to?: public vs private") { o = KObj.new; [o.respond_to?(:pub), o.respond_to?(:priv), o.respond_to?(:priv, true)] }
t("respond_to?: uses respond_to_missing?") {
  o = KObj.new
  [o.respond_to?(:dynamic_foo), o.respond_to?(:dynamic_priv), o.respond_to?(:dynamic_priv, true)]
}
t("send: calls private method") { KObj.new.send(:priv) }
t("send: forwards keywords and rest") { KObj.new.send(:with_kw, 1, b: 2, c: 3) }
t("public_send: rejects private method") { KObj.new.public_send(:priv) }
t("instance_variable_get: set defined? remove") {
  o = Object.new
  o.instance_variable_set(:@v, 99)
  before = [o.instance_variable_defined?(:@v), o.instance_variable_get(:@v)]
  removed = o.remove_instance_variable(:@v)
  [before, removed, o.instance_variable_defined?(:@v)]
}
t("eval: evaluates expression string") { eval("1 + 2 * 3") }
t("raise: with class and message") {
  begin
    raise ArgumentError, "bad arg"
  rescue => e
    [e.class, e.message]
  end
}
