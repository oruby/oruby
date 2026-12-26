# Hard cases for Time (no # class: header; all deterministic UTC / fixed offsets)

class SubTime < Time; end

T0 = Time.utc(2025, 1, 2, 3, 4, 5, 123456)
T_OFF = Time.new(2025, 1, 2, 5, 4, 5, "+02:00")
T_UTC = Time.utc(2025, 1, 2, 3, 4, 5)

# --- Constructors: utc / at / new ---
t("utc: basic components") { [T0.year, T0.mon, T0.mday, T0.hour, T0.min, T0.sec, T0.usec] }
t("at: integer epoch") { Time.at(0, in: "UTC").iso8601 }
t("at: negative pre-1970 epoch") { Time.at(-86400, in: "UTC").iso8601 }
t("at: rational subsecond") { Time.at(Rational(3, 2), in: "UTC").nsec }
t("at: usec unit") { Time.at(1, 500, :usec, in: "UTC").nsec }
t("at: nsec unit") { Time.at(1, 789, :nsec, in: "UTC").nsec }
t("at: millisecond unit") { Time.at(1, 250, :millisecond, in: "UTC").nsec }
t("at: in fixed offset") { t = Time.at(0, in: "+05:30"); [t.hour, t.min, t.utc_offset] }
t("new: fractional seconds") { Time.new(2025, 6, 1, 12, 0, Rational(5, 2), in: "UTC").subsec }
t("new: fixed offset string") { t = Time.new(2025, 1, 2, 10, 0, 0, "+02:00"); [t.hour, t.utc_offset, t.getutc.hour] }
t("new: negative offset seconds") { t = Time.new(2025, 1, 2, 10, 0, 0, -18000); [t.hour, t.utc_offset] }
t("new: ISO8601 string") { Time.new("2025-03-04T05:06:07+02:00").getutc.iso8601 }
t("new: leap day 2024-02-29 valid") { Time.utc(2024, 2, 29).mday }
t("new: non-leap 2025-02-29 raises ArgumentError") { Time.utc(2025, 2, 29) }
t("new: invalid month raises ArgumentError") { Time.utc(2025, 13, 1) }

# --- Arithmetic ---
t("+: integer seconds") { (T_UTC + 3600).iso8601 }
t("+: float fractional seconds") { (T_UTC + 0.25).nsec }
t("+: rational seconds") { (T_UTC + Rational(1, 4)).nsec }
t("-: integer seconds") { (T_UTC - 60).iso8601 }
t("-: time minus time returns float") { Time.utc(2025, 1, 2, 3, 4, 10) - T_UTC }
t("-: time across offsets same instant is 0.0") { T_OFF - T_UTC }
t("+: time plus time raises TypeError") { T_UTC + T_UTC }
t("+: negative seconds") { (T_UTC + (-5)).sec }

# --- Equality & comparison across offsets ---
t("==: same instant different offsets") { T_OFF == T_UTC }
t("eql?: same instant different offsets") { T_OFF.eql?(T_UTC) }
t("hash: same instant different offsets equal") { T_OFF.hash == T_UTC.hash }
t("<=>: same instant different offsets is 0") { T_OFF <=> T_UTC }
t("<=>: earlier vs later") { Time.utc(2025, 1, 1) <=> Time.utc(2025, 1, 2) }
t("<=>: non-Time returns nil") { T_UTC <=> 123 }
t("==: subsecond difference") { Time.utc(2025, 1, 1, 0, 0, 0, 1) == Time.utc(2025, 1, 1, 0, 0, 0, 2) }

# --- Subseconds & rounding ---
t("nsec: matches usec * 1000") { T0.nsec }
t("subsec: returns Rational") { T0.subsec }
t("round: 0 digits") { T0.round.iso8601 }
t("round: 3 digits") { Time.utc(2025, 1, 1, 0, 0, 0, 123600).round(3).nsec }
t("round: carries across second") { Time.utc(2025, 1, 1, 0, 0, 59, 600000).round.iso8601 }
t("ceil: 0 digits") { T0.ceil.iso8601 }
t("ceil: 2 digits") { Time.utc(2025, 1, 1, 0, 0, 0, 121000).ceil(2).nsec }
t("floor: 0 digits") { T0.floor.iso8601 }
t("floor: 2 digits") { Time.utc(2025, 1, 1, 0, 0, 0, 129000).floor(2).nsec }

# --- Conversions & serialization ---
t("to_i: epoch seconds") { Time.utc(1970, 1, 1, 0, 1, 0).to_i }
t("to_f: fractional epoch") { Time.utc(1970, 1, 1, 0, 0, 1, 500000).to_f }
t("to_r: exact rational") { Time.utc(1970, 1, 1, 0, 0, 1, 500000).to_r }
t("to_a: utc components") { T_UTC.to_a }
t("iso8601: default") { T_UTC.iso8601 }
t("iso8601: with fractional digits") { T0.iso8601(3) }
t("xmlschema: matches iso8601") { T0.xmlschema(3) }
t("deconstruct_keys: selected keys") { T_UTC.deconstruct_keys([:year, :month, :day, :hour]) }
t("deconstruct_keys: nil returns all") { T_UTC.deconstruct_keys(nil)[:year] }

# --- Timezone conversion ---
t("getlocal: fixed offset string +02:00") { t = T_UTC.getlocal("+02:00"); [t.hour, t.utc_offset] }
t("getlocal: negative offset -05:30") { t = T_UTC.getlocal("-05:30"); [t.hour, t.min, t.utc_offset] }
t("localtime: mutates to fixed offset") {
  t = T_UTC.dup
  t.localtime("+02:00")
  [t.hour, t.utc_offset]
}
t("getutc: converts offset to UTC") { t = T_OFF.getutc; [t.hour, t.utc_offset, t.utc?] }
t("utc: mutates offset to UTC") {
  t = T_OFF.dup
  t.utc
  [t.hour, t.utc_offset, t.utc?]
}
t("gmtime: returns self") {
  t = T_OFF.dup
  t.gmtime.equal?(t)
}
t("utc?: false for fixed offset") { T_OFF.utc? }
t("dst?: false for UTC") { T_UTC.dst? }

# --- strftime ---
t("strftime: full ISO date and time") { T_UTC.strftime("%Y-%m-%d %H:%M:%S") }
t("strftime: %N nanoseconds") { T0.strftime("%N") }
t("strftime: %6N microseconds") { T0.strftime("%6N") }
t("strftime: %L milliseconds") { T0.strftime("%L") }
t("strftime: %z %:z %::z on offset") { T_OFF.strftime("%z %:z %::z") }
t("strftime: %z on UTC") { T_UTC.strftime("%z") }
t("strftime: %s epoch") { Time.utc(1970, 1, 1, 0, 0, 42).strftime("%s") }
t("strftime: %V ISO week and %G ISO year") { Time.utc(2025, 1, 1).strftime("%G-W%V") }
t("strftime: %p %P am/pm") { T_UTC.strftime("%p %P") }
t("strftime: %-d %_d %^b flags") { T_UTC.strftime("%-d|%3_d|%^b") }

# --- Weekday predicates & date fields ---
t("thursday?: 2025-01-02 is Thursday") { T_UTC.thursday? }
t("sunday?: 2025-01-02 is not Sunday") { T_UTC.sunday? }
t("yday: 2025-01-02 is 2") { T_UTC.yday }
t("wday: 2025-01-02 is 4") { T_UTC.wday }

# --- Frozen, dup/clone, subclass ---
t("utc: frozen raises FrozenError") { T_OFF.dup.freeze.utc }
t("localtime: frozen raises FrozenError") { T_UTC.dup.freeze.localtime("+02:00") }
t("dup: preserves offset and subsec") { d = Time.new(2025, 1, 2, 5, 4, 5.5, "+02:00").dup; [d.utc_offset, d.nsec] }
t("subclass: + returns SubTime or Time") { (SubTime.utc(2025, 1, 1) + 1).class }
