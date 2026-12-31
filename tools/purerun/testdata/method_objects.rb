# Method, UnboundMethod and define_method
t("Method.new") { Method.new }
t("UnboundMethod.new") { UnboundMethod.new }
t("Method.allocate") { Method.allocate }
t("inspect of a BasicObject") { Kernel.instance_method(:inspect).bind(BasicObject.new).call.sub(/0x\h+/, "0x") }
o = Object.new
def o.two(a, b) = [a, b]
def o.opt(a, b = :b, *c) = [a, b, c]
def o.none = :none
def o.key(k: 1) = k
def o.blk(a, b) = yield(a, b)
t("define_method from to_proc") { pr = o.method(:two).to_proc; c = Class.new { define_method(:two, &pr) }; m = c.new.method(:two); [m.arity, m.parameters, m.to_proc.arity, m.to_proc.parameters, c.new.two(1, 2)] }
t("define_method from to_proc of opt") { pr = o.method(:opt).to_proc; c = Class.new { define_method(:x, &pr) }; m = c.new.method(:x); [m.arity, m.parameters, c.new.x(1)] }
t("to_proc copies") { pr = o.method(:two).to_proc; [pr.dup.arity, pr.clone.parameters, pr.lambda?, pr.curry[1][2]] }
t("curry") { m = o.method(:two); [m.curry[1][2], m.curry[1, 2], m.curry(2)[1][2], m.curry(nil)[1][2], m.curry[1].lambda?, o.method(:opt).curry[1], o.method(:opt).curry(3)[1][2][3], o.method(:none).curry[], o.method(:key).curry[]] }
t("curry block") { o.method(:blk).curry[3][4] { |x, y| x * y } }
t("curry 1") { o.method(:two).curry(1) }
t("curry 3") { o.method(:two).curry(3) }
t("curry -3") { o.method(:two).curry(-3) }
t("curry too many") { o.method(:two).curry[1, 2, 3] }
t("curry key 2") { o.method(:key).curry(2) }
t("curry key hash") { o.method(:key).curry(1)[k: 2] }
class Sing; def foo = :foo; end
s = Sing.new
def s.bar = :bar
s.extend(Module.new { def ext = :ext })
Sing.include(Module.new { def inc = :inc })
t("singleton_method") { [s.singleton_method(:bar).call, s.singleton_method("bar").call, s.singleton_method(:ext).call] }
t("singleton_method nil") { s.singleton_method(nil) }
t("singleton_method of class") { s.singleton_method(:foo) rescue $!.class }
t("singleton_method of included") { s.singleton_method(:inc) rescue $!.class }
t("singleton_method of Kernel") { s.singleton_method(:then) rescue $!.class }
t("bind singleton class's") { Class.new { class << self; def foo; end; end }.singleton_class.instance_method(:foo).bind([]) rescue $!.class }
t("bind other singleton's") { x = Object.new; def x.q; end; x.method(:q).unbind.bind(Object.new) rescue $!.class }
t("bind Array#each") { Array.instance_method(:each).bind(1) rescue $!.class }
class Vis
  def orig = :orig
  private
  define_method(:priv, instance_method(:orig))
  define_method(:privb) { 3 }
  public
  define_method(:pub, instance_method(:orig))
  protected
  define_method(:prot) { 4 }
end
t("define_method visibility") { [Vis.private_instance_methods(false).sort, Vis.protected_instance_methods(false), Vis.public_instance_methods(false).sort, Vis.new.respond_to?(:priv), Vis.new.pub, Vis.new.send(:priv)] }
t("define_method private call") { Vis.new.privb rescue $!.class }
t("define_method outside") { Vis.define_method(:out) { 1 }; Vis.send(:define_method, :out2) { 2 }; [Vis.new.out, Vis.new.out2] }
t("define_method no body") { Class.new { define_method(:x) } }
M1 = Module.new { def m = [:m, *super] }
C1 = Class.new { prepend M1; def m = [:c] }
SC1 = Class.new(C1) { prepend M1; def m = [:sc, *super] }
t("bind_call from where it was taken") { [C1.instance_method(:m).bind_call(SC1.new), C1.instance_method(:m).bind(SC1.new).call, SC1.instance_method(:m).bind_call(SC1.new), M1.instance_method(:m).bind_call(SC1.new)] }
Root = Class.new { def foo = [:root] }
L = Class.new(Root) { def foo = [:left] + super }
Rt = Class.new(Root) { def foo = [:right] + super }
M2 = Module.new { def foo = [:m] + super }
Src = Class.new(L) { include M2; def foo = [:source] + super }
Un = Class.new(Rt) { include M2 }
t("bound to an unrelated class") { x = Un.new; m = Src.new.method(:foo).super_method; [m.call, m.unbind.bind(x).call, m.unbind.bind(x).super_method.owner, Src.instance_method(:foo).super_method.bind_call(x), Class.new(L) { include M2 }.instance_method(:foo).bind_call(x)] }
t("clone freeze: with initialize_copy") { c = Class.new { define_method(:initialize_clone, instance_method(:initialize_copy)) }; [c.new.clone.class == c, (c.new.clone(freeze: true) rescue $!.class)] }
