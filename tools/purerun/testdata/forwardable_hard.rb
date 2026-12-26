require "forwardable"

class FwdTarget
  attr_accessor :val
  def initialize(v = 0); @val = v; end
  def pos(a, b); a + b; end
  def opt(a, b = 10); [a, b]; end
  def rest(*xs); xs; end
  def kw(a, b: 2, **kr); [a, b, kr]; end
  def with_blk(x); yield(x); end
  def [](i); [:get, i]; end
  def []=(i, v); @val = [i, v]; end
  def +(other); @val + other; end
  def priv_m; :secret; end
  private :priv_m
  def prot_m; :guard; end
  protected :prot_m
end

class FwdHost
  extend Forwardable
  attr_reader :arr, :target, :holder
  CONST_ARR = [100, 200, 300]

  def initialize(arr = [], target = FwdTarget.new(5))
    @arr = arr
    @target = target
    @holder = Struct.new(:inner).new([7, 8, 9])
  end

  def_delegator :@arr, :push
  def_delegator :@arr, :size, :count_items
  def_delegators :@arr, :first, :last, :empty?
  def_delegator :target, :pos
  def_delegator :target, :opt
  def_delegator :target, :rest
  def_delegator :target, :kw
  def_delegator :target, :with_blk
  def_delegator :target, :[]
  def_delegator :target, :[]=
  def_delegator :target, :+
  def_delegator :target, :priv_m
  def_delegator :target, :prot_m
  def_delegator :CONST_ARR, :first, :const_first
  def_delegator :"@holder.inner", :sum, :inner_sum
  def_instance_delegator :@arr, :pop, :take_last
  def_instance_delegators :@arr, :clear, :reverse
  delegate [:sort, :uniq] => :@arr
  delegate min: :@arr
end

class FwdSub < FwdHost
  def count_items; super * 10; end
end

class FwdSingleClass
  extend SingleForwardable
  @data = [10, 20, 30]
  def_single_delegator :@data, :size
  def_single_delegators :@data, :first, :last
  single_delegate sum: :@data
end

class FwdNilTarget
  extend Forwardable
  def initialize; @t = nil; end
  def_delegator :@t, :foo
end

class FwdHashTarget
  extend Forwardable
  def initialize(h); @h = h; end
  def_delegator :@h, :fetch
  def_delegator :@h, :each
end

# --- def_delegator / def_delegators / aliases ---
t("def_delegator: basic push forwards to ivar") {
  h = FwdHost.new([1])
  h.push(2)
  h.arr
}
t("def_delegator: aliased method name") { FwdHost.new([1, 2, 3]).count_items }
t("def_delegators: first") { FwdHost.new([10, 20, 30]).first }
t("def_delegators: last") { FwdHost.new([10, 20, 30]).last }
t("def_delegators: empty? true") { FwdHost.new([]).empty? }
t("def_delegators: empty? false") { FwdHost.new([1]).empty? }
t("def_delegator: delegates via method accessor") { FwdHost.new.pos(3, 4) }
t("def_delegator: optional args default") { FwdHost.new.opt(1) }
t("def_delegator: optional args supplied") { FwdHost.new.opt(1, 2) }
t("def_delegator: rest args") { FwdHost.new.rest(1, 2, 3) }
t("def_delegator: keyword args default") { FwdHost.new.kw(1) }
t("def_delegator: keyword args and keyrest") { FwdHost.new.kw(1, b: 9, c: 3) }
t("def_delegator: block forwarded") { FwdHost.new.with_blk(4) { |x| x * 5 } }
t("def_delegator: break inside delegated block") {
  FwdHost.new.with_blk(4) { |x| break :stopped if x == 4; :after }
}
t("def_delegator: next inside delegated block") {
  FwdHost.new.with_blk(4) { |x| next x + 1 }
}
t("def_delegator: operator []") { FwdHost.new[:abc] }
t("def_delegator: operator []=") {
  h = FwdHost.new
  h[:k] = 99
  h.target.val
}
t("def_delegator: operator +") { FwdHost.new + 10 }
t("def_delegator: constant accessor") { FwdHost.new.const_first }
t("def_delegator: chained accessor @holder.inner") { FwdHost.new.inner_sum }
t("def_instance_delegator: alias works") {
  h = FwdHost.new([1, 2, 3])
  [h.take_last, h.arr]
}
t("def_instance_delegators: clear and reverse") {
  h = FwdHost.new([1, 2, 3])
  r = h.reverse
  h.clear
  [r, h.arr]
}
t("delegate: array hash syntax sort") { FwdHost.new([3, 1, 2]).sort }
t("delegate: array hash syntax uniq") { FwdHost.new([1, 1, 2]).uniq }
t("delegate: single key hash syntax min") { FwdHost.new([3, 1, 2]).min }

# --- Visibility / nil / super / introspection ---
t("def_delegator: private target method raises NoMethodError") { FwdHost.new.priv_m }
t("def_delegator: protected target method raises NoMethodError") { FwdHost.new.prot_m }
t("def_delegator: nil target raises NoMethodError") { FwdNilTarget.new.foo }
t("def_delegator: respond_to? true for delegated method") { FwdHost.new.respond_to?(:count_items) }
t("def_delegator: method returns callable Method") { FwdHost.new([1, 2]).method(:count_items).call }
t("def_delegator: super in subclass calls delegated method") { FwdSub.new([1, 2, 3]).count_items }
t("def_delegator: fetch with block fallback") {
  FwdHashTarget.new({ a: 1 }).fetch(:z) { |k| "miss:#{k}" }
}
t("def_delegator: each without block returns Enumerator") {
  FwdHashTarget.new({ a: 1, b: 2 }).each.to_a
}
t("def_delegator: return value of push is backing array") {
  h = FwdHost.new([1])
  h.push(2).equal?(h.arr)
}
t("def_delegator: string method names work") {
  c = Class.new do
    extend Forwardable
    def initialize(s); @s = s; end
    def_delegator "@s", "upcase", "shout"
  end
  c.new("hi").shout
}
t("def_delegator: multiple args to push") {
  h = FwdHost.new([1])
  h.push(2, 3, 4)
  h.arr
}
t("def_delegator: fetch raises KeyError on missing") {
  FwdHashTarget.new({ a: 1 }).fetch(:missing)
}
t("def_delegator: wrong arity propagates ArgumentError") {
  FwdHost.new.pos(1)
}
t("def_delegator: unknown keyword propagates ArgumentError") {
  FwdHost.new.opt(1, bogus: 2)
}

# --- SingleForwardable ---
t("SingleForwardable: class def_single_delegator") { FwdSingleClass.size }
t("SingleForwardable: class def_single_delegators first") { FwdSingleClass.first }
t("SingleForwardable: class def_single_delegators last") { FwdSingleClass.last }
t("SingleForwardable: class single_delegate sum") { FwdSingleClass.sum }
t("SingleForwardable: object instance delegation") {
  o = Object.new
  o.instance_variable_set(:@s, "hello")
  o.extend(SingleForwardable)
  o.def_single_delegator :@s, :upcase, :shout
  o.shout
}
t("SingleForwardable: object def_single_delegators") {
  o = Object.new
  o.instance_variable_set(:@a, [5, 6, 7])
  o.extend(SingleForwardable)
  o.def_single_delegators :@a, :first, :sum
  [o.first, o.sum]
}
t("SingleForwardable: object single_delegate hash syntax") {
  o = Object.new
  o.instance_variable_set(:@a, [2, 4, 6])
  o.extend(SingleForwardable)
  o.single_delegate [:min, :max] => :@a
  [o.min, o.max]
}
t("SingleForwardable: forwards block") {
  o = Object.new
  o.instance_variable_set(:@a, [1, 2, 3])
  o.extend(SingleForwardable)
  o.def_single_delegator :@a, :map
  o.map { |x| x * 10 }
}
t("SingleForwardable: forwards kwargs") {
  o = Object.new
  o.instance_variable_set(:@t, FwdTarget.new)
  o.extend(SingleForwardable)
  o.def_single_delegator :@t, :kw
  o.kw(1, b: 8, z: 9)
}
t("SingleForwardable: does not pollute other instances") {
  a = Object.new
  b = Object.new
  a.instance_variable_set(:@s, "hi")
  a.extend(SingleForwardable)
  a.def_single_delegator :@s, :upcase
  [a.respond_to?(:upcase), b.respond_to?(:upcase)]
}
t("SingleForwardable: respond_to? true") { FwdSingleClass.respond_to?(:size) }
t("SingleForwardable: method returns callable") { FwdSingleClass.method(:sum).call }

# --- Edge cases ---
t("Forwardable: debug default is false") { Forwardable.debug }
t("def_delegator: delegates to dynamically changed accessor") {
  c = Class.new do
    extend Forwardable
    attr_accessor :box
    def_delegator :box, :size
  end
  o = c.new
  o.box = [1, 2]
  s1 = o.size
  o.box = [1, 2, 3, 4]
  [s1, o.size]
}
t("def_delegator: delegates to self method") {
  c = Class.new do
    extend Forwardable
    def backing; "abc"; end
    def_delegator :backing, :reverse, :rev
  end
  c.new.rev
}
t("def_delegator: anonymous module include") {
  m = Module.new do
    extend Forwardable
    def_delegator :@v, :to_i, :as_int
  end
  c = Class.new do
    include m
    def initialize(v); @v = v; end
  end
  c.new("42").as_int
}
t("def_delegator: preserves exception raised by target") {
  t_obj = Object.new
  def t_obj.boom; raise "fwd_boom"; end
  o = Object.new
  o.instance_variable_set(:@t, t_obj)
  o.extend(SingleForwardable)
  o.def_single_delegator :@t, :boom
  o.boom
}
t("def_delegator: chain two forwarders") {
  inner = FwdHost.new([1, 2, 3])
  outer = Object.new
  outer.instance_variable_set(:@h, inner)
  outer.extend(SingleForwardable)
  outer.def_single_delegator :@h, :inner_sum
  outer.inner_sum
}
t("def_delegator: returns nil when target returns nil") {
  FwdHashTarget.new({}).fetch(:missing, nil)
}
t("def_delegator: delegates false return value accurately") {
  FwdHost.new([1]).empty?
}
t("def_delegator: empty def_delegators does nothing") {
  c = Class.new do
    extend Forwardable
    def_delegators :@a
  end
  c.new.class == c
}
t("def_delegator: overriding delegated method works") {
  c = Class.new do
    extend Forwardable
    def initialize(a); @a = a; end
    def_delegator :@a, :size
    def size; 999; end
  end
  c.new([1, 2]).size
}
t("def_delegator: delegating to proc call") {
  o = Object.new
  o.instance_variable_set(:@p, ->(x) { x * 3 })
  o.extend(SingleForwardable)
  o.def_single_delegator :@p, :call, :run
  o.run(7)
}
t("def_delegator: exception when delegating with missing block") {
  FwdHost.new.with_blk(1)
}
t("def_delegator: delegated array sort with block") {
  c = Class.new do
    extend Forwardable
    def initialize(a); @a = a; end
    def_delegator :@a, :sort
  end
  c.new([1, 3, 2]).sort { |a, b| b <=> a }
}
