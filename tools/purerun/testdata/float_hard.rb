# Hard cases for Float (no # class: header)

# --- Special constants & arithmetic ---
t("nan: 0.0 / 0.0 is nan") { (0.0 / 0.0).nan? }
t("inf: 1.0 / 0.0 is +Infinity") { (1.0 / 0.0).infinite? }
t("neg_inf: 1.0 / -0.0 is -Infinity") { (1.0 / -0.0).infinite? }
t("inf: Inf - Inf is NaN") { (Float::INFINITY - Float::INFINITY).nan? }
t("inf: Inf * 0.0 is NaN") { (Float::INFINITY * 0.0).nan? }
t("nan: NaN + 1 is NaN") { (Float::NAN + 1).nan? }
t("neg_zero: -0.0 + -0.0 preserves sign") { (-0.0 + -0.0).to_s }
t("neg_zero: -0.0 + 0.0 is +0.0") { (-0.0 + 0.0).to_s }
t("**: 0.0 ** 0.0 is 1.0") { 0.0 ** 0.0 }
t("**: (-0.0) ** -1 is -Infinity") { (-0.0) ** -1 }
t("**: (-2.0) ** 0.5 returns Complex") { (-2.0) ** 0.5 }
t("remainder: negative float") { (-7.5).remainder(2.0) }
t("%: negative dividend") { -7.5 % 2.0 }
t("divmod: negative float") { (-7.5).divmod(2.0) }
t("divmod: NaN raises FloatDomainError") { Float::NAN.divmod(1.0) }
t("divmod: Inf raises FloatDomainError") { Float::INFINITY.divmod(1.0) }
t("fdiv: with integer") { 5.0.fdiv(2) }
t("quo: with integer") { 5.0.quo(2) }
t("abs: -0.0 becomes +0.0") { (-0.0).abs.to_s }
t("-@: negates 0.0 to -0.0") { (-0.0).to_s }

# --- Comparisons with specials & mixed numeric types ---
t("==: NaN == NaN is false") { Float::NAN == Float::NAN }
t("eql?: NaN eql? NaN is false") { Float::NAN.eql?(Float::NAN) }
t("==: -0.0 == 0.0 is true") { -0.0 == 0.0 }
t("eql?: -0.0 eql? 0.0 is true") { -0.0.eql?(0.0) }
t("hash: -0.0 and 0.0 have equal hash") { (-0.0).hash == 0.0.hash }
t("<=>: NaN returns nil") { Float::NAN <=> 1.0 }
t("<=>: Inf vs 2**100") { Float::INFINITY <=> 2**100 }
t("<=>: non-numeric returns nil") { 1.0 <=> "1.0" }
t("<: NaN is false") { Float::NAN < 1.0 }
t(">: NaN is false") { Float::NAN > 1.0 }
t("==: 1.0 == 1 is true") { 1.0 == 1 }
t("eql?: 1.0 eql? 1 is false") { 1.0.eql?(1) }
t("==: 1.5 == Rational(3, 2)") { 1.5 == Rational(3, 2) }
t("==: float precision vs bignum") { (2**53).to_f == (2**53 + 1) }

# --- Rounding (round / ceil / floor / truncate) ---
t("round: default 0 digits") { 2.5.round }
t("round: half up") { 2.5.round(half: :up) }
t("round: half even 2.5 -> 2") { 2.5.round(half: :even) }
t("round: half even 3.5 -> 4") { 3.5.round(half: :even) }
t("round: half down") { 2.5.round(half: :down) }
t("round: invalid half raises ArgumentError") { 2.5.round(half: :bogus) }
t("round: positive ndigits") { 3.14159.round(2) }
t("round: negative ndigits") { 1234.5.round(-2) }
t("round: Inf raises FloatDomainError") { Float::INFINITY.round }
t("round: NaN raises FloatDomainError") { Float::NAN.round }
t("ceil: positive ndigits") { 1.234.ceil(2) }
t("ceil: negative ndigits") { 123.4.ceil(-1) }
t("ceil: negative float") { (-1.2).ceil }
t("floor: positive ndigits") { 1.239.floor(2) }
t("floor: negative ndigits") { 129.4.floor(-1) }
t("truncate: positive ndigits") { 1.239.truncate(2) }
t("truncate: negative float") { (-1.9).truncate }
t("ceil: NaN raises FloatDomainError") { Float::NAN.ceil }
t("floor: -Inf raises FloatDomainError") { (-Float::INFINITY).floor }

# --- Conversions & FloatDomainError ---
t("to_i: Inf raises FloatDomainError") { Float::INFINITY.to_i }
t("to_i: NaN raises FloatDomainError") { Float::NAN.to_i }
t("to_r: 0.5 is Rational(1, 2)") { 0.5.to_r }
t("to_r: Inf raises FloatDomainError") { Float::INFINITY.to_r }
t("to_r: NaN raises FloatDomainError") { Float::NAN.to_r }
t("rationalize: with eps") { 0.3333.rationalize(0.001) }
t("numerator: and denominator of 0.5") { [0.5.numerator, 0.5.denominator] }
t("coerce: integer") { 1.5.coerce(2) }
t("coerce: non-numeric raises TypeError") { 1.5.coerce("x") }

# --- next_float / prev_float / subnormals ---
t("next_float: from 0.0 is smallest positive subnormal") { 0.0.next_float }
t("prev_float: from 0.0 is smallest negative subnormal") { 0.0.prev_float }
t("next_float: from MAX is Infinity") { Float::MAX.next_float }
t("prev_float: from -MAX is -Infinity") { (-Float::MAX).prev_float }
t("next_float: from NaN is NaN") { Float::NAN.next_float.nan? }
t("subnormal: 5e-324 prev_float is 0.0") { 5e-324.prev_float }

# --- Predicates ---
t("finite?: normal vs Inf vs NaN") { [1.0.finite?, Float::INFINITY.finite?, Float::NAN.finite?] }
t("infinite?: -Inf +Inf normal") { [(-Float::INFINITY).infinite?, Float::INFINITY.infinite?, 1.0.infinite?] }
t("zero?: -0.0 and 0.0") { [(-0.0).zero?, 0.0.zero?] }
t("nonzero?: 0.0 returns nil") { 0.0.nonzero? }
t("nonzero?: -0.0 returns nil") { (-0.0).nonzero? }
t("positive?: -0.0 is false") { (-0.0).positive? }
t("negative?: -0.0 is false") { (-0.0).negative? }

# --- Complex-compatibility helpers & to_s ---
t("to_s: specials") { [Float::INFINITY.to_s, (-Float::INFINITY).to_s, Float::NAN.to_s] }
t("angle: positive and negative") { [1.0.angle, (-1.0).angle.round(4)] }
t("abs2: negative float") { (-3.0).abs2 }
t("rect: returns [self, 0]") { 2.5.rect }
t("polar: negative float") { v = (-2.5).polar; [v[0], v[1].round(4)] }
t("conj: returns self") { 2.5.conj }
t("magnitude: negative float") { (-2.5).magnitude }
