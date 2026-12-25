# class: Method
class MBase
  def greet(x) = "base:#{x}"
end
class MSub < MBase
  def greet(x) = "sub:#{x}"
  def add(a, b) = a + b
  def dbl(x) = x * 2
  def inc(x) = x + 1
  def kw(a, b: 1) = a + b
end
MS = MSub.new
M_GREET = MS.method(:greet)
M_ADD = MS.method(:add)

t("<<: compose") { (MS.method(:inc) << MS.method(:dbl)).call(3) }
t(">>: compose") { (MS.method(:inc) >> MS.method(:dbl)).call(3) }
t("==: equal") { [M_GREET == MS.method(:greet), M_GREET == M_ADD] }
t("===: case eq") { MS.method(:inc) === 4 }
t("[]: alias") { M_ADD[2, 5] }
t("arity: basic") { [M_GREET.arity, M_ADD.arity, MS.method(:kw).arity] }
t("box: missing check") { M_GREET.respond_to?(:box) }
t("call: basic") { M_ADD.call(3, 4) }
t("clone: basic") { M_ADD.clone.call(1, 2) }
t("curry: basic") { M_ADD.curry.call(10).call(5) }
t("dup: basic") { M_ADD.dup.call(1, 2) }
t("eql?: basic") { [M_GREET.eql?(MS.method(:greet)), M_GREET.eql?(M_ADD)] }
t("hash: stable") { [M_GREET.hash == MS.method(:greet).hash, M_GREET.hash.is_a?(Integer)] }
t("inspect: contains name") { M_GREET.inspect.include?("greet") }
t("name: basic") { M_GREET.name }
t("original_name: missing check") { M_GREET.respond_to?(:original_name) }
t("owner: basic") { M_GREET.owner }
t("parameters: basic") { [M_ADD.parameters, MS.method(:kw).parameters] }
t("receiver: equal") { M_GREET.receiver.equal?(MS) }
t("source_location: basic") { sl = M_GREET.source_location; [sl.is_a?(Array), sl[1].is_a?(Integer)] }
t("source_range: missing check") { M_GREET.respond_to?(:source_range) }
t("super_method: basic") { M_GREET.super_method.call("hi") }
t("syntax_tree: missing check") { M_GREET.respond_to?(:syntax_tree) }
t("to_proc: basic") { [1, 2].map(&MS.method(:dbl)) }
t("to_s: contains name") { M_GREET.to_s.include?("greet") }
t("unbind: basic") { M_GREET.unbind.bind_call(MBase.new, "ok") }
