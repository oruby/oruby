# Hard cases for Module (no # class: header)

module ModA
  CONST_A = 10
  def who; [:A]; end
  def from_a; :a; end
end

module ModB
  def who; [:B] + super; end
end

module ModPre
  def who; [:Pre] + super; end
end

module ModBase
  def who; [:Base]; end
end

class ModSub
  include ModBase
  include ModA
  include ModB
  prepend ModPre
end

module ModHooks
  LOG = []
  def self.included(base); LOG << [:included, base.name]; end
  def self.prepended(base); LOG << [:prepended, base.name]; end
  def self.extended(base); LOG << [:extended, base.name]; end
end

class ModHookTarget
  include ModHooks
  prepend ModHooks
end

module ModFunc
  def helper(x); x + 1; end
  module_function :helper
end

class ModVis
  def pub_m; :pub; end
  protected
  def prot_m; :prot; end
  private
  def priv_m; :priv; end
end

class ModVisSub < ModVis
end

module ModCvar
  @@cv = 1
  def self.cv; @@cv; end
end

class ModCvarSub
  include ModCvar
  def self.cv_get; class_variable_get(:@@cv); end
end

# --- include / prepend / extend / ancestors ---
t("prepend: precedes class and include in who chain") { ModSub.new.who }
t("ancestors: order with prepend and include") { ModSub.ancestors.take(5).map(&:name) }
t("include: duplicate include is idempotent") {
  m = Module.new
  c = Class.new { include m; include m }
  c.ancestors.count(m)
}
t("include: cyclic include raises ArgumentError") {
  m1 = Module.new
  m2 = Module.new
  m1.include(m2)
  m2.include(m1)
}
t("hooks: included prepended extended fired") {
  o = Object.new
  o.extend(ModHooks)
  ModHooks::LOG.map { |k, n| [k, n.nil? ? nil : n] }
}
t("include: returns self") {
  m = Module.new
  c = Class.new
  c.include(m).equal?(c)
}

# --- Constants ---
t("const_set: and const_get") {
  m = Module.new
  m.const_set(:FOO, 42)
  m.const_get(:FOO)
}
t("const_get: inherit false hides ancestor constant") {
  ModSub.const_get(:CONST_A, false)
}
t("const_get: inherit true finds ancestor constant") {
  ModSub.const_get(:CONST_A, true)
}
t("const_defined?: inherit false vs true") {
  [ModSub.const_defined?(:CONST_A, false), ModSub.const_defined?(:CONST_A, true)]
}
t("const_get: nested :: path lookup") {
  m = Module.new
  n = Module.new
  n.const_set(:X, 99)
  m.const_set(:Inner, n)
  m.const_get("Inner::X")
}
t("const_missing: invoked for undefined constant") {
  m = Module.new do
    def self.const_missing(name); "miss:#{name}"; end
  end
  m::NOPE
}
t("private_constant: blocks external access") {
  m = Module.new do
    const_set(:PRIV, 1)
    private_constant :PRIV
  end
  m::PRIV
}
t("public_constant: re-exposes private constant") {
  m = Module.new do
    const_set(:PUB, 2)
    private_constant :PUB
    public_constant :PUB
  end
  m::PUB
}
t("remove_const: removes constant and returns value") {
  m = Module.new
  m.const_set(:GONE, 123)
  val = m.send(:remove_const, :GONE)
  [val, m.const_defined?(:GONE)]
}
t("constants: inherit false vs true") {
  base = Module.new { const_set(:BASE_C, 1) }
  sub = Class.new { include base; const_set(:SUB_C, 2) }
  [sub.constants(false), sub.constants(true).sort]
}
t("const_set: invalid name raises NameError") {
  Module.new.const_set(:lowercase, 1)
}

# --- alias_method / undef_method / remove_method ---
t("alias_method: copies method independently") {
  c = Class.new do
    def orig; :old; end
    alias_method :aliased, :orig
    def orig; :new; end
  end
  o = c.new
  [o.orig, o.aliased]
}
t("undef_method: blocks inherited method too") {
  base = Class.new { def m; :base; end }
  sub = Class.new(base) { undef_method :m }
  sub.new.m
}
t("remove_method: exposes inherited method again") {
  base = Class.new { def m; :base; end }
  sub = Class.new(base) do
    def m; :sub; end
    remove_method :m
  end
  sub.new.m
}
t("remove_method: missing method raises NameError") {
  Class.new { remove_method :nope }
}
t("undef_method: missing method raises NameError") {
  Class.new { undef_method :nope }
}

# --- Visibility & method_defined? ---
t("method_defined?: public and protected true, private false") {
  [ModVis.method_defined?(:pub_m), ModVis.method_defined?(:prot_m), ModVis.method_defined?(:priv_m)]
}
t("public_method_defined?: inherit false vs true") {
  [ModVisSub.public_method_defined?(:pub_m, false), ModVisSub.public_method_defined?(:pub_m, true)]
}
t("private_method_defined?: true for private") { ModVis.private_method_defined?(:priv_m) }
t("protected_method_defined?: true for protected") { ModVis.protected_method_defined?(:prot_m) }
t("private: returns symbol argument") {
  c = Class.new do
    def foo; 1; end
    def self.hide; private :foo; end
  end
  c.hide
}
t("module_function: callable on module and private on instance") {
  c = Class.new { include ModFunc }
  [ModFunc.helper(4), c.private_method_defined?(:helper)]
}

# --- attr_* / define_method ---
t("attr_accessor: creates getter and setter") {
  c = Class.new { attr_accessor :val }
  o = c.new
  o.val = 55
  o.val
}
t("attr_reader: returns array of symbols") {
  Class.new { @r = attr_reader :a, :b; def self.r; @r; end }.r
}
t("attr_writer: setter works without getter") {
  c = Class.new { attr_writer :w }
  o = c.new
  o.w = 7
  [o.respond_to?(:w), o.instance_variable_get(:@w)]
}
t("define_method: with block and kwargs") {
  c = Class.new do
    define_method(:greet) { |name, punct: "!"| "hi #{name}#{punct}" }
  end
  c.new.greet("world", punct: "?")
}
t("define_method: calls super") {
  base = Class.new { def m(x); x + 1; end }
  sub = Class.new(base) { define_method(:m) { |x| super(x) * 10 } }
  sub.new.m(2)
}
t("define_method: with UnboundMethod from module") {
  m = Module.new { def f; 99; end }
  c = Class.new { define_method(:g, m.instance_method(:f)) }
  c.new.g
}

# --- Class variables ---
t("class_variable_get: inherited from included module") { ModCvarSub.cv_get }
t("class_variable_set: and defined?") {
  c = Class.new
  c.class_variable_set(:@@k, 123)
  [c.class_variable_defined?(:@@k), c.class_variable_get(:@@k)]
}
t("remove_class_variable: removes and returns value") {
  c = Class.new
  c.class_variable_set(:@@k, 7)
  r = c.remove_class_variable(:@@k)
  [r, c.class_variable_defined?(:@@k)]
}
t("class_variables: inherit false vs true") {
  base = Class.new { class_variable_set(:@@a, 1) }
  sub = Class.new(base) { class_variable_set(:@@b, 2) }
  [sub.class_variables(false), sub.class_variables(true).sort]
}

# --- Comparisons & introspection ---
t("<: subclass less than superclass") { ModVisSub < ModVis }
t(">: superclass greater than subclass") { ModVis > ModVisSub }
t("<=: module equals self") { ModVis <= ModVis }
t("<=>: unrelated classes return nil") { ModVis <=> ModSub }
t("===: matches instance of included module") { ModA === ModSub.new }
t("===: false for unrelated object") { ModA === Object.new }
t("instance_method: returns UnboundMethod") { ModA.instance_method(:from_a).class }
t("public_instance_method: rejects private") { ModVis.public_instance_method(:priv_m) }
t("instance_methods: inherit false lists only own") { ModVisSub.instance_methods(false) }
t("private_instance_methods: inherit false") { ModVis.private_instance_methods(false) }
t("protected_instance_methods: inherit false") { ModVis.protected_instance_methods(false) }
t("included_modules: includes ModA and ModB") {
  [ModSub.included_modules.include?(ModA), ModSub.included_modules.include?(ModB)]
}

# --- module_eval / class_eval / module_exec / class_exec ---
t("module_eval: block evaluates in module context") {
  m = Module.new
  m.module_eval { def hi; :hi; end }
  Class.new { include m }.new.hi
}
t("class_exec: passes arguments") {
  c = Class.new
  c.class_exec(:dyn, 77) { |name, val| define_method(name) { val } }
  c.new.dyn
}
t("module_eval: string evaluates code") {
  m = Module.new
  m.module_eval("def str_m; 123; end")
  Class.new { include m }.new.str_m
}

# --- Frozen module & naming ---
t("freeze: const_set on frozen module raises FrozenError") {
  Module.new.freeze.const_set(:X, 1)
}
t("freeze: define_method on frozen module raises FrozenError") {
  Module.new.freeze.define_method(:x) { 1 }
}
t("name: anonymous module returns nil") { Module.new.name }
t("name: named class returns string") { ModVis.name }
t("to_s: anonymous module includes Module") { Module.new.to_s.start_with?("#<Module:") }
t("attr_accessor: creates array of getter and setter symbols") {
  Class.new { @r = attr_accessor :p; def self.r; @r; end }.r
}
t("define_method: with Method object") {
  c = Class.new { def src(x); x * 3; end }
  o = c.new
  d = Class.new { define_method(:dst, o.method(:src)) }
  d.new.dst(4)
}
t("module_exec: passes arguments to block") {
  m = Module.new
  m.module_exec(:val, 99) { |name, v| const_set(name.to_s.upcase, v) }
  m.const_get(:VAL)
}
t("public_instance_methods: inherit false omits Object methods") {
  ModVisSub.public_instance_methods(false)
}
t("==: module equals itself only") {
  m = Module.new
  [m == m, m == Module.new]
}
