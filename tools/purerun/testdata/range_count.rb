# Range#count with Float::INFINITY, Float, Rational, endless/beginless

p (1..Float::INFINITY).count
p (1...Float::INFINITY).count
p (1..-Float::INFINITY).count
p (1..10.5).count
p (1...10.5).count
p (1..Rational(5, 2)).count
p (1..).count
p (..1).count
p (10..1).count
p (1..10).count
p (1...10).count

begin
  (1.0..Float::INFINITY).count
  puts "no error"
rescue TypeError => e
  puts "#{e.class}: #{e.message}"
end
