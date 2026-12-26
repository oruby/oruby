require "delegate"

class DelTarget
  attr_accessor :val
  def initialize(v); @val = v; end
  def greet(name, punct: "!"); "hi #{name}#{punct}"; end
  def with_blk(x); yield(x); end
  def multi(*args, **kw); [args, kw]; end
  def who; :target; end
  def priv_m; :secret; end
  private :priv_m
  def prot_m; :guard; end
  protected :prot_m
end

class SubSimple < SimpleDelegator
  def who; [:sub, super]; end
  def extra; @val || :extra; end
end

class ArrDel < DelegateClass(Array)
  def sum_plus(n); sum + n; end
  def size; super * 10; end
end

class CustomDel < DelegateClass(DelTarget)
  def greet(name, punct: "?"); super(name, punct: punct).upcase; end
end

class ManualDel < Delegator
  def initialize(obj); @obj = obj; end
  def __getobj__; @obj; end
  def __setobj__(obj); @obj = obj; end
end

# --- SimpleDelegator basics ---
t("SimpleDelegator: __getobj__ returns target") {
  tgt = [1, 2]
  SimpleDelegator.new(tgt).__getobj__.equal?(tgt)
}
t("SimpleDelegator: __setobj__ swaps target") {
  d = SimpleDelegator.new([1])
  d.__setobj__([2, 3])
  d.size
}
t("SimpleDelegator: forwards positional args") {
  SimpleDelegator.new([1, 2, 3]).slice(1, 2)
}
t("SimpleDelegator: forwards keyword args") {
  SimpleDelegator.new(DelTarget.new(1)).greet("bob", punct: "?")
}
t("SimpleDelegator: forwards rest and kwargs") {
  SimpleDelegator.new(DelTarget.new(1)).multi(1, 2, a: 3, b: 4)
}
t("SimpleDelegator: forwards block") {
  SimpleDelegator.new(DelTarget.new(1)).with_blk(5) { |v| v * 3 }
}
t("SimpleDelegator: forwards break from block") {
  SimpleDelegator.new([1, 2, 3]).each { |x| break :hit if x == 2 }
}
t("SimpleDelegator: does not forward private methods") {
  SimpleDelegator.new(DelTarget.new(1)).priv_m
}
t("SimpleDelegator: does not forward protected methods") {
  SimpleDelegator.new(DelTarget.new(1)).prot_m
}
t("SimpleDelegator: missing method raises NoMethodError") {
  SimpleDelegator.new([1]).no_such_method_xyz
}
t("SimpleDelegator: respond_to? true for target method") {
  SimpleDelegator.new([1]).respond_to?(:push)
}
t("SimpleDelegator: respond_to? false for private target method") {
  SimpleDelegator.new(DelTarget.new(1)).respond_to?(:priv_m)
}
t("SimpleDelegator: respond_to? false for missing") {
  SimpleDelegator.new([1]).respond_to?(:no_such_method_xyz)
}
t("SimpleDelegator: method returns callable Method") {
  SimpleDelegator.new([1, 2, 3]).method(:length).call
}
t("SimpleDelegator: public_method returns callable Method") {
  SimpleDelegator.new(DelTarget.new(1)).public_method(:greet).call("a", punct: ".")
}
t("SimpleDelegator: public_method rejects private") {
  SimpleDelegator.new(DelTarget.new(1)).public_method(:priv_m)
}
t("SimpleDelegator: == equal to target") {
  tgt = [1, 2]
  d = SimpleDelegator.new(tgt)
  [d == tgt, tgt == d]
}
t("SimpleDelegator: == equal to another delegator") {
  SimpleDelegator.new([1, 2]) == SimpleDelegator.new([1, 2])
}
t("SimpleDelegator: == not equal to different value") {
  SimpleDelegator.new([1, 2]) == [1, 3]
}
t("SimpleDelegator: eql? with target and delegator") {
  tgt = [1, 2]
  d = SimpleDelegator.new(tgt)
  [d.eql?(tgt), d.eql?(SimpleDelegator.new([1, 2]))]
}
t("SimpleDelegator: hash matches target") {
  tgt = [1, 2]
  SimpleDelegator.new(tgt).hash == tgt.hash
}
t("SimpleDelegator: != works") {
  [SimpleDelegator.new(1) != 2, SimpleDelegator.new(1) != 1]
}
t("SimpleDelegator: class is SimpleDelegator") {
  SimpleDelegator.new([1]).class
}
t("SimpleDelegator: is_a? SimpleDelegator not Array") {
  d = SimpleDelegator.new([1])
  [d.is_a?(SimpleDelegator), d.is_a?(Array)]
}
t("SimpleDelegator: dup duplicates target") {
  tgt = [1, 2]
  d = SimpleDelegator.new(tgt).dup
  d.push(3)
  [tgt, d.__getobj__]
}
t("SimpleDelegator: clone preserves frozen target") {
  d = SimpleDelegator.new([1].freeze).clone
  d.__getobj__.frozen?
}
t("SimpleDelegator: freeze freezes delegator") {
  d = SimpleDelegator.new([1]).freeze
  d.frozen?
}
t("SimpleDelegator: delegates to nil") {
  d = SimpleDelegator.new(nil)
  [d.nil?, d.to_s, d.inspect]
}
t("SimpleDelegator: delegates string mutation") {
  s = +"hi"
  d = SimpleDelegator.new(s)
  d << "!"
  s
}
t("SimpleDelegator: delegates hash [] and []=") {
  h = { a: 1 }
  d = SimpleDelegator.new(h)
  d[:b] = 2
  [d[:a], h[:b]]
}
t("SimpleDelegator: chained delegators") {
  SimpleDelegator.new(SimpleDelegator.new([10, 20])).sum
}
t("SimpleDelegator: subclass super calls target method") {
  SubSimple.new(DelTarget.new(1)).who
}
t("SimpleDelegator: methods includes target methods") {
  SimpleDelegator.new([1, 2]).methods.include?(:push)
}
t("SimpleDelegator: Marshal roundtrip") {
  d = SimpleDelegator.new([1, 2, 3])
  r = Marshal.load(Marshal.dump(d))
  [r.class, r.__getobj__]
}
t("SimpleDelegator: inspect delegates to target") {
  SimpleDelegator.new([1, 2]).inspect
}
t("SimpleDelegator: to_s delegates to target") {
  SimpleDelegator.new("abc").to_s
}
t("SimpleDelegator: send calls target method") {
  SimpleDelegator.new([1, 2]).send(:size)
}
t("SimpleDelegator: ! operator delegates") {
  [SimpleDelegator.new(false).!, SimpleDelegator.new(true).!]
}

# --- DelegateClass ---
t("DelegateClass: Array subclass forwards methods") {
  ArrDel.new([1, 2, 3]).sum_plus(4)
}
t("DelegateClass: super calls delegated method") {
  ArrDel.new([1, 2, 3]).size
}
t("DelegateClass: __getobj__ returns wrapped object") {
  a = [1, 2]
  ArrDel.new(a).__getobj__.equal?(a)
}
t("DelegateClass: __setobj__ replaces wrapped object") {
  d = ArrDel.new([1])
  d.__setobj__([1, 2, 3, 4])
  d.length
}
t("DelegateClass: respond_to? true for target method") {
  ArrDel.new([1]).respond_to?(:pop)
}
t("DelegateClass: respond_to? false for missing") {
  ArrDel.new([1]).respond_to?(:no_such_xyz)
}
t("DelegateClass: missing method raises NoMethodError") {
  ArrDel.new([1]).no_such_xyz
}
t("DelegateClass: forwards kwargs through super") {
  CustomDel.new(DelTarget.new(1)).greet("ann", punct: "!")
}
t("DelegateClass: == with target") {
  ArrDel.new([1, 2]) == [1, 2]
}
t("DelegateClass: hash matches target") {
  a = [1, 2]
  ArrDel.new(a).hash == a.hash
}
t("DelegateClass: dup copies wrapped object") {
  a = [1, 2]
  d = ArrDel.new(a).dup
  d.push(3)
  [a, d.__getobj__]
}
t("DelegateClass: clone preserves frozen state") {
  ArrDel.new([1]).freeze.clone.frozen?
}
t("DelegateClass: Marshal roundtrip") {
  d = ArrDel.new([5, 6])
  r = Marshal.load(Marshal.dump(d))
  [r.class, r.__getobj__]
}
t("DelegateClass: forwards block") {
  ArrDel.new([1, 2, 3]).map { |x| x * 2 }
}
t("DelegateClass: class is subclass") {
  ArrDel.new([1]).class
}
t("DelegateClass: is_a? Delegator") {
  ArrDel.new([1]).is_a?(Delegator)
}
t("DelegateClass: anonymous DelegateClass(String)") {
  c = Class.new(DelegateClass(String))
  c.new("hello").upcase
}

# --- Delegator abstract subclass ---
t("Delegator: manual subclass forwards methods") {
  ManualDel.new([10, 20, 30]).last
}
t("Delegator: manual subclass __setobj__") {
  d = ManualDel.new("abc")
  d.__setobj__("xyz")
  d.upcase
}
t("Delegator: manual subclass forwards kwargs") {
  ManualDel.new(DelTarget.new(1)).greet("joe", punct: "...")
}
t("Delegator: manual subclass forwards block") {
  ManualDel.new([1, 2, 3]).select(&:odd?)
}
t("Delegator: manual subclass == target") {
  ManualDel.new(42) == 42
}
t("Delegator: abstract __getobj__ raises NotImplementedError") {
  Delegator.new(1).foo
}
t("SimpleDelegator: equality with itself") {
  d = SimpleDelegator.new([1, 2])
  d == d
}
t("DelegateClass: send forwards method") {
  ArrDel.new([1, 2, 3]).send(:first)
}
