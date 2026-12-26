require "date"

DT0 = DateTime.new(2025, 1, 2, 3, 4, 5)
DT_OFF = DateTime.new(2025, 1, 2, 5, 4, 5, "+02:00")
DT_FRAC = DateTime.new(2025, 1, 2, 3, 4, Rational(11, 2), "+00:00")

# --- Constructors ---
t("new: default datetime") { dt = DateTime.new; [dt.year, dt.month, dt.day, dt.hour, dt.min, dt.sec, dt.offset] }
t("new: basic UTC components") { [DT0.year, DT0.month, DT0.day, DT0.hour, DT0.min, DT0.sec, DT0.offset] }
t("new: string offset +02:00") { [DT_OFF.hour, DT_OFF.offset, DT_OFF.zone] }
t("new: rational offset -5/24") { dt = DateTime.new(2025, 1, 2, 10, 0, 0, Rational(-5, 24)); [dt.offset, dt.zone] }
t("new: negative offset string -05:30") { dt = DateTime.new(2025, 1, 2, 10, 0, 0, "-05:30"); [dt.offset, dt.zone] }
t("new: fractional seconds") { [DT_FRAC.sec, DT_FRAC.sec_fraction] }
t("new: invalid hour 25 raises Date::Error") { DateTime.new(2025, 1, 2, 25, 0, 0) }
t("new: invalid minute 60 raises Date::Error") { DateTime.new(2025, 1, 2, 10, 60, 0) }
t("new: invalid second 60 raises Date::Error") { DateTime.new(2025, 1, 2, 10, 0, 60) }
t("new: non-leap 2025-02-29 raises Date::Error") { DateTime.new(2025, 2, 29, 0, 0, 0) }
t("civil: alias for new") { DateTime.civil(2025, 6, 15, 12, 30, 0, "+00:00").iso8601 }
t("ordinal: day 366 of leap year") { DateTime.ordinal(2024, 366, 12, 0, 0).iso8601 }
t("commercial: ISO week datetime") { dt = DateTime.commercial(2020, 53, 7, 8, 15, 0); [dt.to_date.to_s, dt.hour, dt.min] }
t("jd: roundtrip jd") { DateTime.jd(DT0.jd, 3, 4, 5) == DT0 }

# --- Parsing ---
t("parse: ISO8601 with Z") { dt = DateTime.parse("2025-01-02T03:04:05Z"); [dt.hour, dt.offset] }
t("parse: ISO8601 with offset") { dt = DateTime.parse("2025-01-02T05:04:05+02:00"); [dt.hour, dt.zone] }
t("parse: invalid string raises Date::Error") { DateTime.parse("nope") }
t("iso8601: fractional seconds") { dt = DateTime.iso8601("2025-01-02T03:04:05.25Z"); [dt.sec, dt.sec_fraction] }
t("iso8601: invalid raises Date::Error") { DateTime.iso8601("bad") }
t("rfc3339: with offset") { DateTime.rfc3339("2025-01-02T05:04:05+02:00").iso8601 }
t("rfc2822: standard format") { DateTime.rfc2822("Thu, 02 Jan 2025 03:04:05 +0000").iso8601 }
t("httpdate: GMT format") { DateTime.httpdate("Thu, 02 Jan 2025 03:04:05 GMT").iso8601 }
t("xmlschema: with fractional digits") { DateTime.xmlschema("2025-01-02T03:04:05.500Z").sec_fraction }
t("strptime: custom format with %z") { dt = DateTime.strptime("02/01/2025 05:04:05 +0200", "%d/%m/%Y %H:%M:%S %z"); [dt.hour, dt.zone] }
t("strptime: mismatch raises Date::Error") { DateTime.strptime("bad", "%Y-%m-%d") }

# --- Components ---
t("minute: alias for min") { DT0.minute }
t("second: alias for sec") { DT0.second }
t("second_fraction: alias for sec_fraction") { DT_FRAC.second_fraction }
t("wday: weekday") { DT0.wday }
t("yday: day of year") { DT0.yday }
t("cwyear: cweek cwday") { [DT0.cwyear, DT0.cweek, DT0.cwday] }
t("leap?: false for 2025") { DT0.leap? }
t("zone: UTC is +00:00") { DT0.zone }

# --- new_offset ---
t("new_offset: +02:00 preserves instant") {
  dt = DT0.new_offset("+02:00")
  [dt.hour, dt.zone, dt == DT0]
}
t("new_offset: 0 converts to UTC") {
  dt = DT_OFF.new_offset(0)
  [dt.hour, dt.zone, dt == DT_OFF]
}
t("new_offset: rational -5/24") {
  dt = DT0.new_offset(Rational(-5, 24))
  [dt.day, dt.hour, dt.zone]
}
t("new_offset: does not mutate receiver") {
  DT0.new_offset("+05:00")
  DT0.hour
}

# --- Arithmetic ---
t("+: integer days") { (DT0 + 2).iso8601 }
t("+: rational 1/24 adds one hour") { (DT0 + Rational(1, 24)).iso8601 }
t("-: rational 1/1440 subtracts one minute") { (DT0 - Rational(1, 1440)).iso8601 }
t("-: datetime minus datetime returns Rational days") {
  r = DateTime.new(2025, 1, 2, 15, 4, 5) - DT0
  [r.class, r]
}
t("-: same instant across offsets is 0") { DT_OFF - DT0 }
t(">>: shifts months preserving time and offset") { (DT_OFF >> 1).iso8601 }
t("<<: shifts months backward preserving time") { (DT_OFF << 1).iso8601 }
t("next_day: preserves time") { DT0.next_day.iso8601 }
t("prev_day: preserves time") { DT0.prev_day.iso8601 }
t("next_month: clamps day preserving time") { DateTime.new(2025, 1, 31, 9, 30, 0).next_month.iso8601 }
t("next_year: clamps leap day preserving time") { DateTime.new(2024, 2, 29, 9, 30, 0).next_year.iso8601 }
t("step: half-day steps") { DT0.step(DT0 + 1, Rational(1, 2)).map(&:hour) }

# --- Comparisons ---
t("==: same instant different offsets") { DT_OFF == DT0 }
t("eql?: same instant different offsets") { DT_OFF.eql?(DT0) }
t("hash: same instant different offsets share hash") { DT_OFF.hash == DT0.hash }
t("<=>: same instant different offsets is 0") { DT_OFF <=> DT0 }
t("==: midnight UTC DateTime equals Date") { DateTime.new(2025, 1, 2, 0, 0, 0) == Date.new(2025, 1, 2) }
t("==: non-midnight DateTime not equal to Date") { DT0 == Date.new(2025, 1, 2) }
t("between?: inside range") { DT0.between?(DT0 - 1, DT0 + 1) }

# --- Formatting & conversions ---
t("strftime: full ISO with offset") { DT_OFF.strftime("%Y-%m-%dT%H:%M:%S%z %:z") }
t("strftime: fractional %L and %N") { DT_FRAC.strftime("%L %6N") }
t("iso8601: 0 digits") { DT0.iso8601(0) }
t("iso8601: 3 digits") { DT_FRAC.iso8601(3) }
t("iso8601: 6 digits") { DT_FRAC.iso8601(6) }
t("rfc3339: 3 digits") { DT_FRAC.rfc3339(3) }
t("rfc2822: format") { DT_OFF.rfc2822 }
t("httpdate: converts offset to GMT") { DT_OFF.httpdate }
t("to_date: drops time component") { d = DT_OFF.to_date; [d.class, d.to_s] }
t("to_datetime: returns self") { DT0.to_datetime.equal?(DT0) }
t("to_time: preserves instant and offset") { tm = DT_OFF.to_time; [tm.class, tm.utc_offset, tm.hour, tm.utc.to_i] }
t("deconstruct_keys: selected keys") { DT0.deconstruct_keys([:year, :hour, :min, :sec]) }
