require "time"

T_REF = Time.utc(2025, 6, 15, 12, 0, 0)
T_BASE = Time.utc(2025, 1, 2, 3, 4, 5)
T_OFF = Time.new(2025, 1, 2, 5, 4, 5, "+02:00")
T_FRAC = Time.utc(2025, 1, 2, 3, 4, 5, 123456)

# --- Time.iso8601 / Time.xmlschema ---
t("iso8601: UTC Z") { tm = Time.iso8601("2025-01-02T03:04:05Z"); [tm.utc.to_i, tm.utc_offset] }
t("iso8601: positive offset +02:00") { tm = Time.iso8601("2025-01-02T05:04:05+02:00"); [tm.hour, tm.utc_offset, tm.utc.to_i] }
t("iso8601: negative offset -05:30") { tm = Time.iso8601("2025-01-02T05:04:05-05:30"); [tm.hour, tm.min, tm.utc_offset] }
t("iso8601: microsecond fraction") { Time.iso8601("2025-01-02T03:04:05.123456Z").nsec }
t("iso8601: nanosecond fraction") { Time.iso8601("2025-01-02T03:04:05.123456789Z").nsec }
t("iso8601: leap day 2024-02-29") { Time.iso8601("2024-02-29T12:00:00Z").mday }
t("iso8601: invalid non-leap 2025-02-29 raises ArgumentError") { Time.iso8601("2025-02-29T12:00:00Z") }
t("iso8601: invalid format raises ArgumentError") { Time.iso8601("not-iso") }
t("iso8601: invalid hour 24 raises ArgumentError") { Time.iso8601("2025-01-02T24:00:00Z") }
t("xmlschema: parses fractional offset") { tm = Time.xmlschema("2025-01-02T05:04:05.5+02:00"); [tm.utc_offset, tm.nsec] }
t("xmlschema: invalid raises ArgumentError") { Time.xmlschema("bad") }

# --- Time.rfc2822 / Time.rfc822 ---
t("rfc2822: GMT format") { Time.rfc2822("Thu, 02 Jan 2025 03:04:05 GMT").utc.to_i }
t("rfc2822: UTC format") { Time.rfc2822("Thu, 02 Jan 2025 03:04:05 UTC").utc.to_i }
t("rfc2822: numeric offset +0200") { tm = Time.rfc2822("Thu, 02 Jan 2025 05:04:05 +0200"); [tm.hour, tm.utc_offset, tm.utc.to_i] }
t("rfc2822: negative offset -0500") { tm = Time.rfc2822("Wed, 01 Jan 2025 22:04:05 -0500"); [tm.utc_offset, tm.utc.to_i] }
t("rfc2822: EST zone") { Time.rfc2822("Wed, 01 Jan 2025 22:04:05 EST").utc.to_i }
t("rfc2822: PST zone") { Time.rfc2822("Wed, 01 Jan 2025 19:04:05 PST").utc.to_i }
t("rfc2822: two-digit year") { Time.rfc2822("Thu, 02 Jan 25 03:04:05 +0000").year }
t("rfc2822: invalid raises ArgumentError") { Time.rfc2822("garbage") }
t("rfc822: alias works") { Time.rfc822("Thu, 02 Jan 2025 03:04:05 +0000").utc.to_i }

# --- Time.httpdate ---
t("httpdate: IMF-fixdate") { Time.httpdate("Thu, 02 Jan 2025 03:04:05 GMT").utc.to_i }
t("httpdate: RFC 850 format") { Time.httpdate("Thursday, 02-Jan-25 03:04:05 GMT").utc.to_i }
t("httpdate: asctime format") { Time.httpdate("Thu Jan  2 03:04:05 2025").utc.to_i }
t("httpdate: invalid raises ArgumentError") { Time.httpdate("not a date") }
t("httpdate: non-GMT raises ArgumentError") { Time.httpdate("Thu, 02 Jan 2025 03:04:05 EST") }

# --- Time.parse ---
t("parse: ISO8601 Z") { Time.parse("2025-01-02T03:04:05Z").utc.to_i }
t("parse: ISO8601 offset") { tm = Time.parse("2025-01-02T05:04:05+02:00"); [tm.utc_offset, tm.utc.to_i] }
t("parse: space-separated UTC") { Time.parse("2025-01-02 03:04:05 UTC").utc.to_i }
t("parse: slash format with offset") { Time.parse("2025/01/02 05:04:05 +0200").utc.to_i }
t("parse: named month UTC") { Time.parse("Jan 2, 2025 03:04:05 UTC").utc.to_i }
t("parse: RFC2822 string") { Time.parse("Thu, 02 Jan 2025 03:04:05 GMT").utc.to_i }
t("parse: fractional seconds") { Time.parse("2025-01-02 03:04:05.750 UTC").nsec }
t("parse: partial time uses now date") {
  tm = Time.parse("14:30:00 +00:00", T_REF)
  [tm.year, tm.month, tm.day, tm.hour, tm.min]
}
t("parse: date only with UTC now") {
  tm = Time.parse("2025-03-04 +00:00", T_REF)
  [tm.year, tm.month, tm.day, tm.hour, tm.min]
}
t("parse: invalid string raises ArgumentError") { Time.parse("xyzzy") }
t("parse: empty string raises ArgumentError") { Time.parse("", T_REF) }
t("parse: block yields year") {
  Time.parse("25-01-02 03:04:05 +0000") { |y| y + 2000 }.year
}

# --- Time.strptime ---
t("strptime: full date time and %z") {
  tm = Time.strptime("2025-01-02 05:04:05 +0200", "%Y-%m-%d %H:%M:%S %z")
  [tm.hour, tm.utc_offset, tm.utc.to_i]
}
t("strptime: day/month/year order") {
  tm = Time.strptime("02/03/2025 10:20 +0000", "%d/%m/%Y %H:%M %z")
  [tm.year, tm.month, tm.day, tm.hour, tm.min]
}
t("strptime: %s epoch seconds") { Time.strptime("1735787045", "%s").utc.to_i }
t("strptime: %Y-%j day of year") {
  tm = Time.strptime("2024-060 +0000", "%Y-%j %z")
  [tm.month, tm.day]
}
t("strptime: %G-W%V-%u ISO week") {
  tm = Time.strptime("2025-W01-4 +0000", "%G-W%V-%u %z")
  [tm.year, tm.month, tm.day]
}
t("strptime: 12-hour %I:%M %p") {
  tm = Time.strptime("2025-01-02 03:15 PM +0000", "%Y-%m-%d %I:%M %p %z")
  [tm.hour, tm.min]
}
t("strptime: fractional %L milliseconds") {
  Time.strptime("2025-01-02 03:04:05.250 +0000", "%Y-%m-%d %H:%M:%S.%L %z").nsec
}
t("strptime: fractional %N nanoseconds") {
  Time.strptime("2025-01-02 03:04:05.123456789 +0000", "%Y-%m-%d %H:%M:%S.%N %z").nsec
}
t("strptime: mismatch raises ArgumentError") {
  Time.strptime("not-matching", "%Y-%m-%d %H:%M:%S")
}
t("strptime: uses explicit now for missing fields") {
  tm = Time.strptime("08:15 +0000", "%H:%M %z", T_REF)
  [tm.year, tm.month, tm.day, tm.hour, tm.min]
}

# --- Instance formatters & round-trips ---
t("inst iso8601: UTC default") { T_BASE.iso8601 }
t("inst iso8601: offset default") { T_OFF.iso8601 }
t("inst iso8601: 3 fraction digits") { T_FRAC.iso8601(3) }
t("inst iso8601: 6 fraction digits") { T_FRAC.iso8601(6) }
t("inst iso8601: 9 fraction digits") { T_FRAC.iso8601(9) }
t("inst xmlschema: 3 fraction digits") { T_FRAC.xmlschema(3) }
t("inst rfc2822: UTC") { T_BASE.rfc2822 }
t("inst rfc2822: offset +0200") { T_OFF.rfc2822 }
t("inst rfc822: matches rfc2822") { T_BASE.rfc822 == T_BASE.rfc2822 }
t("inst httpdate: UTC") { T_BASE.httpdate }
t("inst httpdate: converts offset to GMT") { T_OFF.httpdate }
t("roundtrip: iso8601 with usec") { Time.iso8601(T_FRAC.iso8601(6)) == T_FRAC }
t("roundtrip: rfc2822") { Time.rfc2822(T_OFF.rfc2822) == T_OFF }
t("roundtrip: httpdate") { Time.httpdate(T_OFF.httpdate) == T_OFF }
t("roundtrip: xmlschema") { Time.xmlschema(T_FRAC.xmlschema(6)) == T_FRAC }
t("chain: parse getlocal iso8601") { Time.parse("2025-01-02T03:04:05Z").getlocal("+05:30").iso8601 }
t("zone_offset: EST and UTC") { [Time.zone_offset("EST"), Time.zone_offset("UTC")] }
t("zone_offset: +02:00 and -0530") { [Time.zone_offset("+02:00"), Time.zone_offset("-0530")] }
