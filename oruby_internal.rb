class SystemExit < Exception
  attr_reader :status
  def initialize(status = 0, msg = "SystemExit")
    if status == true
      @status = 0
    elsif status == false
      @status = 1
    elsif status.is_a?(Numeric)
      @status = status.to_i
    elsif status.is_a?(String)
      @status = 0
      msg = status
    else
      @status = 0
    end
    super(msg)
  end
  def success?
    @status == 0
  end
end

class FrozenError < RuntimeError
  attr_accessor :receiver
  def initialize(msg = nil, receiver: nil)
    @receiver = receiver
    super(msg)
  end
end

# Runtime support for the source rewrites in prism.go (constructs mruby's
# code generator rejects); singleton methods, so Kernel's instance methods
# stay as in MRI
module Kernel
  class << self
    def __oruby_alias__(scope, new_name, old_name)
      target = Module === scope ? scope : scope.class
      target.__send__(:alias_method, new_name, old_name)
      nil
    end

    def __oruby_undef__(scope, *names)
      target = Module === scope ? scope : scope.class
      names.each { |n| target.__send__(:undef_method, n) }
      nil
    end

    # flip-flop condition: the state is kept per site, the operands are
    # evaluated only when MRI evaluates them
    def __oruby_ff__(id, exclusive, left, right)
      st = (@__oruby_ff ||= {})
      if st[id]
        st[id] = false if right.call
        true
      elsif left.call
        st[id] = true
        st[id] = false if !exclusive && right.call
        true
      else
        false
      end
    end

    def __oruby_gv_cname(o)
      o.nil? ? "nil" : (o == true || o == false) ? o.to_s : ::Kernel.instance_method(:class).bind_call(o).to_s
    end

    # the value a special global variable stores, as MRI's setter checks and
    # converts it (go-mrb.c's virtual globals call this on every assignment)
    def __oruby_gvcheck(name, v)
      # self-contained: a state without core_ext has the checks too
      cname = method(:__oruby_gv_cname)
      case name
      when :"$/", :"$-0", :"$\\", :"$,"
        raise TypeError, "value of #{name} must be String" unless v.nil? || String === v
        warn "warning: non-nil '#{name}' is deprecated", category: :deprecated if !v.nil? && defined?(Warning) && Warning[:deprecated]
        # a new frozen String, of String itself and without ivars, as MRI's
        v = ::String.new(v).freeze if (name == :"$/" || name == :"$-0") && String === v && !(v.frozen? && v.instance_of?(::String))
      when :"$;", :"$-F"
        raise TypeError, "value of #{name} must be String or Regexp" unless v.nil? || String === v || (defined?(Regexp) && Regexp === v)
        warn "warning: non-nil '#{name}' is deprecated", category: :deprecated if !v.nil? && defined?(Warning) && Warning[:deprecated]
      when :"$."
        unless Integer === v
          if Float === v
            v = v.to_i
          elsif !v.nil? && v.respond_to?(:to_int)
            r = v.to_int
            raise TypeError, "can't convert #{cname.(v)} into Integer (#{cname.(v)}#to_int gives #{cname.(r)})" unless Integer === r
            v = r
          else
            raise TypeError, "no implicit conversion of #{cname.(v)} into Integer"
          end
        end
      when :"$stdout", :"$stderr", :"$>"
        raise TypeError, "#{name} must have write method, #{::Kernel.instance_method(:class).bind_call(v)} given" unless v.respond_to?(:write)
      when :"$VERBOSE", :"$-v", :"$-w"
        v = v.nil? ? nil : (v ? true : false)
      when :"$~"
        unless v.nil? || (defined?(MatchData) && MatchData === v)
          raise TypeError, "wrong argument type #{cname.(v)} (expected MatchData)"
        end
      when :"$0", :"$PROGRAM_NAME"
        unless String === v
          raise TypeError, "no implicit conversion of #{cname.(v)} into String" unless !v.nil? && v.respond_to?(:to_str)
          v = v.to_str
        end
      when :"$@"
        raise ArgumentError, "$! not set" if $!.nil?
        $!.set_backtrace(v)
      end
      v
    end

    # the computed globals: $@ is the backtrace of $!
    def __oruby_gvget(name)
      $!&.backtrace if name == :"$@"
    end

    # $! = v and the other read-only globals (prism.go rewrites the assignment)
    def __oruby_gv_readonly(name, _value)
      raise NameError.new("#{name} is a read-only variable", name.to_sym)
    end

    # trace_var hooks for name, most recent first, with the assigned value
    def __oruby_trace_fire(name, v)
      hooks = @__oruby_trace_var && @__oruby_trace_var[name]
      return unless hooks
      hooks.each { |h| String === h ? ::Kernel.eval(h, ::TOPLEVEL_BINDING) : h.call(v) }
    end

    # a, b = obj: the single value as MRI's multiple assignment takes it
    # (the value is kept per site for __oruby_masgn, the expression's value)
    def __oruby_to_ary(site, obj)
      (@__oruby_masgn ||= {})[site] = obj
      return obj if Array === obj
      return [obj] unless ::Kernel.__responds?(obj, :to_ary)
      a = obj.__send__(:to_ary)
      return [obj] if a.nil?
      return a if Array === a
      c = ::Kernel.__cname(obj)
      raise TypeError, "can't convert #{c} into Array (#{c}#to_ary gives #{::Kernel.__cname(a)})"
    end

    # a nested target's value, as MRI destructures it: an Array, by #to_ary,
    # or the object itself as the only element
    def __oruby_ary_of(obj)
      return obj if Array === obj
      return [obj] unless ::Kernel.__responds?(obj, :to_ary)
      a = obj.__send__(:to_ary)
      return [obj] if a.nil?
      return a if Array === a
      c = ::Kernel.__cname(obj)
      raise TypeError, "can't convert #{c} into Array (#{c}#to_ary gives #{::Kernel.__cname(a)})"
    end

    # class expr::Foo (ORB_CLASS_BASE): the base a class or module is
    # defined in, which mruby would take nil for none
    def __oruby_class_base(base)
      return base if Module === base
      shown = begin
                base.inspect
              rescue NoMethodError
                ::Kernel.instance_method(:inspect).bind_call(base)
              end
      raise TypeError, "#{shown} is not a class/module"
    end

    # lambda(&x) (ORB_LAMBDA_BLOCK_ARG): MRI takes a lambda only from a
    # literal block; other objects go on to their #to_proc
    def __oruby_lambda_arg(x)
      raise ArgumentError, "the lambda method requires a literal block" if Proc === x && !x.lambda?
      x
    end

    # super with implicit arguments outside a def (ORB_ZSUPER_NODEF): meth
    # is the __method__ of the block it was written in
    def __oruby_zsuper(meth)
      if meth
        raise RuntimeError, "implicit argument passing of super from method defined by define_method() is not supported. Specify all arguments explicitly."
      end
      raise NoMethodError, "super called outside of method"
    end

    # [**h]: the Hash as the element, none when it is empty
    def __oruby_kwsplat_ary(h)
      h.empty? ? [] : [h]
    end

    # **obj: a Hash as is, nil as no keywords, anything else by #to_hash
    def __oruby_kwsplat(obj)
      return obj if Hash === obj
      return {} if nil.equal?(obj) # a BasicObject has no #nil?
      c = ::Kernel.__cname(obj)
      raise TypeError, "no implicit conversion of #{c} into Hash" unless ::Kernel.__responds?(obj, :to_hash)
      h = obj.__send__(:to_hash)
      return h if Hash === h
      raise TypeError, "can't convert #{c} into Hash (#{c}#to_hash gives #{::Kernel.__cname(h)})"
    end

    def __oruby_masgn(site, _)
      @__oruby_masgn.delete(site)
    end

    # END { ... }: registered once per site, the first time it is reached
    def __oruby_end__(id, &block)
      st = (@__oruby_end ||= {})
      return nil if st[id]
      st[id] = true
      at_exit(&block)
      nil
    end

    # A::B ||= v, A::B &&= v, A::B op= v
    def __oruby_cpath_or__(mod, name)
      if mod.const_defined?(name) && (v = mod.const_get(name))
        v
      else
        mod.const_set(name, yield)
      end
    end

    def __oruby_cpath_and__(mod, name)
      v = mod.const_get(name)
      v ? mod.const_set(name, yield) : v
    end

    def __oruby_cpath_op__(mod, name, op)
      mod.const_set(name, mod.const_get(name).__send__(op, yield))
    end

  end
end
