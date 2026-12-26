# Hard cases for Integer (no # class: header)

class ToIntOk
  def initialize(n); @n = n; end
  def to_int; @n; end
end

class NotInt; end

# --- Fixnum / Bignum boundaries ---
t("boundary: 2**62 - 1 + 1") { (2**62 - 1) + 1 }
t("boundary: 2**63 * 2") { (2**63) * 2 }
t("boundary: -(2**64) + 2**64") { -(2**64) + 2**64 }
t("boundary: 2**128 - 1 bit_length") { (2**128 - 1).bit_length }
t("boundary: (-1).bit_length") { (-1).bit_length }
t("boundary: 0.bit_length") { 0.bit_length }

# --- Arithmetic edge cases ---
t("**: negative exponent returns Rational") { 2**-3 }
t("**: 0**0 returns 1") { 0**0 }
t("**: negative base odd/even") { [(-2)**3, (-2)**4] }
t("pow: modular exponentiation") { 2.pow(10, 1000) }
t("pow: negative exponent with mod") { 3.pow(-1, 7) }
t("pow: zero mod raises ZeroDivisionError") { 2.pow(3, 0) }
t("div: negative dividend floors") { -7.div(3) }
t("modulo: negative dividend") { -7.modulo(3) }
t("remainder: negative dividend") { -7.remainder(3) }
t("divmod: negative divisor") { 7.divmod(-3) }
t("ceildiv: positive and negative") { [7.ceildiv(3), -7.ceildiv(3), 6.ceildiv(3)] }
t("ceildiv: bignum") { (2**64 + 1).ceildiv(2) }
t("fdiv: integer returns float") { 7.fdiv(2) }
t("quo: integer returns Rational") { 7.quo(2) }
t("/: divide by zero raises ZeroDivisionError") { 1 / 0 }

# --- Bitwise operations & bit access ---
t("<<: negative shift acts as right shift") { 16 << -2 }
t(">>: negative shift acts as left shift") { 4 >> -2 }
t(">>: negative integer arithmetic shift") { -1 >> 10 }
t(">>: huge shift on positive returns 0") { 123 >> 1000 }
t(">>: huge shift on negative returns -1") { -123 >> 1000 }
t("[]: single bit index") { 0b1011[1] }
t("[]: negative bit index returns 0") { 0b1011[-1] }
t("[]: start and length bit slice") { 0b110110[1, 3] }
t("[]: inclusive range bit slice") { 0b110110[1..3] }
t("[]: exclusive range bit slice") { 0b110110[1...3] }
t("[]: endless range bit slice") { 0b110110[2..] }
t("[]: beginless range bit slice") { 0b110110[..2] }
t("[]: negative integer bit") { (-1)[100] }
t("allbits?: true and false") { [0b111.allbits?(0b101), 0b101.allbits?(0b111)] }
t("anybits?: true and false") { [0b100.anybits?(0b101), 0b010.anybits?(0b101)] }
t("nobits?: true and false") { [0b010.nobits?(0b101), 0b100.nobits?(0b101)] }
t("~: bignum complement") { ~(2**64) }

# --- gcd / lcm / gcdlcm / sqrt / try_convert ---
t("gcd: with negative and zero") { (-12).gcd(0) }
t("gcd: bignums") { (2**64 * 3).gcd(2**64 * 5) }
t("lcm: with zero returns 0") { 5.lcm(0) }
t("gcdlcm: negative inputs") { (-12).gcdlcm(-18) }
t("sqrt: exact and floor") { [Integer.sqrt(16), Integer.sqrt(17)] }
t("sqrt: bignum") { Integer.sqrt(2**64) }
t("sqrt: negative raises Math::DomainError") { Integer.sqrt(-1) }
t("try_convert: to_int object") { Integer.try_convert(ToIntOk.new(42)) }
t("try_convert: non-convertible returns nil") { Integer.try_convert(NotInt.new) }
t("try_convert: string returns nil") { Integer.try_convert("42") }

# --- Rounding (ceil / floor / round / truncate) ---
t("ceil: negative ndigits") { 123.ceil(-1) }
t("ceil: positive ndigits returns self") { 123.ceil(2) }
t("floor: negative ndigits") { 123.floor(-1) }
t("floor: negative number negative ndigits") { (-123).floor(-1) }
t("round: negative ndigits half up") { 125.round(-1, half: :up) }
t("round: negative ndigits half even") { 125.round(-1, half: :even) }
t("round: negative ndigits half down") { 125.round(-1, half: :down) }
t("truncate: negative ndigits") { 129.truncate(-1) }
t("truncate: negative number negative ndigits") { (-129).truncate(-1) }

# --- digits / chr / to_s / rationalize / coerce ---
t("digits: base 10") { 12345.digits }
t("digits: zero") { 0.digits }
t("digits: base 16") { 255.digits(16) }
t("digits: negative raises Math::DomainError") { (-5).digits }
t("digits: base 1 raises ArgumentError") { 5.digits(1) }
t("digits: bignum") { (2**64).digits(16).length }
t("chr: UTF-8 codepoint") { 0x1F30D.chr(Encoding::UTF_8) }
t("chr: out of range raises RangeError") { (-1).chr }
t("to_s: base 36") { 1295.to_s(36) }
t("to_s: negative base 2") { (-10).to_s(2) }
t("to_s: invalid base raises ArgumentError") { 10.to_s(37) }
t("rationalize: returns Rational") { 5.rationalize }
t("numerator: and denominator") { [7.numerator, 7.denominator] }
t("coerce: float") { 5.coerce(2.5) }
t("coerce: bignum with integer") { (2**64).coerce(1) }

# --- Iterators (times / upto / downto) ---
t("times: negative does nothing") { out = []; (-3).times { |i| out << i }; out }
t("times: enumerator size") { 5.times.size }
t("times: enumerator next and rewind") {
  e = 3.times
  a = e.next
  b = e.next
  e.rewind
  [a, b, e.next]
}
t("times: break with value") { 5.times { |i| break :hit if i == 2 } }
t("upto: enumerator size") { 3.upto(7).size }
t("upto: start greater than limit size is 0") { 7.upto(3).size }
t("downto: enumerator size") { 7.downto(3).size }
t("downto: break with value") { 5.downto(1) { |i| break i if i == 3 } }

# --- Comparisons with Float / Rational / NaN / Infinity ---
t("==: 2**53 + 1 not equal to float 2**53") { (2**53 + 1) == (2**53).to_f }
t("==: 1 equal to 1.0") { 1 == 1.0 }
t("eql?: 1 not eql to 1.0") { 1.eql?(1.0) }
t("<=>: with NaN returns nil") { 1 <=> Float::NAN }
t("<=>: with Infinity") { 1 <=> Float::INFINITY }
t("<=>: with -0.0") { 0 <=> -0.0 }
t("<=>: with Rational") { 2 <=> Rational(5, 2) }
t("==: with Rational(4, 2)") { 2 == Rational(4, 2) }
t("pred: and succ across boundary") { (2**62 - 1).succ.pred == 2**62 - 1 }
t("chain: digits reverse map to_s join") { 12345.digits.reverse.map { |d| d * 2 }.join("-") }
