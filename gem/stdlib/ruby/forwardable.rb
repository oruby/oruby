module Forwardable
  VERSION = "1.3.3"
  FORWARDABLE_VERSION = VERSION

  @debug = nil
  class << self
    attr_accessor :debug
  end

  # A lambda (obj -> receiver) for an accessor, as MRI's Forwardable compiles
  # it: an instance variable, a method, a constant path, or else an
  # expression evaluated in the delegating object.
  def self.__oruby_accessor(accessor)
    case accessor
    when /\A@\w+\z/
      ->(obj) { obj.instance_variable_get(accessor) }
    when /\A(::)?[A-Z]\w*(::[A-Z]\w*)*\z/
      # MRI compiles it inside Forwardable: the class's own constants are not
      # in scope, so the path starts at Object.
      names = accessor.sub(/\A::/, "").split("::")
      ->(obj) { names.inject(Object) { |m, n| m.const_get(n) } }
    when /\A[a-z_]\w*[?!]?\z/
      sym = accessor.to_sym
      ->(obj) { obj.__send__(sym) }
    else
      ->(obj) { obj.instance_eval(accessor) }
    end
  end

  # Defines klass's method ali that calls method on get.(obj) (in Go on pure
  # for an instance variable: library_fast.go).
  def self.__def_forward(klass, ali, get, accessor, method)
    klass.define_method(ali) do |*args, **kw, &block|
      target = get.call(self)
      kw.empty? ? target.__send__(method, *args, &block) : target.__send__(method, *args, **kw, &block)
    end
  end

  def instance_delegate(hash)
    hash.each do |methods, accessor|
      unless methods.respond_to?(:each)
        def_instance_delegator(accessor, methods)
      else
        methods.each { |method| def_instance_delegator(accessor, method) }
      end
    end
  end

  def def_instance_delegators(accessor, *methods)
    methods.each do |method|
      next if method.to_s == "__send__" || method.to_s == "__id__"
      def_instance_delegator(accessor, method)
    end
  end

  def def_instance_delegator(accessor, method, ali = method)
    accessor = accessor.to_s
    method = method.to_sym
    ali = ali.to_sym
    get = Forwardable.__oruby_accessor(accessor)
    Forwardable.__def_forward(self, ali, get, accessor, method)
    ali
  end

  alias delegate instance_delegate
  alias def_delegators def_instance_delegators
  alias def_delegator def_instance_delegator
end

module SingleForwardable
  def single_delegate(hash)
    hash.each do |methods, accessor|
      unless methods.respond_to?(:each)
        def_single_delegator(accessor, methods)
      else
        methods.each { |method| def_single_delegator(accessor, method) }
      end
    end
  end

  def def_single_delegators(accessor, *methods)
    methods.each do |method|
      next if method.to_s == "__send__" || method.to_s == "__id__"
      def_single_delegator(accessor, method)
    end
  end

  def def_single_delegator(accessor, method, ali = method)
    accessor = accessor.to_s
    method = method.to_sym
    ali = ali.to_sym
    get = Forwardable.__oruby_accessor(accessor)
    define_singleton_method(ali) do |*args, **kw, &block|
      target = get.call(self)
      kw.empty? ? target.__send__(method, *args, &block) : target.__send__(method, *args, **kw, &block)
    end
    ali
  end

  alias delegate single_delegate
  alias def_delegators def_single_delegators
  alias def_delegator def_single_delegator
end
