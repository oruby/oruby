# class: Kernel
class KObj
  attr_accessor :a
  def initialize(a = 1) = @a = a
  def bar(x) = x + @a
  private def secret = :shh
end

class ToInt
  def to_int = 7
end

class ToStr
  def to_str = "hi"
end

class ToAry
  def to_ary = [1, 2]
end

class ToHash
  def to_hash = { a: 1 }
end

# Conversions
t("Array: basic") { [Kernel.Array(nil), Kernel.Array(1), Kernel.Array([1, 2]), Kernel.Array(ToAry.new)] }
t("Float: basic") { [Kernel.Float(1), Kernel.Float("2.5")] }
t("Float: invalid") { Kernel.Float("x") }
t("Hash: basic") { [Kernel.Hash(nil), Kernel.Hash([]), Kernel.Hash(ToHash.new)] }
t("Integer: basic") { [Kernel.Integer(3.9), Kernel.Integer("42"), Kernel.Integer("ff", 16), Kernel.Integer(ToInt.new)] }
t("Integer: invalid") { Kernel.Integer("x") }
t("String: basic") { [Kernel.String(123), Kernel.String(nil), Kernel.String(ToStr.new)] }
t("Rational: basic") { [Kernel.Rational(1, 2), Kernel.Rational("3/4")] }
t("Complex: missing check") { Kernel.Complex(1, 2) }
t("Pathname: missing check") { Kernel.Pathname("foo").to_s }

# format / sprintf
t("format: basic") { [format("%s:%03d", "a", 7), format("%{k}=%{v}", k: "x", v: 2)] }
t("sprintf: alias") { sprintf("%.2f", 3.14159) }

# catch / throw
t("catch: value and uncaught") { [catch(:done) { throw :done, 42 }, catch(:done) { 99 }] }
t("throw: uncaught") { throw :nope }

# loop / tap / then / yield_self / itself
t("loop: break value") { i = 0; loop { i += 1; break i * 10 if i == 3 } }
t("tap: returns self") { s = []; x = 5.tap { |v| s << v }; [x, s] }
t("then: returns block") { 5.then { |v| v * 2 } }
t("yield_self: alias") { 5.yield_self { |v| v + 1 } }
t("itself: self") { a = [1]; a.itself.equal?(a) }

# freeze / frozen? / dup / clone
t("freeze: basic") { a = [1]; [a.freeze.frozen?, a.frozen?] }
t("frozen?: basic") { [[1].frozen?, "x".freeze.frozen?, 1.frozen?] }
t("dup: unfrozen copy") { a = [1, 2].freeze; d = a.dup; [d.frozen?, d == a] }
t("clone: preserves frozen") { a = [1, 2].freeze; c = a.clone; u = a.clone(freeze: false); [c.frozen?, u.frozen?] }

# __callee__ / __method__ / __dir__
def k_callee_test = [__method__, __callee__]
alias k_callee_alias k_callee_test
t("__method__: basic") { k_callee_test }
t("__callee__: alias") { k_callee_alias }
t("__dir__: string or nil") { __dir__.nil? || __dir__.is_a?(String) }

# eval / binding
t("eval: basic") { eval("1 + 2") }
t("binding: local var") { x = 42; b = binding; [b.local_variable_get(:x), b.local_variable_defined?(:x)] }

# block_given? / lambda / proc
def k_bg? = block_given?
t("block_given?: basic") { [k_bg?, k_bg? {}] }
t("lambda: is lambda") { f = lambda { |x| x + 1 }; [f.lambda?, f.call(2)] }
t("proc: not lambda") { f = proc { |x| x + 1 }; [f.lambda?, f.call(2)] }

# send / public_send / respond_to? / method / public_method / define_singleton_method
t("send: public and private") { o = KObj.new(3); [o.send(:bar, 4), o.send(:secret)] }
t("public_send: public") { KObj.new(3).public_send(:bar, 4) }
t("public_send: private raises") { KObj.new(3).public_send(:secret) }
t("respond_to?: basic") { o = KObj.new; [o.respond_to?(:bar), o.respond_to?(:secret), o.respond_to?(:secret, true)] }
t("method: call") { KObj.new(5).method(:bar).call(2) }
t("public_method: call") { KObj.new(5).public_method(:bar).call(2) }
t("define_singleton_method: basic") { o = KObj.new; o.define_singleton_method(:z) { 9 }; o.z }

# Introspection / equality / ivars
t("class: basic") { [1.class, "a".class] }
t("is_a?: basic") { [1.is_a?(Integer), 1.is_a?(Numeric), 1.is_a?(String)] }
t("kind_of?: alias") { 1.kind_of?(Numeric) }
t("instance_of?: basic") { [1.instance_of?(Integer), 1.instance_of?(Numeric)] }
t("nil?: basic") { [nil.nil?, false.nil?] }
t("eql?: basic") { [1.eql?(1), 1.eql?(1.0)] }
t("hash: stable") { o = KObj.new; [o.hash == o.hash, o.hash.is_a?(Integer)] }
t("object_id: int") { o = KObj.new; [o.object_id == o.object_id, o.object_id.is_a?(Integer)] }
t("<=>: basic") { o = KObj.new; [o <=> o, o <=> KObj.new] }
t("===: basic") { [1 === 1, 1 === 2] }
t("!~: basic") { ["abc" !~ /z/, "abc" !~ /b/] }
t("inspect: basic") { 42.inspect }
t("to_s: basic") { 42.to_s }
t("instance_variable_get: basic") { o = KObj.new(9); o.instance_variable_get(:@a) }
t("instance_variable_set: basic") { o = KObj.new; o.instance_variable_set(:@b, 5); o.instance_variable_get(:@b) }
t("instance_variable_defined?: basic") { o = KObj.new; [o.instance_variable_defined?(:@a), o.instance_variable_defined?(:@z)] }
t("instance_variables: basic") { KObj.new.instance_variables }
t("remove_instance_variable: basic") { o = KObj.new(7); [o.remove_instance_variable(:@a), o.instance_variables] }
t("extend: basic") { m = Module.new { def hi = :hi }; o = KObj.new; o.extend(m); o.hi }
t("singleton_class: basic") { o = KObj.new; o.singleton_class.is_a?(Class) }
t("singleton_methods: basic") { o = KObj.new; o.define_singleton_method(:sm) {}; o.singleton_methods }
t("singleton_method: missing check") { o = KObj.new; o.define_singleton_method(:sm) { 1 }; o.singleton_method(:sm).call }
t("methods: includes bar") { KObj.new.methods.include?(:bar) }
t("public_methods: includes bar") { KObj.new.public_methods.include?(:bar) }
t("private_methods: includes secret") { KObj.new.private_methods.include?(:secret) }
t("protected_methods: array") { KObj.new.protected_methods.is_a?(Array) }

# Enumerator helpers
t("enum_for: basic") { "ab".enum_for(:each_char).to_a }
t("to_enum: alias") { "ab".to_enum(:each_char).to_a }

# raise / fail / caller / caller_locations / srand / rand
t("raise: message") { raise RuntimeError, "boom" }
t("fail: alias") { fail "oops" }
t("caller: array") { caller.is_a?(Array) && !caller.empty? }
t("caller_locations: array") { caller_locations.is_a?(Array) && !caller_locations.empty? }
t("srand: returns int") { srand(12345).is_a?(Integer) }
t("rand: deterministic") { srand(42); [rand(100), rand(100)] }

# Missing Kernel checks
t("global_variables: missing check") { global_variables.include?(:$stdout) }
t("local_variables: missing check") { x = 1; local_variables.include?(:x) }
t("iterator?: missing check") { Kernel.iterator? }
t("autoload_relative: missing check") { respond_to?(:autoload_relative, true) }
t("set_trace_func: missing check") { respond_to?(:set_trace_func, true) }
t("trace_var: missing check") { respond_to?(:trace_var, true) }
t("untrace_var: missing check") { respond_to?(:untrace_var, true) }
t("test: missing check") { respond_to?(:test, true) }
