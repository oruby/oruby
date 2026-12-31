# Core methods beyond mruby's, for the pure runtime: those written in Ruby.
# The Go ones are core_more.go.

module Kernel
  # rb_cmperr for a <=> or a block that answered nil
  def self.__cmperr(a, b)
    desc = case b
    when nil, true, false, Symbol, Integer, Float then b.inspect
    else b.class
    end
    raise ArgumentError, "comparison of #{a.class} with #{desc} failed: comparator returned nil"
  end
end

module Enumerable
  def compact = reject { |x| x.nil? }

  # with a count: the first n of the sorted elements (no count: Go, or mruby's)
  def max(n = nil, &block)
    return __first_n(n, block ? sort(&block) : sort, true) if n
    best = nil
    none = true
    each do |*v|
      v = v.__svalue
      if none
        best = v
        none = false
      else
        c = block ? block.call(v, best) : v <=> best
        Kernel.__cmperr(v, best) if c.nil?
        best = v if c > 0
      end
    end
    best
  end

  def min(n = nil, &block)
    return __first_n(n, block ? sort(&block) : sort, false) if n
    best = nil
    none = true
    each do |*v|
      v = v.__svalue
      if none
        best = v
        none = false
      else
        c = block ? block.call(v, best) : v <=> best
        Kernel.__cmperr(v, best) if c.nil?
        best = v if c < 0
      end
    end
    best
  end

  def minmax(&block)
    lo = hi = nil
    none = true
    each do |*v|
      v = v.__svalue
      if none
        lo = hi = v
        none = false
      else
        c = block ? block.call(v, hi) : v <=> hi
        Kernel.__cmperr(v, hi) if c.nil?
        hi = v if c > 0
        c = block ? block.call(v, lo) : v <=> lo
        Kernel.__cmperr(v, lo) if c.nil?
        lo = v if c < 0
      end
    end
    [lo, hi]
  end

  def __first_n(n, sorted, last)
    n = Integer.__ensure(n)
    raise ArgumentError, "negative size (#{n})" if n < 0
    sorted.reverse! if last
    sorted.first(n)
  end

  def max_by(n = nil, &block)
    return to_enum(:max_by, *n) unless block
    return __first_n(n, sort_by(&block), true) if n
    best = key = nil
    none = true
    each do |*v|
      v = v.__svalue
      k = block.call(v)
      if none || (k <=> key) > 0
        best = v
        key = k
        none = false
      end
    end
    best
  end

  def min_by(n = nil, &block)
    return to_enum(:min_by, *n) unless block
    return __first_n(n, sort_by(&block), false) if n
    best = key = nil
    none = true
    each do |*v|
      v = v.__svalue
      k = block.call(v)
      if none || (k <=> key) < 0
        best = v
        key = k
        none = false
      end
    end
    best
  end

  def tally(into = nil)
    if into
      raise TypeError, "can't convert #{into.class} into Hash" unless Hash === into
      raise FrozenError.new("can't modify frozen Hash: #{into.inspect}", receiver: into) if into.frozen?
    else
      into = {}
    end
    each do |*v|
      v = v.__svalue
      into[v] = (into[v] || 0) + 1
    end
    into
  end

  def each_entry(*args, &block)
    return to_enum(:each_entry, *args) unless block
    each(*args) { |*v| block.call(v.__svalue) }
    self
  end

  # the arguments that are not Arrays one element at a time: they may be endless
  def zip(*args, &block)
    args = args.map do |a|
      if a.respond_to?(:to_ary)
        a.to_ary
      elsif a.respond_to?(:each)
        a.to_enum(:each)
      else
        raise TypeError, "wrong argument type #{a.class} (must respond to :each)"
      end
    end
    ended = {}
    out = block ? nil : []
    i = -1
    each do |*v|
      i += 1
      row = [v.__svalue]
      args.each_with_index do |a, at|
        row << if Array === a
          a[i]
        elsif ended[at]
          nil
        else
          begin
            a.next
          rescue StopIteration
            ended[at] = true
            nil
          end
        end
      end
      block ? block.call(row) : out << row
    end
    out
  end
end

module Comparable
  def <(other)
    c = self <=> other
    __cmp_failed(other) if c.nil?
    c < 0
  end

  def <=(other)
    c = self <=> other
    __cmp_failed(other) if c.nil?
    c <= 0
  end

  def >(other)
    c = self <=> other
    __cmp_failed(other) if c.nil?
    c > 0
  end

  def __cmp_failed(other, what = self) = Kernel.__cmperr(what, other)

  def ==(other)
    return true if equal?(other)
    c = self <=> other
    return false if c.nil?
    # as rb_cmpint: a result that is no Integer is compared with 0
    Integer === c ? c == 0 : !(c > 0 || c < 0)
  end

  def between?(min, max)
    c = self <=> min
    __cmp_failed(min) if c.nil?
    return false if c < 0
    c = self <=> max
    __cmp_failed(max) if c.nil?
    c <= 0
  end

  def clamp(min, max = (range = true; nil))
    if range
      raise TypeError, "wrong argument type #{min.nil? || min == true || min == false ? min.inspect : min.class} (expected Range)" unless Range === min
      max = min.end
      raise ArgumentError, "cannot clamp with an exclusive range" if !max.nil? && min.exclude_end?
      min = min.begin
    end
    if !min.nil? && !max.nil?
      c = min <=> max
      __cmp_failed(max, min) if c.nil?
      raise ArgumentError, "min argument must be less than or equal to max argument" if c > 0
    end
    unless min.nil?
      c = self <=> min
      __cmp_failed(min) if c.nil?
      return self if c == 0
      return min if c < 0
    end
    unless max.nil?
      c = self <=> max
      __cmp_failed(max) if c.nil?
      return max if c > 0
    end
    self
  end
end

class Array
  def dig(at, *rest)
    v = self[at]
    return v if rest.empty? || v.nil?
    raise TypeError, "#{v.class} does not have #dig method" unless v.respond_to?(:dig)
    v.dig(*rest)
  end
end

class Array
  # self[(1..).step(2)]. Port of: rb_arithmetic_sequence_beg_len_step
  def __aref_seq(seq)
    from = seq.begin
    to = seq.end
    step = seq.step
    from, to = to, from if step < 0
    from = from.nil? ? 0 : from < 0 ? from + size : from
    if to.nil?
      to = size - 1
    else
      to += size if to < 0
      to -= 1 if seq.exclude_end? && step > 0
      from += 1 if seq.exclude_end? && step < 0
    end
    if from < 0 || from > size || step.abs > 1 && to - from + 1 > size
      raise RangeError, "#{seq.inspect} out of range" if step.abs > 1
      return nil
    end
    out = to < from ? [] : self[from, to - from + 1]
    out.reverse! if step < 0
    i = -1
    step.abs == 1 ? out : out.select { (i += 1) % step.abs == 0 }
  end
end

class Hash
  def dig(at, *rest)
    v = self[at]
    return v if rest.empty? || v.nil?
    raise TypeError, "#{v.class} does not have #dig method" unless v.respond_to?(:dig)
    v.dig(*rest)
  end
end

class KeyError
  def initialize(message = nil, **opts)
    super(message)
    @receiver = opts[:receiver] if opts.key?(:receiver)
    @key = opts[:key] if opts.key?(:key)
  end

  def receiver
    raise ArgumentError, "no receiver is available" unless defined?(@receiver)
    @receiver
  end

  def key
    raise ArgumentError, "no key is available" unless defined?(@key)
    @key
  end
end

class FrozenError
  def initialize(message = nil, **opts)
    super(message)
    @receiver = opts[:receiver] if opts.key?(:receiver)
  end

  def receiver
    raise ArgumentError, "no receiver is available" unless defined?(@receiver)
    @receiver
  end
end

class Range
  alias __overlap? overlap?
  def overlap?(other)
    raise TypeError, "wrong argument type #{other.class} (expected Range)" unless Range === other
    __overlap?(other)
  end

  def max(n = nil, &block)
    b = self.begin
    e = self.end
    raise RangeError, "cannot get the maximum of endless range" if e.nil?
    raise RangeError, "cannot get the maximum of beginless range with custom comparison method" if b.nil? && (block || n)
    return super if block || n || exclude_end? && !(Numeric === e)
    if exclude_end?
      raise TypeError, "cannot exclude non Integer end value" unless Integer === e
      raise TypeError, "cannot exclude end value with non Integer begin value" unless b.nil? || Integer === b
    end
    unless b.nil?
      c = b <=> e
      return nil if c.nil? || c > 0 || c == 0 && exclude_end?
    end
    exclude_end? ? e - 1 : e
  end

  def min(n = nil, &block)
    b = self.begin
    e = self.end
    raise RangeError, "cannot get the minimum of beginless range" if b.nil?
    if e.nil?
      raise RangeError, "cannot get the minimum of endless range with custom comparison method" if block
      return n ? first(n) : b
    end
    return super if block
    return first(n) if n
    c = b <=> e
    return nil if c.nil? || c > 0 || c == 0 && exclude_end?
    b
  end

  def minmax(&block)
    return super if block
    [min, max]
  end

  def clamp(min, max = (range = true; nil))
    min, max = min.begin, min.end if range
    lo = self.begin
    hi = self.end
    Range.new(lo.nil? ? min : min.nil? ? lo : lo.clamp(min, max), hi.nil? ? max : max.nil? ? hi : hi.clamp(min, max), exclude_end?)
  end

  # Range#bsearch over Integers and Floats (as gem/core_ext's 39_enum_range.rb)
  def bsearch
    b = self.begin
    e = self.end
    unless (b.nil? || Integer === b || Float === b) && (e.nil? || Integer === e || Float === e) && !(b.nil? && e.nil?)
      raise TypeError, "can't do binary search for #{(b || e).class}"
    end
    return to_enum(:bsearch) unless block_given?
    float = Float === b || Float === e
    if float
      lo = b.nil? ? -Float::INFINITY : b.to_f
      hi = e.nil? ? Float::INFINITY : e.to_f
      return nil if lo.nan? || hi.nan?
      lo = Range.__float_ord(lo)
      hi = Range.__float_ord(hi)
      hi -= 1 if exclude_end?
    elsif b.nil? || e.nil?
      # find the open end: steps of twice the size from the closed one
      step = 1
      if e.nil?
        lo = b
        until (v = yield(lo + step)) == true || Numeric === v && v <= 0
          return lo + step if v == 0
          lo += step
          step *= 2
        end
        hi = lo + step
      else
        hi = exclude_end? ? e - 1 : e
        while (v = yield(hi - step)) == true || Numeric === v && v < 0
          hi -= step
          step *= 2
        end
        lo = hi - step
      end
    else
      lo = b
      hi = exclude_end? ? e - 1 : e
    end
    found = nil
    while lo <= hi
      mid = (lo + hi) >> 1
      val = float ? Range.__ord_float(mid) : mid
      case v = yield(val)
      when true
        found = val
        hi = mid - 1
      when false, nil
        lo = mid + 1
      when Numeric
        return val if v == 0
        v < 0 ? hi = mid - 1 : lo = mid + 1
      else
        raise TypeError, "wrong argument type #{v.class} (must be numeric, true, false or nil)"
      end
    end
    found
  end
end

class Enumerator
  # Enumerator.produce(initial = first call's value, size: Infinity) { |prev| next }
  def self.produce(*init, size: Float::INFINITY, &block)
    raise ArgumentError, "no block given" unless block
    raise ArgumentError, "wrong number of arguments (given #{init.size}, expected 0..1)" if init.size > 1
    Enumerator.new(size) do |y|
      begin
        v = init.empty? ? block.call : init[0]
        while true
          y << v
          v = block.call(v)
        end
      rescue StopIteration
      end
    end
  end

  # Enumerator.product(*enums): each combination, the last enum the fastest
  def self.product(*enums, &block)
    walk = nil
    walk = lambda do |at, row, out|
      if at == enums.size
        out.call(row.dup)
      else
        enums[at].each_entry { |x| walk.call(at + 1, row + [x], out) }
      end
    end
    size = lambda do
      enums.inject(1) do |n, e|
        s = e.respond_to?(:size) ? e.size : nil
        break nil unless s
        n * s
      end
    end
    all = Enumerator.new(size) { |y| walk.call(0, [], ->(row) { y << row }) }
    return all unless block
    all.each(&block)
    all
  end
end

class ThreadGroup
  Default = new

  def add(thread)
    raise TypeError, "wrong argument type #{thread.class} (expected VM/thread)" unless Thread === thread
    raise ThreadError, "can't move to the enclosed thread group" if enclosed?
    old = thread.group
    raise ThreadError, "can't move from the enclosed thread group" if old&.enclosed?
    thread.__send__(:__group=, self)
    self
  end

  def list = Thread.list.select { |t| t.group.equal?(self) }

  def enclose
    @__enclosed = true
    self
  end

  def enclosed? = @__enclosed ? true : false
end

class Thread
  def group = @__group || ThreadGroup::Default

  private def __group=(g)
    @__group = g
  end

  def fetch(key, *default)
    warn("block supersedes default value argument", uplevel: 1) if block_given? && !default.empty?
    return self[key] if key?(key)
    return yield(key) if block_given?
    Kernel.raise KeyError.new("key not found: #{key.inspect}", receiver: self, key: key) if default.empty?
    default[0]
  end

  # kept, without an effect: pure's threads all have the same priority
  def priority = @__priority || 0
  def priority=(n)
    @__priority = n.clamp(-3, 3)
  end

  def stop?
    s = status
    !s || s == "sleep"
  end
end

class Mutex
  def sleep(timeout = nil)
    unlock
    begin
      timeout.nil? ? Kernel.sleep : Kernel.sleep(timeout)
      nil
    ensure
      lock
    end
  end
end

class String
  # with a String (gem/regexp's takes a Regexp first)
  def byterindex(sub, pos = bytesize)
    sub = ::Kernel.__implicit(sub, String) unless String === sub || Regexp === sub
    pos = Integer.__ensure(pos)
    pos += bytesize if pos < 0
    return nil if pos < 0
    raise IndexError, "offset #{pos} does not land on character boundary" if pos < bytesize && byteslice(pos, 1).getbyte(0) & 0xc0 == 0x80 && valid_encoding? && !ascii_only?
    n = sub.bytesize
    pos = bytesize - n if pos > bytesize - n
    while pos >= 0
      return pos if byteslice(pos, n) == sub
      pos -= 1
    end
    nil
  end
end

class NoMethodError
  def initialize(message = nil, name = nil, args = nil, private_call = false, **opts)
    @args = args
    @private_call = private_call
    super(message, name, **opts)
  end

  def private_call? = @private_call ? true : false
end

class Proc
  def <<(other)
    raise TypeError, "callable object is expected" unless other.respond_to?(:call)
    ->(*args, **opts, &block) { call(other.call(*args, **opts, &block)) }
  end

  def >>(other)
    raise TypeError, "callable object is expected" unless other.respond_to?(:call)
    ->(*args, **opts, &block) { other.call(call(*args, **opts, &block)) }
  end
end

# the methods of Enumerable that give an Enumerator give a Lazy here
class Enumerator::Lazy
  def each_slice(n, &block) = block ? super : super.lazy
  def each_cons(n, &block) = block ? super : super.lazy
  def each_entry(*args, &block) = block ? super : super.lazy
  def each_with_object(memo, &block) = block ? super : super.lazy
  def with_object(memo, &block) = block ? each_with_object(memo, &block) : super.lazy
  def chunk(&block) = super.lazy
  def chunk_while(&block) = super.lazy
  def slice_when(&block) = super.lazy
  def slice_before(*args, &block) = super.lazy
  def slice_after(*args, &block) = super.lazy
end

# mruby's own take only an Array, a String or a Hash: MRI converts
class Array
  def transpose
    return [] if empty?
    n = nil
    each do |r|
      return map { |x| ::Kernel.__implicit(x, Array) }.transpose unless Array === r
      n ||= r.size
      raise IndexError, "element size differs (#{r.size} should be #{n})" if r.size != n
    end
    Array.new(n) { |i| map { |r| r[i] } }
  end
end

class String
  alias __upto upto
  def upto(max, exclusive = false, &block)
    return to_enum(:upto, max, exclusive) unless block
    __upto(String === max ? max : ::Kernel.__implicit(max, String), exclusive, &block)
  end
end

class Hash
  alias __lt <
  alias __le <=
  alias __gt >
  alias __ge >=
  def <(other) = __lt(Hash === other ? other : ::Kernel.__implicit(other, Hash))
  def <=(other) = __le(Hash === other ? other : ::Kernel.__implicit(other, Hash))
  def >(other) = __gt(Hash === other ? other : ::Kernel.__implicit(other, Hash))
  def >=(other) = __ge(Hash === other ? other : ::Kernel.__implicit(other, Hash))
end
