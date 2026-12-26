# Enumerable and Enumerator methods for the pure runtime, which has no
# mruby-enumerator mrblib (its Enumerator is Go): the chunking methods (chunk
# follows mruby-enumerator with MRI's rules; the others are gem/core_ext's
# 39_enum_range.rb MRI-compatible versions) and Enumerator::Chain.

module Enumerable
  def chunk(&block)
    return to_enum(:chunk) unless block
    enum = self
    Enumerator.new do |y|
      last_value, arr = nil, []
      enum.each_entry do |element|
        value = block.call(element)
        if value.equal?(:_alone)
          y.yield [last_value, arr] if arr.size > 0
          y.yield [value, [element]]
          last_value, arr = nil, []
        elsif value.nil? || value.equal?(:_separator)
          y.yield [last_value, arr] if arr.size > 0
          last_value, arr = nil, []
        elsif arr.size > 0 && last_value == value
          arr << element
        else
          if Symbol === value && value.to_s[0] == '_'
            raise RuntimeError, "symbols beginning with an underscore are reserved"
          end
          y.yield [last_value, arr] if arr.size > 0
          last_value, arr = value, [element]
        end
      end
      y.yield [last_value, arr] if arr.size > 0
    end
  end

  def chunk_while(&block)
    raise ArgumentError, "tried to create Proc object without a block" unless block
    enum = self
    Enumerator.new do |y|
      chunk = nil
      prev = nil
      enum.each_entry do |elem|
        if chunk.nil?
          chunk = [elem]
        elsif block.call(prev, elem)
          chunk << elem
        else
          y << chunk
          chunk = [elem]
        end
        prev = elem
      end
      y << chunk if chunk
    end
  end

  def slice_before(*args, &block)
    if block
      raise ArgumentError, "wrong number of arguments (given #{args.size}, expected 0)" unless args.empty?
      Enumerator.new do |y|
        chunk = nil
        each_entry do |elem|
          if block.call(elem)
            y << chunk if chunk
            chunk = [elem]
          else
            (chunk ||= []) << elem
          end
        end
        y << chunk if chunk
      end
    else
      raise ArgumentError, "wrong number of arguments (given #{args.size}, expected 1)" unless args.size == 1
      pat = args[0]
      Enumerator.new do |y|
        chunk = nil
        each_entry do |elem|
          if pat === elem
            y << chunk if chunk
            chunk = [elem]
          else
            (chunk ||= []) << elem
          end
        end
        y << chunk if chunk
      end
    end
  end

  def slice_after(*args, &block)
    if block
      raise ArgumentError, "wrong number of arguments (given #{args.size}, expected 0)" unless args.empty?
      Enumerator.new do |y|
        chunk = nil
        each_entry do |elem|
          (chunk ||= []) << elem
          if block.call(elem)
            y << chunk
            chunk = nil
          end
        end
        y << chunk if chunk
      end
    else
      raise ArgumentError, "wrong number of arguments (given #{args.size}, expected 1)" unless args.size == 1
      pat = args[0]
      Enumerator.new do |y|
        chunk = nil
        each_entry do |elem|
          (chunk ||= []) << elem
          if pat === elem
            y << chunk
            chunk = nil
          end
        end
        y << chunk if chunk
      end
    end
  end

  def slice_when(&block)
    raise ArgumentError, "tried to create Proc object without a block" unless block
    Enumerator.new do |y|
      chunk = nil
      prev = nil
      has_prev = false
      each_entry do |elem|
        if has_prev
          if block.call(prev, elem)
            y << chunk
            chunk = [elem]
          else
            chunk << elem
          end
        else
          chunk = [elem]
          has_prev = true
        end
        prev = elem
      end
      y << chunk if chunk
    end
  end
end

class StopIteration
  # the return value of the iteration that ended (Enumerator#next)
  attr_accessor :result
end

class Enumerator
  # External iteration, after mruby-enumerator's: a Fiber runs #each and
  # hands over each element's yielded values.
  def next
    vs = next_values
    vs.size <= 1 ? vs[0] : vs
  end

  def next_values
    if @__lookahead
      vs = @__lookahead
      @__lookahead = nil
      return vs
    end
    raise @__stop_exc if @__stop_exc
    if !@__fib || !@__fib.alive?
      @__fib = Fiber.new do
        result = each do |*args|
          Fiber.yield args
          feed, @__feedvalue = @__feedvalue, nil
          feed
        end
        @__stop_exc = StopIteration.new("iteration reached an end")
        @__stop_exc.result = result
        Fiber.yield nil
      end
    end
    vs = @__fib.resume
    if @__stop_exc
      @__fib = nil
      @__lookahead = nil
      @__feedvalue = nil
      raise @__stop_exc
    end
    vs
  end

  def peek
    vs = peek_values
    vs.size <= 1 ? vs[0] : vs
  end

  def peek_values
    @__lookahead = next_values if @__lookahead.nil?
    @__lookahead.dup
  end

  def feed(value)
    raise TypeError, "feed value already set" if @__feedvalue
    @__feedvalue = value
    nil
  end

  def rewind
    __rewind_receiver
    @__fib = nil
    @__lookahead = nil
    @__feedvalue = nil
    @__stop_exc = nil
    self
  end

  # Enumerator::Chain as MRI's (enumerator.c enum_chain): each enumerable in
  # turn.
  class Chain < Enumerator
    def initialize(*enums)
      @__enums = enums.freeze
      super() do |y|
        @__enums.each { |e| e.each { |*v| y.yield(*v) } }
      end
    end

    def size
      total = 0
      @__enums.each do |e|
        n = e.respond_to?(:size) ? e.size : nil
        return n if n.nil? || (n.is_a?(Float) && n.infinite?)
        total += n
      end
      total
    end

    def +(other)
      Chain.new(self, other)
    end

    def inspect
      "#<Enumerator::Chain: [#{@__enums.map(&:inspect).join(", ")}]>"
    end

    undef next, next_values, peek, peek_values, feed
  end

  def +(other)
    Chain.new(self, other)
  end
end

module Enumerable
  def chain(*enums)
    Enumerator::Chain.new(self, *enums)
  end
end
