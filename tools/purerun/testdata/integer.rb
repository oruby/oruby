# class: Integer
class ToInt
  def initialize(n) = @n = n
  def to_int = @n
end

t("%: basic") { [7 % 3, -7 % 3, 7 % -3] }
t("&: basic") { [0b1010 & 0b1100, -1 & 5] }
t("*: basic") { [6 * 7, 10**18 * 10] }
t("**: basic") { [2**10, 2**0, 2**65, 2**-1] }
t("+: basic") { [2 + 3, 2 + 1.5, 0 + -0] }
t("-: basic") { [5 - 3, 3 - 5, 5 - 1.5] }
t("-@: basic") { [-5, -0, -(10**20)] }
t("/: basic") { [7 / 2, -7 / 2, 7 / 2.0] }
t("/: zero") { 1 / 0 }
t("<: basic") { [1 < 2, 2 < 1, 1 < 1.5] }
t("<<: basic") { [1 << 4, 8 << -2, 1 << 70] }
t("<=: basic") { [1 <= 1, 2 <= 1] }
t("<=>: basic") { [1 <=> 2, 2 <=> 2, 3 <=> 2, 1 <=> "x"] }
t("==: basic") { [1 == 1, 1 == 1.0, 1 == 2, 1 == "1"] }
t("===: alias") { 1 === 1.0 }
t(">: basic") { [2 > 1, 1 > 2] }
t(">=: basic") { [2 >= 2, 1 >= 2] }
t(">>: basic") { [16 >> 2, 2 >> -2, -1 >> 5] }
t("[]: bit access") { [0b1010[1], 0b1010[2], 0b1010[1, 3]] }
t("^: xor") { 0b1010 ^ 0b1100 }
t("abs: basic") { [-5.abs, 5.abs, 0.abs] }
t("allbits?: basic") { [0b111.allbits?(0b101), 0b101.allbits?(0b111)] }
t("anybits?: basic") { [0b100.anybits?(0b101), 0b010.anybits?(0b101)] }
t("bit_count: missing check") { 0b101101.bit_count }
t("bit_length: basic") { [0.bit_length, 1.bit_length, 255.bit_length, -1.bit_length, -2.bit_length] }
t("ceil: basic") { [5.ceil, 123.ceil(-1), 123.ceil(-2)] }
t("ceildiv: basic") { [7.ceildiv(3), 6.ceildiv(3), -7.ceildiv(3)] }
t("chr: basic") { [65.chr, 233.chr(Encoding::UTF_8)] }
t("coerce: basic") { [1.coerce(2), 1.coerce(2.5)] }
t("denominator: basic") { [5.denominator, -5.denominator] }
t("digits: basic") { [12345.digits, 10.digits(2), 0.digits] }
t("div: basic") { [7.div(2), -7.div(2), 7.div(2.0)] }
t("divmod: basic") { [7.divmod(3), -7.divmod(3), 7.divmod(2.5)] }
t("downto: basic") { r = []; 3.downto(1) { |i| r << i }; [r, 3.downto(1).to_a, 3.downto(1).size] }
t("even?: basic") { [2.even?, 3.even?, 0.even?, -2.even?] }
t("fdiv: basic") { [7.fdiv(2), 1.fdiv(4)] }
t("floor: basic") { [5.floor, 123.floor(-1), -123.floor(-1)] }
t("gcd: basic") { [12.gcd(8), 0.gcd(5), -12.gcd(8)] }
t("gcdlcm: basic") { [12.gcdlcm(8), 0.gcdlcm(5)] }
t("inspect: basic") { [42.inspect, 255.inspect(16), -10.inspect(2)] }
t("integer?: basic") { 42.integer? }
t("lcm: basic") { [12.lcm(8), 0.lcm(5)] }
t("magnitude: alias") { -7.magnitude }
t("modulo: alias") { [-7.modulo(3), 7.modulo(3)] }
t("next: alias") { 5.next }
t("nobits?: basic") { [0b010.nobits?(0b101), 0b100.nobits?(0b101)] }
t("numerator: basic") { [5.numerator, -5.numerator] }
t("odd?: basic") { [3.odd?, 2.odd?, -1.odd?] }
t("ord: self") { 65.ord }
t("pow: basic") { [2.pow(10), 2.pow(10, 100)] }
t("pred: basic") { [5.pred, 0.pred] }
t("rationalize: missing check") { 5.rationalize }
t("remainder: basic") { [7.remainder(3), -7.remainder(3), 7.remainder(-3)] }
t("round: basic") { [125.round(-1), 124.round(-1), 5.round] }
t("size: positive") { 0.size.is_a?(Integer) && 0.size >= 8 }
t("sqrt: missing check") { Integer.sqrt(17) }
t("succ: alias") { 9.succ }
t("times: basic") { r = []; 3.times { |i| r << i }; [r, 3.times.to_a, 3.times.size, 0.times.to_a] }
t("to_f: basic") { [42.to_f, -1.to_f] }
t("to_i: self") { 42.to_i }
t("to_int: self") { 42.to_int }
t("to_r: basic") { [5.to_r, -3.to_r] }
t("to_s: basic") { [42.to_s, 255.to_s(16), 10.to_s(2)] }
t("truncate: basic") { [125.truncate(-1), -125.truncate(-1)] }
t("try_convert: missing check") { Integer.try_convert(ToInt.new(7)) }
t("upto: basic") { r = []; 1.upto(3) { |i| r << i }; [r, 1.upto(3).to_a, 1.upto(3).size] }
t("zero?: basic") { [0.zero?, 1.zero?, -1.zero?] }
t("|: or") { 0b1010 | 0b1100 }
t("~: not") { [~0, ~5, ~-1] }
