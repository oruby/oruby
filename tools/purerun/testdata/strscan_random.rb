# Seeded random and edge-case test for StringScanner covering all public
# methods (excluding removed Ruby 4.1 aliases clear/empty?/getbyte/peep/restsize),
# fixed_anchor true/false, ASCII/UTF-8/broken UTF-8/EUC-JP/BINARY/UTF-16LE,
# mid-character positions, and string mutations between calls.
require "strscan"

class Rnd
  def initialize(seed) = @s = seed
  def n(k)
    @s = (@s * 1103515245 + 12345) & 0x7fffffff
    (@s >> 8) % k
  end
end

def norm(v)
  case v
  when String then [v.b, v.encoding.to_s]
  when Array then v.map { norm(_1) }
  when Hash then v.transform_values { norm(_1) }
  when StringScanner then [:sc, v.pos, v.matched?, v.fixed_anchor?]
  else v
  end
end

def run_sc(label, seed, init_str, fixed)
  r = Rnd.new(seed)
  s = init_str.dup
  sc = StringScanner.new(s, fixed_anchor: fixed)
  pats = [/\w+/, /./m, /\Aab/, /^a/, /(?<=a)b/, //, /\G\w/, /\z/, /(?<x>\w)(?<y>q)?/, "ab", " ", ""]
  36.times do |step|
    op = r.n(33)
    res = begin
      case op
      when 0 then sc.scan(pats[r.n(pats.size)])
      when 1 then sc.scan_until(pats[r.n(pats.size)])
      when 2 then sc.skip(pats[r.n(pats.size)])
      when 3 then sc.skip_until(pats[r.n(pats.size)])
      when 4 then sc.match?(pats[r.n(pats.size)])
      when 5 then sc.check(pats[r.n(pats.size)])
      when 6 then sc.check_until(pats[r.n(pats.size)])
      when 7 then sc.exist?(pats[r.n(pats.size)])
      when 8 then sc.scan_full(pats[r.n(pats.size)], r.n(2) == 0, r.n(2) == 0)
      when 9 then sc.search_full(pats[r.n(pats.size)], r.n(2) == 0, r.n(2) == 0)
      when 10 then sc.getch
      when 11 then sc.get_byte
      when 12 then sc.scan_byte
      when 13 then sc.peek(r.n(5))
      when 14 then sc.peek_byte
      when 15 then sc.scan_integer
      when 16 then sc.scan_integer(base: 16)
      when 17 then sc.unscan
      when 18 then sc.pos = r.n(sc.string.bytesize + 2)
      when 19 then sc.reset
      when 20 then sc.terminate
      when 21 then sc.string = (+"12ab 0x1f\ncd").force_encoding(sc.string.encoding)
      when 22 then sc << (" xy".dup.force_encoding(sc.string.encoding))
      when 23 then sc[r.n(3) - 1]
      when 24 then sc.captures
      when 25 then sc.values_at(0, 1, -1)
      when 26 then sc.named_captures
      when 27 then sc.pre_match
      when 28 then sc.post_match
      when 29 then sc.charpos
      when 30 then sc.bol?
      when 31 then sc.rest
      when 32
        d = sc.dup
        [d.pos, d.fixed_anchor?, d.named_captures]
      end
    rescue Exception => e
      "#{e.class}: #{e.message}"
    end
    t("#{label} #{step} op#{op}") { [norm(res), sc.pos, sc.matched?, sc.matched_size] } if step % 3 == 0
  end
  t("#{label} final") { [sc.pos, sc.string.b, sc.named_captures.transform_values { norm(_1) }] }
end

u8  = "é日 ab 42 0x1f\ncd"
euc = "\xA4\xA2 ab 42\ncd".dup.force_encoding("EUC-JP")
bin = "\xFF ab 42\ncd".dup.force_encoding("BINARY")
asc = "ab 42 0x1f\ncd".dup.force_encoding("US-ASCII")
brk = "\xFFab \xE3\x81 42"
u16 = "ab 42 c".encode("UTF-16LE")

run_sc("u8-f",  11, u8,  false)
run_sc("u8-t",  12, u8,  true)
run_sc("euc-f", 21, euc, false)
run_sc("euc-t", 22, euc, true)
run_sc("bin-f", 31, bin, false)
run_sc("bin-t", 32, bin, true)
run_sc("brk-f", 51, brk, false)
run_sc("u16-f", 61, u16, false)

# Edge cases from strscan.c
t("dup clears fixed_anchor/regex") do
  sc = StringScanner.new("abc", fixed_anchor: true)
  sc.scan(/(?<a>a)/)
  d = sc.dup
  [d.fixed_anchor?, d.named_captures, (d[:a] rescue $!.class), d.pos]
end
t("uninit inspect/pos") do
  sc = StringScanner.allocate
  [sc.inspect, (sc.pos rescue [$!.class, $!.message])]
end
t("peek neg at eos") do
  sc = StringScanner.new("abc")
  sc.terminate
  sc.peek(-1)
end
t("hex 0X vs 0x") do
  [StringScanner.new("0X10").scan_integer(base: 16), StringScanner.new("0x10").scan_integer(base: 16)]
end
t("scan non-string raises TypeError") do
  sc = StringScanner.new("abc")
  sc.scan(123) rescue [$!.class, $!.message]
end
t("mid-char u8/euc/u16") do
  [
    ["é日 ab\n", false],
    ["é日 ab\n", true],
    ["\xA4\xA2 ab\n".dup.force_encoding("EUC-JP"), false],
    ["ab c".encode("UTF-16LE"), false],
  ].map do |str, fx|
    sc = StringScanner.new(str, fixed_anchor: fx)
    sc.pos = 1
    [sc.check(/./m), sc.check(//), sc.check_until("ab"), sc.bol?]
  end
end
t("string= returns coerced") do
  o = Object.new
  def o.to_str; +"xyz"; end
  sc = StringScanner.new("a")
  r = (sc.string = o)
  [r, sc.pos, sc.matched?]
end
t("named_captures after failed match") do
  sc = StringScanner.new("nope")
  sc.match?(/(?<w>\w+)(?<d>\d+)/)
  sc.scan(/(?<z>zzz)/)
  [sc.matched?, sc.named_captures]
end
t("scan_integer clears match before enc check") do
  sc = StringScanner.new("ab".encode("UTF-16LE"))
  sc.getch
  r = (sc.scan_integer rescue $!.class)
  [r, sc.matched?]
end
t("bol? past end") do
  sc = StringScanner.new(+"abcd")
  sc.pos = 4
  sc.string.clear
  sc.bol?
end
t("force_encoding between calls") do
  s = +"é"
  sc = StringScanner.new(s)
  r1 = norm(sc.check(/./m))
  s.force_encoding("BINARY")
  r2 = norm(sc.check(/./m))
  [r1, r2]
end
