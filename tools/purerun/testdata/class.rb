# class: Class
class CBase; def initialize(x) = @x = x; def x = @x; end
class CSub < CBase; end

t("allocate: skips initialize") { o = CBase.allocate; [o.class, o.x] }
t("attached_object: singleton class") { o = CBase.new(1); o.singleton_class.attached_object.equal?(o) }
t("new: calls initialize") { CBase.new(42).x }
t("subclasses: direct") { CBase.subclasses }
t("superclass: basic") { [CSub.superclass, BasicObject.superclass] }
