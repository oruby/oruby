# Methods new in Ruby 4.1. Both runtimes load this file; the rest of core_ext,
# but for 12_argf.rb and 32_io_buffer.rb, is standalone's only.

# Ruby 4.1's bit access: bit i is in byte i / 8, LSB first unless
# lsb_first: false. A region of bits is read and written as one Integer.
# Port of: string.c (bit_region and the String#bit_* methods).
class String
  def __oruby_lsb(lsb_first)
    return lsb_first if lsb_first == true || lsb_first == false
    raise ArgumentError, "expected true or false as lsb_first: #{lsb_first.inspect}"
  end

  def __oruby_bit_argc(n, min, max)
    return if n >= min && n <= max
    raise ArgumentError, "wrong number of arguments (given #{n}, expected #{min == max ? min : "#{min}..#{max}"})"
  end

  # [first bit, count (nil for a single bit), what an error calls it]
  def __oruby_bit_region(args)
    a = args[0]
    if Range === a
      raise ArgumentError, "bit length not allowed with a Range" if args.size > 1
      first = a.begin.nil? ? 0 : Kernel.__to_int(a.begin)
      last = a.end.nil? ? nil : Kernel.__to_int(a.end)
      name = "bit range"
      big = first.bit_length > 63 || (last && last.bit_length > 63)
      name += " #{a.inspect}" if !big && (a.begin.nil? || Integer === a.begin) && (a.end.nil? || Integer === a.end)
      raise IndexError, "#{name} out of string" if first < 0 || (last && last < 0)
      raise ArgumentError, "bit range out of representable range" if big
      last = last ? (a.exclude_end? ? last : last + 1) : bytesize * 8
      return [first, last > first ? last - first : 0, name]
    end
    first = Kernel.__to_int(a)
    count = Kernel.__to_int(args[1]) if args.size > 1
    raise IndexError, "bit offset#{" #{first}" if first.bit_length < 64} out of string" if first < 0
    raise ArgumentError, "bit offset out of representable range" if first.bit_length > 64
    if count
      raise ArgumentError, "negative bit length#{" #{count}" if count.bit_length < 64}" if count < 0
      raise ArgumentError, "bit length out of representable range" if count.bit_length > 64
    end
    [first, count, nil]
  end

  # the region as an Integer: its first bit is the lowest one, with
  # lsb_first: false the highest
  def __oruby_bits_read(first, count, lsb)
    return 0 if count == 0
    from = first >> 3
    bytes = byteslice(from, ((first + count + 7) >> 3) - from).b
    shift = first & 7
    if lsb
      bytes = bytes.reverse
    else
      shift = bytes.bytesize * 8 - shift - count
    end
    (bytes.unpack1("H*").to_i(16) >> shift) & ((1 << count) - 1)
  end

  def __oruby_bits_write(first, count, lsb, value)
    return self if count == 0
    from = first >> 3
    size = ((first + count + 7) >> 3) - from
    shift = lsb ? first & 7 : size * 8 - (first & 7) - count
    all = __oruby_bits_read(from * 8, size * 8, lsb)
    all = (all & ~(((1 << count) - 1) << shift)) | (value << shift)
    bytes = [all.to_s(16).rjust(size * 2, "0")].pack("H*")
    i = lsb ? from + size - 1 : from
    bytes.each_byte do |x|
      setbyte(i, x)
      i += lsb ? -1 : 1
    end
    self
  end

  # the count of a region that has to be within the String
  def __oruby_bit_bounds(first, count, name)
    raise FrozenError.new("can't modify frozen String: #{inspect}", receiver: self) if frozen?
    total = bytesize * 8
    return count || 1 if first + (count || 1) <= total
    raise IndexError, "#{name} out of string" if name
    raise IndexError, "bit offset #{first} out of string" if count.nil? || first > total
    raise IndexError, "bit offset #{first} with length #{count} out of string"
  end

  def __oruby_bit_change(args, lsb_first)
    lsb = __oruby_lsb(lsb_first)
    __oruby_bit_argc(args.size, 1, 2)
    first, count, name = __oruby_bit_region(args)
    count = __oruby_bit_bounds(first, count, name)
    mask = (1 << count) - 1
    __oruby_bits_write(first, count, lsb, yield(__oruby_bits_read(first, count, lsb), mask))
  end
  private :__oruby_lsb, :__oruby_bit_argc, :__oruby_bit_region, :__oruby_bits_read, :__oruby_bits_write,
          :__oruby_bit_bounds, :__oruby_bit_change

  def bit_get(*args, lsb_first: true)
    lsb = __oruby_lsb(lsb_first)
    __oruby_bit_argc(args.size, 1, 2)
    first, count, = __oruby_bit_region(args)
    return nil if first + (count || 1) > bytesize * 8
    return __oruby_bits_read(first, count, lsb) if count
    getbyte(first >> 3)[lsb ? first & 7 : 7 - (first & 7)]
  end

  def bit_set?(*args, lsb_first: true)
    lsb = __oruby_lsb(lsb_first)
    __oruby_bit_argc(args.size, 1, 1)
    first = Kernel.__to_int(args[0])
    v = bit_get(first, lsb_first: lsb)
    v.nil? ? nil : v == 1
  end

  def bit_set(*args, lsb_first: true)
    __oruby_bit_change(args, lsb_first) { |_, mask| mask }
  end

  def bit_clear(*args, lsb_first: true)
    __oruby_bit_change(args, lsb_first) { 0 }
  end

  def bit_flip(*args, lsb_first: true)
    __oruby_bit_change(args, lsb_first) { |v, mask| v ^ mask }
  end

  def bit_put(*args, lsb_first: true)
    lsb = __oruby_lsb(lsb_first)
    __oruby_bit_argc(args.size, 2, 3)
    value = args.pop
    first, count, name = __oruby_bit_region(args)
    value = Kernel.__to_int(value)
    count = __oruby_bit_bounds(first, count, name)
    if value < 0 || value.bit_length > count
      raise RangeError, "#{value.bit_length > 63 ? "bignum" : value} out of #{count}-bit range"
    end
    __oruby_bits_write(first, count, lsb, value)
  end

  def bit_count(*args, lsb_first: true)
    lsb = __oruby_lsb(lsb_first)
    __oruby_bit_argc(args.size, 0, 2)
    if args.empty?
      first, count = 0, bytesize * 8
    else
      raise ArgumentError, "no bit length given" if args.size == 1 && !(Range === args[0])
      first, count = __oruby_bit_region(args)
      rest = bytesize * 8 - first
      return 0 if rest <= 0
      count = rest if count > rest
    end
    __oruby_bits_read(first, count, lsb).to_s(2).count("1")
  end

  def bit_index(*args, lsb_first: true)
    lsb = __oruby_lsb(lsb_first)
    __oruby_bit_argc(args.size, 1, 3)
    bit = Kernel.__to_int(args.shift)
    unless bit == 0 || bit == 1
      raise ArgumentError, "expected 0 or 1 as bit#{": #{bit}" if bit.bit_length <= 63}"
    end
    first, count = args.empty? ? [0, nil] : __oruby_bit_region(args)
    rest = bytesize * 8 - first
    return nil if rest <= 0
    stop = first + (count.nil? || count > rest ? rest : count)
    # in steps, so that a match near the start of a long String is cheap
    step = 64
    while first < stop
      n = stop - first
      n = step if n > step
      v = __oruby_bits_read(first, n, lsb)
      v ^= (1 << n) - 1 if bit == 0
      return first + (lsb ? (v & -v).bit_length - 1 : n - v.bit_length) if v != 0
      first += n
      step *= 2 if step < 32768
    end
    nil
  end

  def __oruby_bitwise(other)
    o = Kernel.__implicit(other, String)
    raise ArgumentError, "operands must have the same length (#{bytesize} vs #{o.bytesize})" unless o.bytesize == bytesize
    out = "".b
    bytesize.times { |i| out << yield(getbyte(i), o.getbyte(i)).chr }
    out
  end
  private :__oruby_bitwise

  def bitwise_and(o) = __oruby_bitwise(o) { |x, y| x & y }
  def bitwise_or(o) = __oruby_bitwise(o) { |x, y| x | y }
  def bitwise_xor(o) = __oruby_bitwise(o) { |x, y| x ^ y }

  def bitwise_not
    out = "".b
    each_byte { |x| out << (~x & 0xff).chr }
    out
  end

  %i[bitwise_and bitwise_or bitwise_xor].each do |m|
    define_method(:"#{m}!") do |o|
      raise FrozenError.new("can't modify frozen String: #{inspect}", receiver: self) if frozen?
      r = __send__(m, o)
      r.bytesize.times { |i| setbyte(i, r.getbyte(i)) }
      self
    end
  end

  def bitwise_not!
    raise FrozenError.new("can't modify frozen String: #{inspect}", receiver: self) if frozen?
    bytesize.times { |i| setbyte(i, ~getbyte(i) & 0xff) }
    self
  end
end

class Integer
  def bit_count
    raise ArgumentError, "bit_count is undefined for negative integers" if self < 0
    to_s(2).count("1")
  end
end

class MatchData
  def integer_at(n, base = 10)
    raise IndexError, "undefined group name reference: " if n.nil?
    self[n]&.to_i(base)
  end
end

class Module
  # The modules and classes that include, prepend or inherit self: each before
  # its own descendants, the oldest first. Pure has its own.
  unless method_defined?(:descendants)
    def descendants
      found = []
      ObjectSpace.each_object(Module) do |m|
        found.unshift(m) if m < self && !m.singleton_class? && !(Refinement === m)
      end
      Module.__oruby_descendants(self, found, out = [])
      out
    end

    def self.__oruby_descendants(from, all, out)
      below = all.select { |m| m < from }
      below.each do |m|
        next if out.include?(m) || below.any? { |other| m < other }
        out << m
        __oruby_descendants(m, below, out)
      end
    end
  end

  # Ruby 4.1: autoload with a path relative to the calling file
  def autoload_relative(name, path)
    autoload(name, Module.__oruby_relative_path(path, caller_locations(1, 1)[0]))
  end

  def self.__oruby_relative_path(path, loc)
    path = path.respond_to?(:to_path) ? path.to_path : Kernel.__implicit(path, String)
    file = loc && loc.path
    if file.nil? || file.start_with?("(eval") || file == "-e"
      raise LoadError, "autoload_relative called without file context"
    end
    File.expand_path(path, File.dirname(File.expand_path(file)))
  end
end

module Kernel
  def autoload_relative(name, path)
    Object.autoload(name, Module.__oruby_relative_path(path, caller_locations(1, 1)[0]))
  end
end

module GC
  # no collection is recorded, so there is nothing to configure
  module Profiler
    def self.configure(*args, **opts)
      raise ArgumentError, "wrong number of arguments (given #{args.size}, expected 0)" unless args.empty?
      raise ArgumentError, "unknown keyword: #{opts.keys[0].inspect}" unless opts.empty?
    end
  end
end
