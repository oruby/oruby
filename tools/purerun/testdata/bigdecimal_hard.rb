require "bigdecimal"

# --- Construction ---
t("new: decimal string") { BigDecimal("12.34").to_s("F") }
t("new: negative string") { BigDecimal("-0.005").to_s("F") }
t("new: scientific notation") { BigDecimal("1.5e4").to_s("F") }
t("new: underscores stripped") { BigDecimal("1_234.56").to_s("F") }
t("new: integer arg") { BigDecimal(42).to_s("F") }
t("new: bignum arg") { BigDecimal(2**64).to_s("F") }
t("new: float with precision") { BigDecimal(0.1, 15).to_s("F") }
t("new: rational with precision") { BigDecimal(Rational(1, 3), 6).to_s("F") }
t("new: copy existing BigDecimal") { BigDecimal(BigDecimal("3.5")).to_s("F") }
t("new: negative zero string") { [BigDecimal("-0.0").zero?, BigDecimal("-0.0").sign == BigDecimal::SIGN_NEGATIVE_ZERO] }
t("new: Infinity string") { BigDecimal("Infinity").infinite? }
t("new: -Infinity string") { BigDecimal("-Infinity").infinite? }
t("new: NaN string") { BigDecimal("NaN").nan? }
t("new: invalid string raises ArgumentError") { BigDecimal("abc") }
t("new: exception false on invalid returns nil") { BigDecimal("abc", exception: false) }
t("new: float without precision raises ArgumentError") { BigDecimal(0.1) }

# --- Exact decimal arithmetic ---
t("+: 0.1 + 0.2 == 0.3") { BigDecimal("0.1") + BigDecimal("0.2") == BigDecimal("0.3") }
t("-: exact subtraction") { (BigDecimal("1.0") - BigDecimal("0.9")).to_s("F") }
t("*: exact multiplication") { (BigDecimal("1.2") * BigDecimal("3.4")).to_s("F") }
t("/: exact division") { (BigDecimal("1") / BigDecimal("8")).to_s("F") }
t("add: with explicit precision") { BigDecimal("1.23456").add(BigDecimal("0.00001"), 3).to_s("F") }
t("sub: with explicit precision") { BigDecimal("1.23456").sub(BigDecimal("0.00001"), 3).to_s("F") }
t("mult: with explicit precision") { BigDecimal("1.23").mult(BigDecimal("4.56"), 3).to_s("F") }
t("div: with explicit precision") { BigDecimal("1").div(BigDecimal("3"), 5).to_s("F") }
t("%: modulo positive") { (BigDecimal("7.5") % BigDecimal("2")).to_s("F") }
t("modulo: negative dividend") { BigDecimal("-7.5").modulo(BigDecimal("2")).to_s("F") }
t("remainder: negative dividend") { BigDecimal("-7.5").remainder(BigDecimal("2")).to_s("F") }
t("divmod: returns quotient and remainder") {
  q, r = BigDecimal("7.5").divmod(BigDecimal("2"))
  [q.to_s("F"), r.to_s("F")]
}
t("**: positive integer exponent") { (BigDecimal("1.5") ** 3).to_s("F") }
t("**: zero exponent is 1") { (BigDecimal("5") ** 0).to_s("F") }
t("**: negative integer exponent") { (BigDecimal("2") ** -3).to_s("F") }
t("sqrt: exact square root") { BigDecimal("2.25").sqrt(5).to_s("F") }
t("sqrt: negative raises FloatDomainError") { BigDecimal("-1").sqrt(5) }
t("-@: negates sign") { (-BigDecimal("3.5")).to_s("F") }
t("abs: negative becomes positive") { BigDecimal("-3.5").abs.to_s("F") }

# --- Special values ---
t("special: 1 / 0 is +Infinity") { (BigDecimal("1") / BigDecimal("0")).infinite? }
t("special: -1 / 0 is -Infinity") { (BigDecimal("-1") / BigDecimal("0")).infinite? }
t("special: 0 / 0 is NaN") { (BigDecimal("0") / BigDecimal("0")).nan? }
t("special: Inf - Inf is NaN") { (BigDecimal::INFINITY - BigDecimal::INFINITY).nan? }
t("special: Inf * 0 is NaN") { (BigDecimal::INFINITY * BigDecimal("0")).nan? }
t("special: NaN == NaN is false") { BigDecimal::NAN == BigDecimal::NAN }
t("special: finite? on normal Inf NaN") { [BigDecimal("1").finite?, BigDecimal::INFINITY.finite?, BigDecimal::NAN.finite?] }
t("special: nonzero? on zero and non-zero") { [BigDecimal("0").nonzero?, BigDecimal("1").nonzero?.to_s("F")] }
t("special: sign constants") {
  [
    BigDecimal("0").sign == BigDecimal::SIGN_POSITIVE_ZERO,
    BigDecimal("-0.0").sign == BigDecimal::SIGN_NEGATIVE_ZERO,
    BigDecimal("5").sign == BigDecimal::SIGN_POSITIVE_FINITE,
    BigDecimal("-5").sign == BigDecimal::SIGN_NEGATIVE_FINITE,
    BigDecimal::INFINITY.sign == BigDecimal::SIGN_POSITIVE_INFINITE,
    BigDecimal::NAN.sign == BigDecimal::SIGN_NaN
  ]
}

# --- Rounding ---
t("round: default 0 digits") { BigDecimal("2.5").round.to_s("F") }
t("round: positive ndigits") { BigDecimal("3.14159").round(2).to_s("F") }
t("round: negative ndigits") { BigDecimal("1234").round(-2).to_s("F") }
t("round: half up") { BigDecimal("2.5").round(0, BigDecimal::ROUND_HALF_UP).to_s("F") }
t("round: half down") { BigDecimal("2.5").round(0, BigDecimal::ROUND_HALF_DOWN).to_s("F") }
t("round: half even 2.5 -> 2") { BigDecimal("2.5").round(0, BigDecimal::ROUND_HALF_EVEN).to_s("F") }
t("round: half even 3.5 -> 4") { BigDecimal("3.5").round(0, BigDecimal::ROUND_HALF_EVEN).to_s("F") }
t("round: ROUND_CEILING negative") { BigDecimal("-1.2").round(0, BigDecimal::ROUND_CEILING).to_s("F") }
t("round: ROUND_FLOOR negative") { BigDecimal("-1.2").round(0, BigDecimal::ROUND_FLOOR).to_s("F") }
t("round: half keyword :even") { BigDecimal("2.5").round(half: :even).to_s("F") }
t("ceil: positive ndigits") { BigDecimal("1.231").ceil(2).to_s("F") }
t("floor: positive ndigits") { BigDecimal("1.239").floor(2).to_s("F") }
t("truncate: negative decimal") { BigDecimal("-1.9").truncate.to_s("F") }
t("fix: and frac split integer and fraction") {
  x = BigDecimal("12.34")
  [x.fix.to_s("F"), x.frac.to_s("F")]
}

# --- Comparisons / formatting / conversions ---
t("==: with Integer Float Rational") {
  [BigDecimal("2.0") == 2, BigDecimal("2.5") == 2.5, BigDecimal("0.5") == Rational(1, 2)]
}
t("eql?: 0.0 and -0.0 are eql") { BigDecimal("0").eql?(BigDecimal("-0.0")) }
t("<=>: with NaN returns nil") { BigDecimal("1") <=> BigDecimal::NAN }
t("<=>: non-numeric returns nil") { BigDecimal("1") <=> "1" }
t("to_s: E format") { BigDecimal("123.45").to_s("E") }
t("to_s: +F format") { BigDecimal("12.3").to_s("+F") }
t("to_s: space F format") { BigDecimal("12.3").to_s(" F") }
t("to_s: grouped 3F format") { BigDecimal("12345.6789").to_s("3F") }
t("to_i: truncates") { BigDecimal("9.99").to_i }
t("to_f: converts to float") { BigDecimal("2.5").to_f }
t("to_r: exact rational") { BigDecimal("0.25").to_r }
t("split: returns [sign, digits, base, exponent]") { BigDecimal("-12.34").split }
t("exponent: value") { BigDecimal("123.45").exponent }
t("coerce: integer") { BigDecimal("1.5").coerce(2).map { |v| v.to_s("F") } }
