# class: Time
T = Time.utc(2025, 1, 2, 3, 4, 5, 123456)
TL = Time.new(2025, 6, 15, 12, 30, 45, "+02:00")

t("+: add seconds") { (T + 60).to_i - T.to_i }
t("-: diff seconds") { [T - (T - 10), (T - 10).to_i - T.to_i] }
t("<=>: compare") { [T <=> (T + 1), T <=> T, (T + 1) <=> T, T <=> "x"] }
t("asctime: basic") { T.asctime }
t("at: basic") { [Time.at(0).utc.to_i, Time.at(1000, 500, :millisecond).utc.usec] }
t("ceil: missing check") { T.ceil }
t("ctime: alias") { T.ctime }
t("day: basic") { T.day }
t("deconstruct_keys: missing check") { T.deconstruct_keys([:year]) }
t("dst?: basic") { [T.dst?, TL.dst?] }
t("eql?: basic") { [T.eql?(T.dup), T.eql?(T + 1)] }
t("floor: missing check") { T.floor }
t("friday?: basic") { [T.friday?, Time.utc(2025, 1, 3).friday?] }
t("getgm: basic") { [TL.getgm.utc?, TL.getgm.hour] }
t("getlocal: basic") { [T.getlocal("+02:00").hour, T.getlocal("+02:00").utc_offset] }
t("getutc: alias") { TL.getutc.utc? }
t("gm: basic") { Time.gm(2025, 1, 2, 3, 4, 5).to_i }
t("gmt?: alias") { [T.gmt?, TL.gmt?] }
t("gmt_offset: basic") { [T.gmt_offset, TL.gmt_offset] }
t("gmtime: basic") { t = TL.dup; [t.gmtime.utc?, t.utc?] }
t("gmtoff: alias") { TL.gmtoff }
t("hash: stable") { [T.hash == T.dup.hash, T.hash.is_a?(Integer)] }
t("hour: basic") { T.hour }
t("inspect: basic") { T.inspect }
t("isdst: alias") { T.isdst }
t("iso8601: missing check") { T.iso8601 }
t("local: basic") { Time.local(2025, 1, 2, 3, 4, 5).is_a?(Time) }
t("localtime: basic") { t = T.dup; [t.localtime("+02:00").hour, t.utc_offset] }
t("mday: alias") { T.mday }
t("min: basic") { T.min }
t("mktime: alias") { Time.mktime(2025, 1, 2).is_a?(Time) }
t("mon: alias") { T.mon }
t("monday?: basic") { [T.monday?, Time.utc(2025, 1, 6).monday?] }
t("month: basic") { T.month }
t("now: is Time") { Time.now.is_a?(Time) }
t("nsec: basic") { T.nsec }
t("round: missing check") { T.round }
t("saturday?: basic") { [T.saturday?, Time.utc(2025, 1, 4).saturday?] }
t("sec: basic") { T.sec }
t("strftime: basic") { T.strftime("%Y-%m-%d %H:%M:%S") }
t("subsec: basic") { T.subsec.to_f.round(6) }
t("sunday?: basic") { [T.sunday?, Time.utc(2025, 1, 5).sunday?] }
t("thursday?: basic") { [T.thursday?, Time.utc(2025, 1, 2).thursday?] }
t("to_a: basic") { T.to_a }
t("to_f: basic") { T.to_f }
t("to_i: basic") { T.to_i }
t("to_r: missing check") { T.to_r }
t("to_s: basic") { T.to_s }
t("tuesday?: basic") { [T.tuesday?, Time.utc(2025, 1, 7).tuesday?] }
t("tv_nsec: alias") { T.tv_nsec }
t("tv_sec: alias") { T.tv_sec }
t("tv_usec: alias") { T.tv_usec }
t("usec: basic") { T.usec }
t("utc: basic") { Time.utc(2025, 1, 2, 3, 4, 5).to_i }
t("utc?: basic") { [T.utc?, TL.utc?] }
t("utc_offset: basic") { [T.utc_offset, TL.utc_offset] }
t("wday: basic") { T.wday }
t("wednesday?: basic") { [T.wednesday?, Time.utc(2025, 1, 1).wednesday?] }
t("xmlschema: missing check") { T.xmlschema }
t("yday: basic") { T.yday }
t("year: basic") { T.year }
t("zone: basic") { [T.zone, TL.zone.is_a?(String) || TL.zone.nil?] }
