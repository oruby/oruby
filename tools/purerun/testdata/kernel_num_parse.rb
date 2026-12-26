# Integer(), Float(), Complex() parsing and validation

# Valid Integer() cases
p [Integer("0"), Integer("10"), Integer("+10"), Integer("-10"), Integer(" 42 \t\n")]
p [Integer("1_0"), Integer("0_10"), Integer("0_10", 10), Integer("0d10"), Integer("0D10"), Integer("0o10"), Integer("0O10")]
p [Integer("0b10"), Integer("0B10"), Integer("0x10"), Integer("0X10"), Integer("0x1_0"), Integer("0x10", -16), Integer("0x10", -10)]
p [Integer("9223372036854775808"), Integer("-9223372036854775808"), Integer("18446744073709551616")]
p [Integer("1__0", exception: false), Integer("1\0", exception: false), Integer(1, 10, exception: false)]

# Invalid Integer() cases
[
  -> { Integer("1__0") },
  -> { Integer("_1") },
  -> { Integer("1_") },
  -> { Integer("0x_1") },
  -> { Integer("0_x1") },
  -> { Integer("0b_1") },
  -> { Integer("0o_1") },
  -> { Integer("0d_1") },
  -> { Integer("1\0") },
  -> { Integer("0x10", 10) },
  -> { Integer("10", 1) },
  -> { Integer("10", 37) },
  -> { Integer("10", -37) },
  -> { Integer("10", 1, exception: false) },
  -> { Integer("1", exception: :bad) },
  -> { Integer("1", exception: nil) },
  -> { Integer(1, 10) },
  -> { Integer(1.5, 10) },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue Exception => e
    puts "#{e.class}: #{e.message}"
  end
end

# Valid Float() cases
p [Float("0"), Float("12.34"), Float(".5"), Float("5."), Float("1_0.5_0e+1_0"), Float(" 3.5 \t\n")]
p [Float("0x1f"), Float("-0x1f"), Float("0x1.8p2"), Float("0x.8"), Float("0x8."), Float("0x1p+2"), Float("0x1p-2"), Float("0x1_f")]
p [Float("1e400"), Float("-1e400"), Float("1e-400"), Float("0x1p10000"), Float("-0x1p10000")]
p [Float("1\0", exception: false), Float("nan", exception: false), Float("Infinity", exception: false)]
p [Float(1 << 100) > 1e30]

# Invalid Float() cases
[
  -> { Float("1__0") },
  -> { Float("_1") },
  -> { Float("1_") },
  -> { Float("1._5") },
  -> { Float("1_.5") },
  -> { Float("1e_5") },
  -> { Float("1_e5") },
  -> { Float("1e+_5") },
  -> { Float("1e5_") },
  -> { Float("0x_1") },
  -> { Float("0x1.8p_2") },
  -> { Float("0x1_.8p2") },
  -> { Float("0x1._8p2") },
  -> { Float("nan") },
  -> { Float("NaN") },
  -> { Float("Infinity") },
  -> { Float("-Infinity") },
  -> { Float("Inf") },
  -> { Float("1\0") },
  -> { Float("1", exception: :bad) },
  -> { Float("1", exception: nil) },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue Exception => e
    puts "#{e.class}: #{e.message}"
  end
end

# Complex() null byte & exception: kwarg
p [Complex("1-2i\0", exception: false), Complex(1, "2\0", exception: false)]
[
  -> { Complex("1-2i\0") },
  -> { Complex("1", exception: :bad) },
  -> { Complex("1", exception: nil) },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue Exception => e
    puts "#{e.class}: #{e.message}"
  end
end
