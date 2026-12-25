# class: Module
module M1
  C1 = 1
  def m1 = :m1
end
module M2
  def m2 = :m2
end
class Base
  def who = :base
  def dup_m = :base_dup
end
class Sub < Base
  include M1
  attr_reader :r
  attr_writer :w
  attr_accessor :rw
  def initialize
    @r = 1
    @w = 2
    @rw = 3
  end
  def sub_m = :sub
end

t("<: subclass") { [Sub < Base, Base < Sub, Sub < Sub, Sub < String] }
t("<=: subclass") { [Sub <= Base, Sub <= Sub, Base <= Sub] }
t(">: superclass") { [Base > Sub, Sub > Base] }
t(">=: superclass") { [Base >= Sub, Sub >= Sub] }
t("<=>: order") { [Sub <=> Base, Sub <=> Sub, Base <=> Sub, Sub <=> String] }
t("==: equal") { [Sub == Sub, Sub == Base] }
t("===: instance") { [Base === Sub.new, Base === "x"] }

t("alias_method: basic") { c = Class.new { def a = 1; alias_method :b, :a }; c.new.b }
t("ancestors: basic") { Sub.ancestors.take(3) }
t("attr: basic") { c = Class.new { attr :x; def initialize = @x = 5 }; c.new.x }
t("attr_accessor: basic") { s = Sub.new; s.rw = 9; s.rw }
t("attr_reader: basic") { Sub.new.r }
t("attr_writer: basic") { s = Sub.new; s.w = 8; s.instance_variable_get(:@w) }

t("class_eval: block and string") { c = Class.new; c.class_eval { def f = 7 }; c.new.f }
t("class_exec: block") { c = Class.new; c.class_exec(4) { |n| define_method(:g) { n } }; c.new.g }
t("module_eval: block") { m = Module.new; m.module_eval { def h = 8 }; Class.new { include m }.new.h }
t("module_exec: block") { m = Module.new; m.module_exec(3) { |n| define_method(:k) { n } }; Class.new { include m }.new.k }

t("class_variable_set: basic") { c = Class.new; c.class_variable_set(:@@v, 42); c.class_variable_get(:@@v) }
t("class_variable_get: basic") { c = Class.new; c.class_variable_set(:@@v, 5); c.class_variable_get(:@@v) }
t("class_variable_defined?: basic") { c = Class.new; c.class_variable_set(:@@v, 1); [c.class_variable_defined?(:@@v), c.class_variable_defined?(:@@z)] }
t("class_variables: basic") { c = Class.new; c.class_variable_set(:@@v, 1); c.class_variables }
t("remove_class_variable: missing check") { c = Class.new; c.class_variable_set(:@@v, 1); c.remove_class_variable(:@@v) }

t("const_set: basic") { m = Module.new; m.const_set(:X, 9); m.const_get(:X) }
t("const_get: basic") { M1.const_get(:C1) }
t("const_defined?: basic") { [M1.const_defined?(:C1), M1.const_defined?(:NOPE)] }
t("const_missing: custom") { m = Module.new { def self.const_missing(n) = :"miss_#{n}" }; m::FOO }
t("const_source_location: basic") { M1.const_source_location(:C1)&.last }
t("constants: basic") { M1.constants }
t("deprecate_constant: basic") { m = Module.new; m.const_set(:OLD, 1); m.deprecate_constant(:OLD); m::OLD }
t("private_constant: basic") { m = Module.new; m.const_set(:PRIV, 1); m.private_constant(:PRIV); m::PRIV }
t("public_constant: missing check") { m = Module.new; m.const_set(:PUB, 1); m.private_constant(:PUB); m.public_constant(:PUB); m::PUB }

t("define_method: block") { c = Class.new; c.define_method(:dm) { |x| x * 2 }; c.new.dm(3) }
t("descendants: missing check") { Base.descendants.include?(Sub) }
t("freeze: basic") { m = Module.new; [m.freeze.frozen?, m.frozen?] }
t("include: basic") { c = Class.new { include M2 }; c.new.m2 }
t("include?: basic") { [Sub.include?(M1), Sub.include?(M2)] }
t("included_modules: missing check") { Sub.included_modules.include?(M1) }
t("prepend: order") { p_mod = Module.new { def who = [:prep, super] }; c = Class.new(Base) { prepend p_mod }; c.new.who }

t("inspect: named") { M1.inspect }
t("to_s: named") { M1.to_s }
t("name: named and anon") { [M1.name, Module.new.name] }
t("set_temporary_name: basic") { m = Module.new; m.set_temporary_name("TmpM"); m.name }
t("singleton_class?: basic") { [Sub.singleton_class?, Sub.singleton_class.singleton_class?] }

t("instance_method: bind") { Base.instance_method(:who).bind_call(Sub.new) }
t("public_instance_method: bind") { Base.public_instance_method(:who).bind_call(Sub.new) }
t("instance_methods: false") { Sub.instance_methods(false).include?(:sub_m) }
t("public_instance_methods: false") { Sub.public_instance_methods(false).include?(:sub_m) }
t("private_instance_methods: basic") { c = Class.new { private def pm = 1 }; c.private_instance_methods(false) }
t("protected_instance_methods: basic") { c = Class.new { protected def pr = 1 }; c.protected_instance_methods(false) }
t("method_defined?: basic") { [Sub.method_defined?(:sub_m), Sub.method_defined?(:nope)] }
t("public_method_defined?: basic") { c = Class.new { public def a = 1; private def b = 2 }; [c.public_method_defined?(:a), c.public_method_defined?(:b)] }
t("private_method_defined?: basic") { c = Class.new { private def b = 2 }; c.private_method_defined?(:b) }
t("protected_method_defined?: basic") { c = Class.new { protected def p = 3 }; c.protected_method_defined?(:p) }
t("private_class_method: basic") { c = Class.new { def self.cm = 1; private_class_method :cm }; c.respond_to?(:cm) }
t("public_class_method: basic") { c = Class.new { def self.cm = 1; private_class_method :cm; public_class_method :cm }; c.cm }
t("remove_method: restores super") { c = Class.new(Base) { def who = :sub; remove_method :who }; c.new.who }
t("undef_method: blocks super") { c = Class.new(Base) { undef_method :who }; c.new.who }
t("undefined_instance_methods: missing check") { c = Class.new(Base) { undef_method :who }; c.undefined_instance_methods }

# Missing Module checks
t("autoload: basic") { m = Module.new; m.autoload(:Z, "nope_z"); m.autoload?(:Z) }
t("autoload?: missing") { Module.new.autoload?(:NOPE) }
t("autoload_relative: missing check") { Module.new.respond_to?(:autoload_relative) }
t("nesting: missing check") { Module.nesting }
t("refinements: missing check") { Module.new.refinements }
t("used_modules: missing check") { Module.used_modules }
t("used_refinements: missing check") { Module.used_refinements }
