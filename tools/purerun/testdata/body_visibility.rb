# methods made by define_method and attr_* take the default visibility of the
# class body that calls them, and are public when a method called there does it
class V
  private
  attr_reader :q
  attr_accessor "r", :s
  define_method(:a) { 1 }
  def b = 2
  begin
    attr_reader 1
  rescue TypeError
  end
  def self.macro(name) = define_method(name) { 1 }
  def self.reader(name) = attr_reader(name)
  macro :from_macro
  reader :from_reader
  protected
  define_method(:c) { 1 }
  attr_writer :w
  public
  define_method(:d) { 1 }
  private
  class << self
    define_method(:s1) { 1 }
    private
    define_method(:s2) { 1 }
    attr_reader :s3
  end
  define_method(:e) { 1 }
end
t("private") { V.private_instance_methods(false).sort }
t("protected") { V.protected_instance_methods(false).sort }
t("public") { V.public_instance_methods(false).sort }
t("singleton private") { V.singleton_class.private_instance_methods(false).sort }
t("singleton public") { V.singleton_class.public_instance_methods(false).sort }
module MF
  module_function
  define_method(:w) { 1 }
  attr_reader :x
  def z = 1
end
t("module_function") { [MF.singleton_methods.sort, MF.private_instance_methods.sort] }
class V
  define_method(:again) { 1 }
end
t("a new body is public") { V.public_method_defined?(:again) }
