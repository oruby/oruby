# Integer#**, pow, <<, >> limits and edge cases

# Special bases for ** and pow
p [0 ** 0, 0 ** 1, 0 ** (1 << 100)]
p [1 ** 0, 1 ** 5, 1 ** -5, 1 ** (1 << 100), 1 ** -(1 << 100)]
p [(-1) ** 0, (-1) ** 1, (-1) ** 2, (-1) ** -1, (-1) ** -2]
p [(-1) ** (1 << 100), (-1) ** ((1 << 100) + 1), (-1) ** -(1 << 100), (-1) ** -((1 << 100) + 1)]
p [2 ** -1, 2 ** -3, (-2) ** -3, 2 ** 0, (-2) ** 0]

# Large power-of-2 results (Ruby 3.4+ limit)
p (2 ** 40_000_000).bit_length
p ((2 ** 70) ** 500_000).bit_length

# Too-large exponents raise ArgumentError
[
  -> { 2 ** (1 << 40) },
  -> { 2 ** -(1 << 40) },
  -> { 100_000_000 ** 1_000_000_000 },
  -> { (1 << 64) ** (1 << 64) },
  -> { 2.pow(1 << 40) },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue ArgumentError => e
    puts "#{e.class}: #{e.message}"
  end
end

# 0 ** negative raises ZeroDivisionError
[-> { 0 ** -1 }, -> { 0 ** -(1 << 100) }].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue ZeroDivisionError => e
    puts "#{e.class}: #{e.message}"
  end
end

# Modular pow with huge exponent
p [2.pow(1 << 64, 10), 2.pow(5, -12), (-2).pow(5, 12), (-2).pow(5, -12), 2.pow(0, 1)]

# Shifts with huge / bignum counts
big = 1 << 64
p [0 << big, 0 >> big, 0 << -big, 0 >> -big]
p [5 >> big, -5 >> big, 5 << -big, -5 << -big]
p [big >> big, -big >> big, big << -big, -big << -big]
p [1 << 1.5, 8 >> 1.5, 8 >> -1.5, 1 << -1.5]
p [-5 >> 1, -5 >> 2, -5 >> 3, -5 >> 100]
p [1 >> -35, 1 << -35, -1 >> -35, -1 << -35]

# Shift width too big raises RangeError
huge = 1 << 67
[
  -> { 1 << huge },
  -> { -1 << huge },
  -> { big << huge },
  -> { 1 >> -huge },
  -> { -1 >> -huge },
].each do |fn|
  begin
    fn.call
    puts "no error"
  rescue RangeError => e
    puts "#{e.class}: #{e.message}"
  end
end

# Custom coerce on **
class CustomPow
  def coerce(other)
    [other * 10, 2]
  end
end
p 3 ** CustomPow.new
