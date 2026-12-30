class Ractor
  class Error < StandardError; end
  class IsolationError < Error; end
  class MovedError < Error; end
  class UnsafeError < Error; end
  class ClosedError < StopIteration; end

  class RemoteError < Error
    attr_reader :ractor
  end

  ORUBY_UNDEFINED__ = Object.new.freeze

  class << self
    def new(*args, name: nil, &block)
      raise ArgumentError, "must be called with a block" unless block
      __oruby_new(name, args, &block)
    end

    alias recv receive

    def yield(obj, move: false)
      __oruby_yield(obj, move ? true : false)
    end

    def make_shareable(obj, copy: false)
      __oruby_make_shareable(obj, copy ? true : false)
    end

    # Ruby 4.0's shareable Proc and lambda (Rails defines constants with
    # them). MRI gives the copy self: as its receiver; here the block keeps
    # its own (no Ractor runs Ruby in parallel with another), which
    # define_method rebinds as on MRI. A self: that is not shareable is an
    # error, as there.
    def shareable_proc(**kw, &block)
      __oruby_shareable(kw, block, false)
    end

    def shareable_lambda(**kw, &block)
      __oruby_shareable(kw, block, true)
    end

    private def __oruby_shareable(kw, block, lambda)
      unknown = kw.keys - [:self]
      raise ArgumentError, "unknown keyword#{"s" if unknown.size > 1}: #{unknown.map(&:inspect).join(", ")}" unless unknown.empty?
      raise ArgumentError, "tried to create Proc object without a block" unless block
      recv = kw[:self]
      raise IsolationError, "self should be shareable: #{recv.inspect}" unless shareable?(recv)
      return block if block.lambda? == lambda
      lambda ? Kernel.send(:lambda, &block) : proc { |*a, **k, &b| block.call(*a, **k, &b) }
    end

    def select(*ractors, yield_value: Ractor::ORUBY_UNDEFINED__, move: false)
      if yield_value.equal?(Ractor::ORUBY_UNDEFINED__)
        __oruby_select(ractors, false, nil, move ? true : false)
      else
        __oruby_select(ractors, true, yield_value, move ? true : false)
      end
    end

    def [](key)
      current[key]
    end

    def []=(key, val)
      current[key] = val
    end

    def store_if_absent(key)
      raise LocalJumpError, "no block given" unless block_given?
      locals = __oruby_locals
      return locals[key] if locals.key?(key)
      locals[key] = yield
    end
  end

  def alive? = __oruby_status != "terminated"

  def send(obj, move: false)
    __oruby_send(obj, move ? true : false)
  end
  alias << send

  def [](key)
    raise IsolationError, "can not access Ractor-local storage of another Ractor" unless self == Ractor.current
    Ractor.__oruby_locals[key]
  end

  def []=(key, val)
    raise IsolationError, "can not access Ractor-local storage of another Ractor" unless self == Ractor.current
    Ractor.__oruby_locals[key] = val
  end

  def inspect
    n = name
    n_str = n ? " #{n}" : ""
    "#<Ractor:##{__oruby_id}#{n_str} #{__oruby_status}>"
  end
  alias to_s inspect

  class Port
    def send(obj, move: false)
      __oruby_send(obj, move ? true : false)
    end
    alias << send

    def initialize_copy(_) = raise(TypeError, "allocator undefined for Ractor::Port")

    def inspect
      "#<Ractor::Port:##{__oruby_id}#{closed? ? ' closed' : ''}>"
    end
    alias to_s inspect
  end
end
