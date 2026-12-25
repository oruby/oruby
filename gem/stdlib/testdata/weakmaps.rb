# weak maps: API behaviour (no GC dependence)
def t(l); r = yield; puts "#{l}: #{r.inspect}"; rescue Exception => e; puts "#{l}: #{e.class}: #{e.message}"; end
W = ObjectSpace::WeakMap; K = ObjectSpace::WeakKeyMap
a, b, c = "a", "b", Object.new
w = W.new
t("set") { w[a] = 1; w[b] = :s; w[c] = a; w.size }
t("keys") { w.keys == [a, b, c] }
t("values") { w.values }
t("get other") { [w["a".dup], w[a], w[b]] }
t("int") { w[1] = 2; w[1.5] = nil; w[nil] = 3; w[:x] = "z"; [w[1], w[1.5], w[nil], w.key?(1.5), w.key?(2.5)] }
t("delete") { [w.delete(1), w.delete(77), w.delete(78) { |k| k + 1 }] }
t("each") { x = []; r = w.each { |k, v| x << v }; [x.size, r.equal?(w)] }
t("each_noblk") { w.each }
t("each_key_noblk") { w.each_key }
t("inspect") { W.new.inspect.sub(/0x\h+/, "X") }
t("inspect2") { q = W.new; q[1] = 2; q[:a] = nil; q.inspect.sub(/0x\h+/, "X") }
t("inspect3") { q = W.new; q[a] = c; q.inspect.gsub(/0x\h+/, "X") }
t("enum") { [W.include?(Enumerable), w.respond_to?(:map), K.include?(Enumerable)] }
t("methods") { W.instance_methods(false).sort }
t("kmethods") { K.instance_methods(false).sort }
t("dup") { d = w.dup; d.size }
t("clone") { d = w.clone; d.size }
t("kdup") { k = K.new; k[a] = 1; d = k.dup; [d.inspect.sub(/0x\h+/, "X"), d["a"]] }
t("frozen") { q = W.new.freeze; q[a] = 1 }
t("kfrozen") { q = K.new.freeze; q[a] = 1 }
t("kfrozen2") { q = K.new; q[a] = 1; q.freeze; q.delete(a) }
t("kfrozen3") { q = K.new; q[a] = 1; q.freeze; q.clear.equal?(q) }
t("wfrozen2") { q = W.new; q[a] = 1; q.freeze; q.delete(a) }
t("ret") { [w.send(:[]=, a, 5), K.new.send(:[]=, a, 6)] }
k = K.new
t("k int") { k[1] = 1 }
t("k sym") { k[:a] = 1 }
t("k sym2") { k[:a] }
t("k nil") { k[nil] = 1 }
t("k flo") { k[1.5] = 1 }
t("k big") { b1 = 2**80; k[b1] = 9; [k[2**80], k.key?(2**80)] }
t("k str") { k[a] = 1; x = k["a"]; k["a".dup] = 2; [x, k["a"], k.getkey("a").equal?(a), k.getkey("zz")] }
t("k arr") { q = [1, "x", c]; k[q] = :arr; [k[[1, "x", c]], k.getkey([1, "x", c]).equal?(q)] }
S = Struct.new(:a)
t("k struct") { s = S.new(4); k[s] = :st; [k[S.new(4)], k[S.new(5)]] }
class E1; def hash = 3; def eql?(o) = true; end
t("k eql") { e = E1.new; $e = e; k[e] = 1; k[E1.new] = 2; [k[E1.new], k.getkey(E1.new).equal?(e)] }
t("k del") { [k.delete("a"), k.delete("a"), k.delete("a") { |x| x * 2 }] }
t("k clear") { k.clear.equal?(k) }
t("k insp") { k.inspect.sub(/0x\h+/, "X") }
t("k size") { k.size }
# collection: keys that nothing holds disappear
def fill(m, n) = n.times { |i| m[Object.new] = i }
def fillv(m, n, ks) = n.times { |i| m[ks[i] = "k#{i}"] = Object.new }
def clean(n = 50) = n.zero? ? 0 : clean(n - 1) + [1, 2, 3].map { |x| x + 1 }.size
m = W.new; fill(m, 1000); clean; GC.start; t("gone") { m.size < 20 }
m = W.new; ks = []; fillv(m, 1000, ks); clean; GC.start; t("values gone") { [m.size < 20, ks.count { |x| m.key?(x) } < 20] }
m = W.new; ks = Array.new(1000) { Object.new }; vs = ks.map { "v" * 3 }; ks.each_with_index { |x, i| m[x] = vs[i] }; clean; GC.start
t("stay") { [m.size, ks.each_with_index.all? { |x, i| m[x].equal?(vs[i]) }, m.keys == ks, m.values == vs] }
m = K.new; fill(m, 1000); clean; GC.start; t("k gone") { m.inspect[/size=(\d+)/, 1].to_i < 20 }
m = K.new; ks = Array.new(1000) { |i| "key#{i}" }; ks.each_with_index { |x, i| m[x] = "val#{i}" }; clean; GC.start
t("k stay") { [m.inspect[/size=(\d+)/, 1], ks.each_index.all? { |i| m["key#{i}"] == "val#{i}" && m.getkey("key#{i}").equal?(ks[i]) }] }
ks = ks.first(300).map { |x| x }; clean; GC.start; clean; GC.start
t("k some") { [m.inspect[/size=(\d+)/, 1].to_i.between?(300, 320), (0...300).all? { |i| m["key#{i}"] == "val#{i}" }] }
require "weakref"
def mkref = WeakRef.new(Object.new)
r = Array.new(100) { mkref }; clean; GC.start
t("weakref") { [r.count(&:weakref_alive?) < 5, (r.map { |x| x.__getobj__ } rescue [$!.class, $!.message])] }
s = "alive"; r = WeakRef.new(s); GC.start; t("weakref live") { [r.weakref_alive?, r.upcase, r.__getobj__.equal?(s)] }
