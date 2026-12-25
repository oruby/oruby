# class: Float
t("%: basic") { [5.5 % 2, -5.5 % 2] }
t("*: basic") { [2.5 * 4, 1.5 * 0] }
t("**: basic") { [2.0**3, 9.0**0.5] }
t("+: basic") { [1.5 + 2.5, 1.5 + 2] }
t("-: basic") { [3.5 - 1.5, 1.5 - 2] }
t("-@: basic") { [-1.5, -0.0] }
t("/: basic") { [5.0 / 2, 1.0 / 0.0, 0.0 / 0.0] }
t("<: basic") { [1.5 < 2.0, 2.0 < 1.5, Float::NAN < 1.0] }
t("<=: basic") { [1.5 <= 1.5, 2.0 <= 1.5] }
t("<=>: basic") { [1.5 <=> 2.0, 1.5 <=> 1.5, 2.0 <=> 1.5, Float::NAN <=> 1.0, 1.5 <=> "x"] }
t("==: basic") { [1.0 == 1, 1.5 == 1.5, Float::NAN == Float::NAN] }
t("===: alias") { 1.0 === 1 }
t(">: basic") { [2.0 > 1.5, 1.5 > 2.0] }
t(">=: basic") { [1.5 >= 1.5, 1.0 >= 1.5] }
t("abs: basic") { [-1.5.abs, 1.5.abs] }
t("angle: basic") { [1.0.angle, -1.0.angle] }
t("arg: alias") { -1.0.arg }
t("ceil: basic") { [1.2.ceil, -1.2.ceil, 1.23.ceil(1)] }
t("coerce: missing check") { 1.5.coerce(2) }
t("denominator: missing check") { 0.5.denominator }
t("divmod: basic") { [5.5.divmod(2), -5.5.divmod(2)] }
t("eql?: basic") { [1.0.eql?(1.0), 1.0.eql?(1)] }
t("fdiv: missing check") { 5.0.fdiv(2) }
t("finite?: basic") { [1.5.finite?, Float::INFINITY.finite?, Float::NAN.finite?] }
t("floor: basic") { [1.8.floor, -1.2.floor, 1.28.floor(1)] }
t("hash: stable") { [1.5.hash == 1.5.hash, 1.5.hash.is_a?(Integer)] }
t("infinite?: basic") { [1.5.infinite?, Float::INFINITY.infinite?, (-Float::INFINITY).infinite?, Float::NAN.infinite?] }
t("inspect: basic") { [1.5.inspect, 1.0.inspect, Float::INFINITY.inspect, (-Float::INFINITY).inspect, Float::NAN.inspect] }
t("magnitude: alias") { -2.5.magnitude }
t("modulo: missing check") { 5.5.modulo(2) }
t("nan?: basic") { [Float::NAN.nan?, 1.0.nan?] }
t("negative?: basic") { [(-1.0).negative?, 1.0.negative?, 0.0.negative?] }
t("next_float: missing check") { 0.0.next_float }
t("numerator: missing check") { 0.5.numerator }
t("phase: alias") { -1.0.phase }
t("positive?: basic") { [1.0.positive?, (-1.0).positive?, 0.0.positive?] }
t("prev_float: missing check") { 1.0.prev_float }
t("quo: missing check") { 5.0.quo(2) }
t("rationalize: missing check") { 0.5.rationalize }
t("round: basic") { [1.5.round, 2.5.round, 1.256.round(2), 125.0.round(-1)] }
t("to_f: self") { 1.5.to_f }
t("to_i: basic") { [1.9.to_i, -1.9.to_i] }
t("to_int: alias") { 1.9.to_int }
t("to_r: basic") { [0.5.to_r, 1.25.to_r] }
t("to_s: basic") { [1.5.to_s, 1.0.to_s, Float::INFINITY.to_s, Float::NAN.to_s] }
t("truncate: basic") { [1.9.truncate, -1.9.truncate, 1.29.truncate(1)] }
t("zero?: basic") { [0.0.zero?, (-0.0).zero?, 1.0.zero?] }
