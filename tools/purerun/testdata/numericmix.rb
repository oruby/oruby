# Rational, Integer and Float with each other, and the radix arguments
nums = {"3/2r"=>Rational(3,2), "-7/3r"=>Rational(-7,3), "5r"=>Rational(5,1), "7"=>7, "-7"=>-7, "2.5"=>2.5, "0"=>0, "0r"=>Rational(0,1), "0.0"=>0.0, "big"=>2**70, "nil"=>nil, "s"=>"x"}
nums.each { |a, x| nums.each { |b, y| next if a == "big" && b == "big"; next if x.nil? || String === x
  %i[divmod div % modulo remainder fdiv quo + - * / <=> == coerce].each { |m| t("#{a} #{m} #{b}") { x.send(m, y) } } } }
["F", nil, 2.9, "10", :a, [], 1, 37, 0, -1, 2**70, 10r].each { |b| t("to_s #{b.inspect}") { 255.to_s(b) }; t("big to_s #{b.inspect}") { (2**70).to_s(b) }; t("inspect #{b.inspect}") { 255.inspect(b) }; t("to_i #{b.inspect}") { "12".to_i(b) }; t("digits #{b.inspect}") { 255.digits(b) } }
{"3/2r"=>Rational(3,2), "7"=>7, "0r"=>0r, "0"=>0, "-7/3r"=>Rational(-7,3)}.each { |a, x| [2, -3, 0, 2r, -3r, 2**70].each { |y| t("#{a} ** #{y.inspect}") { x ** y } } }
class Coerces; def coerce(o) = [o * 2, 3]; end
%i[% divmod div].each { |m| t("coerce #{m}") { [7.send(m, Coerces.new), 7.5.send(m, Coerces.new)] } }
[0, 1, -1, 3].each { |x| t("big exponent #{x}") { [x ** 2**70, x ** (2**70 + 1)] } }
