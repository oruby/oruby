require "date"

D0 = Date.new(2025, 1, 2)
D_LEAP = Date.new(2024, 2, 29)

# --- Constructors: new / civil / ordinal / commercial / jd / mjd ---
t("new: basic components") { [D0.year, D0.month, D0.day] }
t("new: default date is -4712-01-01") { d = Date.new; [d.year, d.month, d.day] }
t("new: negative month and day count from end") { d = Date.new(2025, -1, -1); [d.year, d.month, d.day] }
t("new: leap day 2024-02-29 valid") { [D_LEAP.year, D_LEAP.month, D_LEAP.day, D_LEAP.leap?] }
t("new: non-leap 2025-02-29 raises Date::Error") { Date.new(2025, 2, 29) }
t("new: invalid month 13 raises Date::Error") { Date.new(2025, 13, 1) }
t("civil: alias for new") { Date.civil(2025, 6, 15).to_s }
t("valid_date?: true and false") { [Date.valid_date?(2024, 2, 29), Date.valid_date?(2025, 2, 29)] }
t("ordinal: leap year day 366") { Date.ordinal(2024, 366).to_s }
t("ordinal: non-leap year day 366 raises Date::Error") { Date.ordinal(2025, 366) }
t("ordinal: negative day counts from end") { Date.ordinal(2025, -1).to_s }
t("commercial: ISO week date") { d = Date.commercial(2020, 53, 7); [d.to_s, d.cwyear, d.cweek, d.cwday] }
t("commercial: invalid week 53 raises Date::Error") { Date.commercial(2025, 53, 1) }
t("jd: roundtrip julian day number") { Date.jd(D0.jd) == D0 }
t("mjd: roundtrip modified julian day") { Date.new(1858, 11, 17).mjd }
t("ld: Lilian day number") { Date.new(1582, 10, 15).ld }

# --- Parsing ---
t("parse: ISO string") { Date.parse("2025-03-04").to_s }
t("parse: compact ISO string") { Date.parse("20250304").to_s }
t("parse: named month") { Date.parse("4 Mar 2025").to_s }
t("parse: invalid string raises Date::Error") { Date.parse("not-a-date") }
t("iso8601: valid date") { Date.iso8601("2025-07-08").to_s }
t("iso8601: invalid raises Date::Error") { Date.iso8601("2025-99-01") }
t("rfc3339: date portion") { Date.rfc3339("2025-01-02T03:04:05Z").to_s }
t("rfc2822: standard format") { Date.rfc2822("Thu, 02 Jan 2025 03:04:05 GMT").to_s }
t("httpdate: standard format") { Date.httpdate("Thu, 02 Jan 2025 03:04:05 GMT").to_s }
t("xmlschema: valid date") { Date.xmlschema("2025-01-02").to_s }
t("strptime: custom format") { Date.strptime("02/03/2025", "%d/%m/%Y").to_s }
t("strptime: mismatch raises Date::Error") { Date.strptime("2025-03-02", "%d/%m/%Y") }
t("strptime: two-digit year default comp true") { Date.strptime("25-01-02", "%y-%m-%d").year }
t("_parse: returns component hash") { h = Date._parse("2025-01-02"); [h[:year], h[:mon], h[:mday]] }

# --- Arithmetic & month/year shifts ---
t("+: adds integer days") { (D0 + 10).to_s }
t("+: adds negative integer days") { (D0 + (-2)).to_s }
t("-: subtracts integer days") { (D0 - 2).to_s }
t("-: date minus date returns Rational") { r = Date.new(2025, 1, 10) - D0; [r.class, r] }
t(">>: shifts months forward clamping end of month") { (Date.new(2025, 1, 31) >> 1).to_s }
t(">>: leap year February clamp") { (Date.new(2024, 1, 31) >> 1).to_s }
t("<<: shifts months backward") { (Date.new(2025, 3, 31) << 1).to_s }
t("next_day: with count") { D0.next_day(5).to_s }
t("prev_day: with count") { D0.prev_day(2).to_s }
t("next_month: clamps to month end") { Date.new(2025, 1, 31).next_month.to_s }
t("prev_month: wraps year boundary") { Date.new(2025, 1, 15).prev_month.to_s }
t("next_year: clamps leap day") { D_LEAP.next_year.to_s }
t("prev_year: clamps leap day") { D_LEAP.prev_year.to_s }
t("succ: advances one day") { D0.succ.to_s }
t("next: alias for succ") { D0.next.to_s }

# --- step / upto / downto ---
t("step: with positive step") { D0.step(Date.new(2025, 1, 6), 2).map(&:day) }
t("step: with negative step") { Date.new(2025, 1, 6).step(D0, -2).map(&:day) }
t("step: empty when start > stop with positive step") { Date.new(2025, 1, 6).step(D0, 1).to_a }
t("upto: break with value") { D0.upto(Date.new(2025, 1, 10)) { |d| break d.day if d.day == 4 } }
t("downto: collects descending days") { Date.new(2025, 1, 4).downto(D0).map(&:day) }
t("step: without block returns Enumerator") { D0.step(Date.new(2025, 1, 5), 2).class }

# --- Components & predicates ---
t("yday: day of year") { Date.new(2024, 3, 1).yday }
t("wday: weekday 0=Sunday") { D0.wday }
t("cwday: ISO weekday 1=Monday") { D0.cwday }
t("cweek: ISO week number") { D0.cweek }
t("leap?: century rules 1900 vs 2000") { [Date.new(1900, 1, 1).leap?, Date.new(2000, 1, 1).leap?] }
t("gregorian?: modern date is true") { D0.gregorian? }
t("julian?: pre-1582 date is true") { Date.new(1582, 10, 4).julian? }
t("thursday?: 2025-01-02 is Thursday") { D0.thursday? }
t("sunday?: 2025-01-02 is not Sunday") { D0.sunday? }

# --- Formatting / conversion / comparisons ---
t("strftime: ISO date and week") { D0.strftime("%Y-%m-%d %G-W%V-%u %j") }
t("strftime: weekday and month names") { D0.strftime("%a %A %b %B") }
t("iso8601: matches to_s") { D0.iso8601 == D0.to_s }
t("rfc2822: format") { D0.rfc2822 }
t("httpdate: format") { D0.httpdate }
t("to_date: returns self") { D0.to_date.equal?(D0) }
t("to_datetime: midnight UTC") { dt = D0.to_datetime; [dt.class, dt.hour, dt.min, dt.sec, dt.offset] }
t("to_time: year month day match") { tm = D0.to_time; [tm.year, tm.month, tm.day] }
t("deconstruct_keys: selected keys") { D0.deconstruct_keys([:year, :month, :day]) }
t("==: equal dates") { Date.new(2025, 1, 2) == D0 }
t("eql?: equal dates") { Date.new(2025, 1, 2).eql?(D0) }
t("hash: equal dates share hash") { Date.new(2025, 1, 2).hash == D0.hash }
t("<=>: non-Date returns nil") { D0 <=> "2025-01-02" }
t("range: iterates days inclusively") { (D0..Date.new(2025, 1, 4)).map(&:day) }
