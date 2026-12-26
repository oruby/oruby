# Complex for the pure runtime: rectangular form of any two real Numerics.
# Follows complex.c of MRI 4.1.
class Complex < Numeric
  %i[% < <= > >= between? clamp div divmod floor ceil modulo remainder round step truncate i positive? negative?].each do |m|
    undef_method(m) if method_defined?(m)
  end

  attr_reader :real, :imaginary
  alias imag imaginary

  def initialize(real, imaginary)
    @real = real
    @imaginary = imaginary
    freeze
  end

  class << self
    undef_method :allocate if method_defined?(:allocate)

    def rect(real, imaginary = 0)
      [real, imaginary].each do |x|
        raise TypeError, "not a real" unless Numeric === x && x.real?
      end
      new(real, imaginary)
    end
    alias rectangular rect

    def polar(abs, arg = 0)
      [abs, arg].each do |x|
        raise TypeError, "not a real" unless Numeric === x && x.real?
      end
      return new(abs, 0.0) if arg == 0
      return new(-abs, 0.0) if Float === arg && arg == Math::PI
      return new(0.0, abs) if Float === arg && arg == Math::PI / 2
      new(abs * Math.cos(arg), abs * Math.sin(arg))
    end
    private :new

    # the Complex at the start of s, or (strict) nil unless s is one
    def __parse(s, strict)
      raise ArgumentError, "string contains null byte" if strict && s.include?("\0")
      num = '(?:(?:\d+(?:_\d+)*(?:\.\d+(?:_\d+)*)?|\.\d+(?:_\d+)*)(?:[eE][-+]?\d+(?:_\d+)*)?(?:/\d+(?:_\d+)*)?)'
      text = strict ? s.strip : s.lstrip
      tail = strict ? '\z' : ""
      if (m = Regexp.new('\A([-+]?' + num + ')@([-+]?' + num + ')' + tail).match(text))
        polar(__num(m[1]), __num(m[2]))
      elsif (m = Regexp.new('\A([-+]?' + num + ')?([-+]' + num + '?)[ij]' + tail).match(text))
        new(m[1] ? __num(m[1]) : 0, __num(m[2]))
      elsif (m = Regexp.new('\A(' + num + '?)[ij]' + tail).match(text))
        new(0, __num(m[1]))
      elsif (m = Regexp.new('\A([-+]?' + num + ')' + tail).match(text))
        new(__num(m[1]), 0)
      elsif !strict
        new(0, 0)
      end
    end

    def __num(s)
      return (s + "1").to_i if s.empty? || s == "+" || s == "-"
      return s.to_r if s.include?("/")
      s.match?(/[.eE]/) ? s.to_f : s.to_i
    end

    def __convert(a, b, exception)
      unless exception.equal?(true) || exception.equal?(false)
        raise ArgumentError, "expected true or false as exception: #{exception.inspect}"
      end
      begin
        parts = [a, b].map do |x|
          case x
          when nil
            raise TypeError, "can't convert nil into Complex"
          when String
            __parse(x, true) or raise ArgumentError, "invalid value for convert(): #{x.inspect}"
          when Numeric
            x
          else
            raise TypeError, "can't convert #{x.class} into Complex" unless x.respond_to?(:to_c)
            x.to_c
          end
        end
        a, b = parts
        return a if Complex === a && b == 0 && !(Float === b)
        return new(a, b) if a.real? && b.real?
        a + b * new(0, 1)
      rescue ArgumentError, TypeError
        raise if exception
        nil
      end
    end
  end

  def real? = false
  def rect = [@real, @imaginary]
  alias rectangular rect
  def abs2 = @real * @real + @imaginary * @imaginary
  def abs = Math.hypot(@real.to_f, @imaginary.to_f)
  alias magnitude abs
  def arg = Math.atan2(@imaginary.to_f, @real.to_f)
  alias angle arg
  alias phase arg
  def polar = [abs, arg]
  def conjugate = Complex.rect(@real, -@imaginary)
  alias conj conjugate
  def finite? = @real.finite? && @imaginary.finite?
  def infinite? = @real.infinite? || @imaginary.infinite? ? 1 : nil

  def -@ = Complex.rect(-@real, -@imaginary)

  def +(other)
    case other
    when Complex then Complex.rect(@real + other.real, @imaginary + other.imaginary)
    when Numeric then Complex.rect(@real + other, @imaginary)
    else __coerced(:+, other)
    end
  end

  def -(other)
    case other
    when Complex then Complex.rect(@real - other.real, @imaginary - other.imaginary)
    when Numeric then Complex.rect(@real - other, @imaginary)
    else __coerced(:-, other)
    end
  end

  def *(other)
    case other
    when Complex
      Complex.rect(@real * other.real - @imaginary * other.imaginary, @real * other.imaginary + @imaginary * other.real)
    when Numeric then Complex.rect(@real * other, @imaginary * other)
    else __coerced(:*, other)
    end
  end

  def /(other)
    case other
    when Complex
      r, i = other.rect
      if [@real, @imaginary, r, i].any?(Float)
        if r.abs > i.abs
          q = i.quo(r)
          n = r * (q * q + 1)
          Complex.rect((@real + @imaginary * q).quo(n), (@imaginary - @real * q).quo(n))
        else
          q = r.quo(i)
          n = i * (q * q + 1)
          Complex.rect((@real * q + @imaginary).quo(n), (@imaginary * q - @real).quo(n))
        end
      else
        n = other.abs2
        Complex.rect(__int((@real * r + @imaginary * i).quo(n)), __int((@imaginary * r - @real * i).quo(n)))
      end
    when Numeric then Complex.rect(__int(@real.quo(other)), __int(@imaginary.quo(other)))
    else __coerced(:/, other)
    end
  end
  alias quo /
  def fdiv(other) = Complex.rect(@real.fdiv(other), @imaginary.fdiv(other))

  def **(other)
    return Complex.rect(1, 0) if other == 0
    other = other.numerator if Rational === other && other.denominator == 1
    other = other.real if Complex === other && other.imaginary.is_a?(Integer) && other.imaginary == 0
    if Integer === other
      return Complex.rect(1, 0) / (self**-other) if other < 0 && !(Float === @real || Float === @imaginary)
      return Complex.rect(1, 0) / (self**-other) if other < 0
      z = self
      x = nil
      while other > 0
        x = x ? x * z : z if other.odd?
        z *= z if other > 1
        other >>= 1
      end
      x
    elsif Complex === other
      return Complex.rect(0, 0) if self == 0
      r, theta = polar
      nr = Math.exp(other.real * Math.log(r) - other.imaginary * theta)
      Complex.polar(nr, theta * other.real + other.imaginary * Math.log(r))
    elsif Numeric === other
      r, theta = polar
      Complex.polar(r**other, theta * other)
    else
      __coerced(:**, other)
    end
  end

  def ==(other)
    case other
    when Complex then @real == other.real && @imaginary == other.imaginary
    when Numeric then @real == other && @imaginary == 0
    else other == self
    end
  end

  def <=>(other)
    return nil unless @imaginary == 0
    case other
    when Complex then other.imaginary == 0 ? @real <=> other.real : nil
    when Numeric then @real <=> other
    end
  end

  def eql?(other)
    Complex === other && @real.class == other.real.class && @imaginary.class == other.imaginary.class && self == other
  end

  def hash = [Complex, @real, @imaginary].hash

  def coerce(other)
    case other
    when Complex then [other, self]
    when Numeric then [Complex.rect(other, 0), self]
    else raise TypeError, "#{other.class} can't be coerced into Complex"
    end
  end

  def numerator
    d = denominator
    Complex.rect(@real.numerator * (d / @real.denominator), @imaginary.numerator * (d / @imaginary.denominator))
  end
  def denominator = @real.denominator.lcm(@imaginary.denominator)

  def to_c = self
  %i[to_i to_f to_r].each do |m|
    define_method(m) do
      unless Integer === @imaginary && @imaginary == 0 || Rational === @imaginary && @imaginary == 0
        raise RangeError, "can't convert #{self} into #{{ to_i: 'Integer', to_f: 'Float', to_r: 'Rational' }[m]}"
      end
      @real.__send__(m)
    end
  end
  def rationalize(*eps)
    raise RangeError, "can't convert #{self} into Rational" unless !(Float === @imaginary) && @imaginary == 0
    @real.rationalize(*eps)
  end

  def to_s = __format(:to_s)
  def inspect = "(#{__format(:inspect)})"

  private def __format(how)
    neg = Float === @imaginary ? (@imaginary.nan? ? false : 1 / @imaginary < 0 || @imaginary < 0) : @imaginary < 0
    i = @imaginary.abs.__send__(how)
    "#{@real.__send__(how)}#{neg ? '-' : '+'}#{i}#{'*' unless i[-1].match?(/\d/)}i"
  end

  # a whole Rational as an Integer (rb_rational_canonicalize)
  private def __int(x) = Rational === x && x.denominator == 1 ? x.numerator : x

  private def __coerced(op, other)
    raise TypeError, "#{other.nil? ? 'nil' : other.class} can't be coerced into Complex" unless other.respond_to?(:coerce)
    a, b = other.coerce(self)
    a.__send__(op, b)
  end

  I = rect(0, 1)
end

class Numeric
  def i = Complex.rect(0, self)
  def to_c = Complex.rect(self, 0)
end

class NilClass
  def to_c = Complex.rect(0, 0)
end

class String
  def to_c = Complex.__parse(self, false)
end

module Kernel
  def Complex(a, b = 0, exception: true) = Complex.__convert(a, b, exception)
  module_function :Complex
end
