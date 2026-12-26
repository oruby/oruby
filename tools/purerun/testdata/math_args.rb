# Math argument coercion and domain/log BigInt checks

class PlainToF
  def to_f; 0.5; end
end

class NumToF < Numeric
  def to_f; 0.5; end
end

class NumBadToF < Numeric
  def to_f; "bad"; end
end

class NumNoToF < Numeric
end

# Valid Numeric arguments
p Math.sin(0)
p (Math.sin(Rational(1, 2)) - Math.sin(0.5)).abs < 1e-12
p (Math.sin(NumToF.new) - Math.sin(0.5)).abs < 1e-12
p (Math.log2(1 << 10001) - 10001.0).abs < 1e-9
p (Math.log10(10 ** 1000) - 1000.0).abs < 1e-9
p (Math.log(1 << 10001) - 10001.0 * Math.log(2)).abs < 1e-9

# Invalid non-Numeric / bad to_f arguments raise TypeError
[
  -> { Math.sin(nil) },
  -> { Math.sin("0.5") },
  -> { Math.sin("abc") },
  -> { Math.sin(:sym) },
  -> { Math.sin(true) },
  -> { Math.sin(PlainToF.new) },
  -> { Math.sin(NumBadToF.new) },
  -> { Math.sin(NumNoToF.new) },
  -> { Math.asin(nil) },
  -> { Math.acosh(nil) },
  -> { Math.atanh("0") },
  -> { Math.log(nil) },
  -> { Math.log("10") },
  -> { Math.log(10, "2") },
  -> { Math.log2("1") },
  -> { Math.log10("1") },
  -> { Math.log1p(nil) },
  -> { Math.ldexp(nil, 2) },
  -> { Math.ldexp("1.0", 2) },
  -> { Math.frexp(nil) },
  -> { Math.hypot(nil, 1) },
  -> { Math.atan2(1, nil) },
  -> { Math.gamma(nil) },
  -> { Math.lgamma("1") },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue TypeError => e
    puts "#{e.class}: #{e.message}"
  end
end

# Domain errors on out-of-domain numeric args
[
  -> { Math.asin(2) },
  -> { Math.acosh(0) },
  -> { Math.log(-1) },
  -> { Math.log(-1, "bad") },
  -> { Math.log2(-1) },
  -> { Math.log10(-(1 << 100)) },
  -> { Math.sqrt(-1) },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue Math::DomainError => e
    puts "#{e.class}"
  end
end
