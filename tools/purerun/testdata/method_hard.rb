# Hard cases for Method & UnboundMethod (no # class: header)

module MethMod
  def chain(x); [:mod, x]; end
end

class MethBase
  def chain(x); [:base, x]; end
  def base_only; :base_only; end
  def add(a, b); a + b; end
  def opt(a, b = 10); [a, b]; end
  def rest(*xs); xs; end
  def kw(a, b: 2, **kr); [a, b, kr]; end
  def with_blk(x); yield(x); end
  alias add_alias add
  private
  def secret; :shh; end
  protected
  def guard; :ok; end
end

class MethSub < MethBase
  include MethMod
  def chain(x); [:sub, super(x)]; end
end

# --- method / public_method / instance_method / public_instance_method ---
t("method: finds private method") { MethBase.new.method(:secret).call }
t("public_method: rejects private method") { MethBase.new.public_method(:secret) }
t("public_method: rejects protected method") { MethBase.new.public_method(:guard) }
t("method: missing raises NameError") { MethBase.new.method(:no_such) }
t("instance_method: finds private method") { MethBase.instance_method(:secret).name }
t("public_instance_method: rejects private") { MethBase.public_instance_method(:secret) }
t("public_instance_method: returns UnboundMethod") { MethBase.public_instance_method(:add).class }

# --- call / [] / === / kwargs / block ---
t("call: invokes bound method") { MethBase.new.method(:add).call(2, 3) }
t("[]: alias for call") { MethBase.new.method(:add)[4, 5] }
t("(): shorthand for call") { MethBase.new.method(:add).(6, 7) }
t("===: alias for call") { MethBase.new.method(:add) === [8, 9] rescue :arity_err }
t("call: forwards keyword arguments") { MethBase.new.method(:kw).call(1, b: 20, c: 30) }
t("call: forwards block argument") { MethBase.new.method(:with_blk).call(5) { |v| v * 3 } }
t("call: wrong arity raises ArgumentError") { MethBase.new.method(:add).call(1) }
t("call: optional arg default") { MethBase.new.method(:opt).call(3) }
t("call: rest args") { MethBase.new.method(:rest).call(1, 2, 3) }

# --- arity / parameters / name / owner / receiver ---
t("arity: fixed two") { MethBase.new.method(:add).arity }
t("arity: optional negative") { MethBase.new.method(:opt).arity }
t("arity: rest negative") { MethBase.new.method(:rest).arity }
t("arity: zero") { MethBase.new.method(:base_only).arity }
t("arity: built-in Array#push") { [].method(:push).arity }
t("parameters: fixed args") { MethBase.new.method(:add).parameters }
t("parameters: optional args") { MethBase.new.method(:opt).parameters }
t("parameters: rest args") { MethBase.new.method(:rest).parameters }
t("parameters: kwargs") { MethBase.new.method(:kw).parameters }
t("name: returns symbol") { MethBase.new.method(:add).name }
t("name: alias returns alias name") { MethBase.new.method(:add_alias).name }
t("owner: returns defining class") { MethSub.new.method(:base_only).owner }
t("owner: returns overriding class") { MethSub.new.method(:chain).owner }
t("receiver: returns exact object") { o = MethBase.new; o.method(:add).receiver.equal?(o) }

# --- super_method ---
t("super_method: steps from sub to module to base") {
  m1 = MethSub.new.method(:chain)
  m2 = m1.super_method
  m3 = m2.super_method
  m4 = m3.super_method
  [m1.owner, m2.owner, m3.owner, m4]
}
t("super_method: callable") {
  MethSub.new.method(:chain).super_method.call(5)
}
t("super_method: nil when no super") {
  MethBase.new.method(:add).super_method
}
t("unbound super_method: steps through ancestors") {
  u1 = MethSub.instance_method(:chain)
  u2 = u1.super_method
  [u1.owner, u2.owner]
}

# --- unbind / bind / bind_call ---
t("unbind: returns UnboundMethod") { MethBase.new.method(:add).unbind.class }
t("bind: binds to another instance of same class") {
  o1 = MethBase.new
  o2 = MethBase.new
  o1.method(:add).unbind.bind(o2).call(10, 20)
}
t("bind: binds to subclass instance") {
  MethBase.instance_method(:add).bind(MethSub.new).call(1, 2)
}
t("bind: incompatible receiver raises TypeError") {
  MethBase.instance_method(:add).bind("not a MethBase")
}
t("bind: module unbound method binds to includer") {
  MethMod.instance_method(:chain).bind(MethSub.new).call(:x)
}
t("bind_call: invokes without allocating bound Method") {
  MethBase.instance_method(:add).bind_call(MethBase.new, 3, 4)
}
t("bind_call: forwards kwargs") {
  MethBase.instance_method(:kw).bind_call(MethBase.new, 1, b: 9, z: 8)
}
t("bind_call: forwards block") {
  MethBase.instance_method(:with_blk).bind_call(MethBase.new, 7) { |v| v + 1 }
}
t("bind_call: incompatible receiver raises TypeError") {
  MethBase.instance_method(:add).bind_call(123, 1, 2)
}

# --- curry / << / >> / to_proc ---
t("curry: partial application") {
  MethBase.new.method(:add).curry.(10).(20)
}
t("curry: explicit arity on rest") {
  MethBase.new.method(:rest).curry(2).(1).(2)
}
t(">>: composes method with proc") {
  m = MethBase.new.method(:add)
  (m >> ->(x) { x * 10 }).call(2, 3)
}
t("<<: composes proc with method") {
  f = ->(x) { x * 10 }
  m = MethBase.new.method(:add)
  (f << m).call(2, 3)
}
t("to_proc: returns lambda Proc") {
  p = MethBase.new.method(:add).to_proc
  [p.class, p.lambda?, p.call(3, 4)]
}
t("to_proc: usable in map") {
  [1, 2, 3].map(&10.method(:+))
}

# --- == / eql? / hash / clone / dup / freeze ---
t("==: same receiver and method") {
  o = MethBase.new
  o.method(:add) == o.method(:add)
}
t("eql?: same receiver and method") {
  o = MethBase.new
  o.method(:add).eql?(o.method(:add))
}
t("hash: equal methods share hash") {
  o = MethBase.new
  o.method(:add).hash == o.method(:add).hash
}
t("==: different receivers not equal") {
  MethBase.new.method(:add) == MethBase.new.method(:add)
}
t("==: alias method equal to original") {
  o = MethBase.new
  o.method(:add) == o.method(:add_alias)
}
t("==: different methods not equal") {
  o = MethBase.new
  o.method(:add) == o.method(:opt)
}
t("unbound ==: same class and method") {
  MethBase.instance_method(:add) == MethBase.instance_method(:add)
}
t("unbound eql?: same class and method") {
  MethBase.instance_method(:add).eql?(MethBase.instance_method(:add))
}
t("unbound hash: equal unbound methods share hash") {
  MethBase.instance_method(:add).hash == MethBase.instance_method(:add).hash
}
t("unbound ==: alias equal to original") {
  MethBase.instance_method(:add) == MethBase.instance_method(:add_alias)
}
t("unbound ==: overridden subclass not equal to base") {
  MethSub.instance_method(:chain) == MethBase.instance_method(:chain)
}
t("unbound ==: inherited method equal to base") {
  MethSub.instance_method(:add) == MethBase.instance_method(:add)
}
t("clone: equals original and preserves frozen") {
  m = MethBase.new.method(:add).freeze
  c = m.clone
  [c == m, c.frozen?]
}
t("dup: equals original") {
  m = MethBase.new.method(:add)
  m.dup == m
}
t("inspect: bound method includes owner and name") {
  s = MethBase.new.method(:add).inspect
  [s.include?("MethBase"), s.include?("#add")]
}
t("unbound inspect: includes owner and name") {
  s = MethBase.instance_method(:add).inspect
  [s.include?("MethBase"), s.include?("#add")]
}
