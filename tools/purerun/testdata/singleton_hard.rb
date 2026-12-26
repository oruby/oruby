require "singleton"

class SingA
  include Singleton
  attr_accessor :count
  def initialize
    @count = 0
    @init_calls = (@init_calls || 0) + 1
  end
  def init_calls; @init_calls; end
  def inc; @count += 1; end
end

class SingSub < SingA
end

module SingMod
  def greet; :hello; end
end

class SingWithMod
  include Singleton
  include SingMod
end

class SingFrozen
  include Singleton
  attr_reader :v
  def initialize; @v = 42; end
end

# --- Basic singleton guarantees ---
t("instance: returns same object across calls") { SingA.instance.equal?(SingA.instance) }
t("instance: class matches defining class") { SingA.instance.class }
t("instance: initialize runs only once") { SingA.instance.init_calls }
t("instance: state persists across calls") {
  SingA.instance.count = 0
  SingA.instance.inc
  SingA.instance.inc
  SingA.instance.count
}
t("instance: respond_to? instance is true") { SingA.respond_to?(:instance) }
t("new: is private") { SingA.respond_to?(:new) }
t("new: respond_to? with include_all true") { SingA.respond_to?(:new, true) }
t("new: direct call raises NoMethodError") { SingA.new }
t("allocate: is private") { SingA.respond_to?(:allocate) }
t("allocate: respond_to? with include_all true") { SingA.respond_to?(:allocate, true) }
t("allocate: direct call raises NoMethodError") { SingA.allocate }

# --- dup / clone / Marshal / _dump / _load ---
t("dup: raises TypeError") { SingA.instance.dup }
t("clone: raises TypeError") { SingA.instance.clone }
t("clone: freeze false still raises TypeError") { SingA.instance.clone(freeze: false) }
t("Marshal: roundtrip returns exact same instance") {
  Marshal.load(Marshal.dump(SingA.instance)).equal?(SingA.instance)
}
t("_dump: returns empty string") { SingA.instance._dump(0) }
t("_load: returns exact same instance") { SingA._load("").equal?(SingA.instance) }

# --- Subclassing & anonymous classes ---
t("subclass: has distinct instance from parent") {
  !SingSub.instance.equal?(SingA.instance)
}
t("subclass: instance is same across calls") {
  SingSub.instance.equal?(SingSub.instance)
}
t("subclass: class is SingSub") { SingSub.instance.class }
t("subclass: is_a? SingA is true") { SingSub.instance.is_a?(SingA) }
t("subclass: new is private") { SingSub.new }
t("subclass: dup raises TypeError") { SingSub.instance.dup }
t("subclass: clone raises TypeError") { SingSub.instance.clone }
t("subclass: Marshal roundtrip returns SingSub instance") {
  Marshal.load(Marshal.dump(SingSub.instance)).equal?(SingSub.instance)
}
t("subclass: state independent from parent") {
  SingA.instance.count = 10
  SingSub.instance.count = 20
  [SingA.instance.count, SingSub.instance.count]
}
t("anonymous: Class.new with include Singleton") {
  c = Class.new { include Singleton }
  c.instance.equal?(c.instance)
}
t("anonymous: Class.new new is private") {
  c = Class.new { include Singleton }
  c.new
}
t("anonymous: Class.new dup raises TypeError") {
  c = Class.new { include Singleton }
  c.instance.dup
}
t("anonymous: Class.new clone raises TypeError") {
  c = Class.new { include Singleton }
  c.instance.clone
}
t("anonymous: subclass of anonymous singleton") {
  base = Class.new { include Singleton }
  sub = Class.new(base)
  [base.instance.equal?(base.instance), !sub.instance.equal?(base.instance)]
}

# --- Module inclusion & methods ---
t("module: included module methods available") { SingWithMod.instance.greet }
t("module: is_a? included module") { SingWithMod.instance.is_a?(SingMod) }
t("module: is_a? Singleton") { SingA.instance.is_a?(Singleton) }
t("module: include? Singleton on class") { SingA.include?(Singleton) }
t("module: Singleton ClassMethods extended") { SingA.singleton_class.include?(Singleton::SingletonClassMethods) }
t("module: extend on singleton instance") {
  c = Class.new { include Singleton }
  m = Module.new { def extra; 99; end }
  c.instance.extend(m)
  c.instance.extra
}

# --- Freeze / identity / equality / hash ---
t("freeze: instance stays frozen across calls") {
  SingFrozen.instance.freeze
  [SingFrozen.instance.frozen?, SingFrozen.instance.v]
}
t("==: equal to itself") { SingA.instance == SingA.instance }
t("==: not equal to subclass instance") { SingA.instance == SingSub.instance }
t("eql?: equal to itself") { SingA.instance.eql?(SingA.instance) }
t("hash: consistent across calls") { SingA.instance.hash == SingA.instance.hash }
t("instance_of?: true for own class false for parent") {
  [SingSub.instance.instance_of?(SingSub), SingSub.instance.instance_of?(SingA)]
}
t("kind_of?: true for parent") { SingSub.instance.kind_of?(SingA) }
t("send: private new bypasses privacy") {
  !SingA.send(:new).equal?(SingA.instance)
}

# --- Thread safety & class-level methods ---
t("thread: two threads get exact same instance") {
  c = Class.new { include Singleton }
  t1 = Thread.new { c.instance }
  t2 = Thread.new { c.instance }
  t1.value.equal?(t2.value)
}
t("thread: five threads get exact same instance") {
  c = Class.new { include Singleton }
  objs = 5.times.map { Thread.new { c.instance } }.map(&:value)
  objs.all? { |o| o.equal?(objs[0]) }
}
t("class: singleton instance with custom attr") {
  c = Class.new do
    include Singleton
    attr_accessor :name
    def initialize; @name = "init"; end
  end
  n0 = c.instance.name
  c.instance.name = "updated"
  [n0, c.instance.name]
}
t("class: instance with initialize setting array") {
  c = Class.new do
    include Singleton
    attr_reader :items
    def initialize; @items = []; end
  end
  c.instance.items << 1
  c.instance.items << 2
  c.instance.items
}
t("class: deep subclass chain") {
  a = Class.new { include Singleton }
  b = Class.new(a)
  d = Class.new(b)
  [a.instance.class == a, b.instance.class == b, d.instance.class == d, !a.instance.equal?(d.instance)]
}
t("class: method returns callable bound method") {
  SingWithMod.instance.method(:greet).call
}
t("class: instance responds to _dump") { SingA.instance.respond_to?(:_dump) }
t("class: class responds to _load") { SingA.respond_to?(:_load) }
t("class: clone on fresh anonymous singleton") {
  c = Class.new { include Singleton }
  c.instance.clone
}
t("class: dup on fresh anonymous singleton") {
  c = Class.new { include Singleton }
  c.instance.dup
}
t("class: Marshal dump/load preserves state on SingA") {
  SingA.instance.count = 77
  Marshal.load(Marshal.dump(SingA.instance)).count
}
t("class: SingA _load ignores arg") { SingA._load("anything").equal?(SingA.instance) }
t("class: SingA _dump accepts limit") { SingA.instance._dump(100) }
t("class: freeze does not affect subclass") {
  !SingSub.instance.frozen?
}
t("class: subclass inherits methods") {
  c = Class.new do
    include Singleton
    def ping; :pong; end
  end
  sub = Class.new(c)
  sub.instance.ping
}
t("class: Singleton.__init__ returns class") {
  c = Class.new
  c.include(Singleton)
  c.instance.equal?(c.instance)
}
t("class: Singleton.instance_variables starts empty on clean class") {
  c = Class.new { include Singleton }
  c.instance.instance_variables
}
