# Numeric#coerce, as in MRI (mruby-coerce defines it on Integer and Float only)
class Numeric
  def coerce(other)
    return [other, self] if other.instance_of?(self.class)
    [Float(other), Float(self)]
  end
end

# Integer#** with a negative Integer or a Rational exponent, as in MRI:
# 2 ** -2 is (1/4), 4 ** (1/2r) is 2.0
class Integer
  alias __pow **
  def **(other)
    if other.is_a?(Integer) && other < 0
      return 1 if self == 1
      return other.even? ? 1 : -1 if self == -1
      raise ZeroDivisionError, "divided by 0" if self == 0
      Rational(1, __pow(-other))
    elsif other.is_a?(Rational)
      return self ** other.numerator if other.denominator == 1
      to_f ** other.to_f
    elsif other.is_a?(Integer) && bit_length * other > 1_000_000
      # past mruby's bigint pow limit (a RangeError there): Go's math/big
      __oruby_big_pow(other)
    else
      __pow(other)
    end
  end
end

# Integer#size of a Fixnum is sizeof(long): 4 on 64-bit Windows (LLP64)
if RUBY_PLATFORM.include?("mingw") || RUBY_PLATFORM.include?("mswin")
  class Integer
    def size
      # MRI's Fixnum is LONG_MAX / 2 there (long is 32 bits): wider values
      # are Bignums, sized in bytes of the absolute value
      self >= -1073741824 && self < 1073741824 ? 4 : (abs.bit_length + 7) / 8
    end
  end
end
