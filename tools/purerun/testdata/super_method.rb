# Method#super_method and super with a module or a prepended class that the
# receiver has among its ancestors more than once
b = Class.new { def foo = [:b] }
a = Module.new { def foo = [:a] + super }
m = Module.new { prepend a }
d = Class.new(b) { include a; prepend m; def foo = [:d] + super }
o = d.new
def chain(m) = (r = []; while m && r.size < 9; r << (m.respond_to?(:call) ? m.call : m.bind_call($obj)); m = m.super_method; end; r)
$obj = o
t("super1") { chain(o.method(:foo)) }
t("super2") { chain(d.instance_method(:foo)) }
t("super3") { x = o.method(:foo).super_method.super_method; [x.unbind.bind(o).call, x.unbind.bind_call(o), x.dup.call, x.unbind.super_method.bind_call(o)] }
p2 = Module.new { def foo = [:p2] + super }
e = Class.new(b) { prepend p2; def foo = [:e] + super }
$obj = e.new
t("super4") { [chain($obj.method(:foo)), chain(e.instance_method(:foo))] }
t("super5") { "x".method(:to_s).super_method&.owner }
c2 = Class.new(b) { alias bar foo; def foo = [:c2] + super }
$obj = c2.new
t("super6") { chain($obj.method(:bar)) }
