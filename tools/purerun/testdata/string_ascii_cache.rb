# A String remembers whether it is ASCII. Every way to change one must keep
# that right: random changes, each checked against a String made anew of the
# same bytes, which remembers nothing.
class Rnd
  def initialize(s) = @s = s
  def n(m) = (@s = (@s * 1103515245 + 12345) % 2147483648) / 65536 % m
end

ADDS = ["a", "xyz", "é", "\xE3".b.force_encoding("UTF-8"), "日本", "q" * 40, "é" * 30, "", " "]
OPS = {
  append: ->(s, r) { s << ADDS[r.n(9)] },
  concat: ->(s, r) { s.concat(ADDS[r.n(9)], ADDS[r.n(9)]) },
  codepoint: ->(s, r) { s << [65, 233, 0x3042][r.n(3)] if s.valid_encoding? },
  interp: ->(s, r) { s << "#{r.n(1000)}#{ADDS[r.n(9)]}" },
  setbyte: ->(s, r) { s.setbyte(r.n(s.bytesize), [65, 200, 0xC3, 0x7F][r.n(4)]) unless s.empty? },
  aset: ->(s, r) { s[r.n(s.size)] = ADDS[r.n(9)] unless s.empty? },
  aset2: ->(s, r) { s[r.n(s.size), r.n(4)] = ADDS[r.n(9)] unless s.empty? },
  insert: ->(s, r) { s.insert(r.n(s.size + 1), ADDS[r.n(9)]) },
  prepend: ->(s, r) { s.prepend(ADDS[r.n(9)]) },
  bytesplice: ->(s, r) { s.bytesplice(0, 0, ADDS[r.n(3)]) },
  append_bytes: ->(s, r) { s.append_as_bytes(ADDS[r.n(9)], r.n(256)) },
  replace: ->(s, r) { s.replace(ADDS[r.n(9)] * (r.n(20) + 1)) },
  chop: ->(s, r) { s.chop! if s.valid_encoding? },
  slice: ->(s, r) { s[r.n(3), r.n(5)] = "" if s.size > 3 },
  upcase: ->(s, r) { s.upcase! if s.valid_encoding? },
  swapcase: ->(s, r) { s.swapcase! if s.valid_encoding? },
  reverse: ->(s, r) { s.reverse! if s.valid_encoding? },
  scrub: ->(s, r) { s.scrub!("") },
  tr: ->(s, r) { s.tr!("aé", "éa") if s.valid_encoding? },
  delete: ->(s, r) { s.delete!("é") if s.valid_encoding? },
  gsub: ->(s, r) { s.gsub!("a", "ü") if s.valid_encoding? },
  sub: ->(s, r) { s.sub!("é", "e") if s.valid_encoding? },
  squeeze: ->(s, r) { s.squeeze! if s.valid_encoding? },
  ljust: ->(s, r) { s.replace(s.ljust(s.size + 3, "é")) if s.valid_encoding? },
  binary: ->(s, r) { s.force_encoding("BINARY"); s.ascii_only?; s.size; s << "z"; s.force_encoding("UTF-8") },
  usascii: ->(s, r) { s.force_encoding("US-ASCII"); s.ascii_only?; s.valid_encoding?; s.force_encoding("UTF-8") },
  sjis: ->(s, r) { s.force_encoding("Shift_JIS"); s.valid_encoding?; s.ascii_only?; s.size; s.force_encoding("UTF-8") },
  utf16: ->(s, r) { s.force_encoding("UTF-16LE"); s.ascii_only?; s.valid_encoding?; s.size; s.force_encoding("UTF-8") },
  clear: ->(s, r) { s.clear if r.n(4) == 0 },
  # not slice!: MRI 4.1.0-preview1 itself forgets to look again after that
  shrink: ->(s, r) { s.replace(s[0, 20]) if s.size > 400 },
}

def look(s)
  k = s.size
  [s.ascii_only?, s.valid_encoding?, k, s[k / 2], s[k / 3, 5], s[2..6], s[-2], s.slice(1, 300), s.index("a", k / 4),
   (s.index("é") unless s.encoding == Encoding::BINARY), s.rindex("a"), s.valid_encoding? ? s.center(3).bytesize : 0, s.byteslice(0, 300).ascii_only?]
rescue ArgumentError, IndexError, EncodingError => e
  [e.class]
end

def anew(s) = s.bytes.pack("C*").force_encoding(s.encoding)

bad = 0
sum = 0
6.times do |seed|
  r = Rnd.new(seed * 7919 + 1)
  s = +"start"
  kept = []
  600.times do |i|
    name = OPS.keys[r.n(OPS.size)]
    look(s) if r.n(3) > 0
    if r.n(8) == 0
      c = [s.dup, s.byteslice(0, 300), s[0, 400], s.clone, +"" << s, s.b][r.n(6)]
      kept << [c, c.bytes]
      kept.shift if kept.size > 5
    end
    OPS[name].call(s, r)
    a, b = look(s), look(anew(s))
    if a != b
      bad += 1
      puts "seed #{seed} step #{i} #{name} => #{a.inspect[0, 200]} for #{b.inspect[0, 200]}" if bad < 5
    end
    kept.each do |c, was|
      next if c.bytes == was && c.ascii_only? == was.all? { |x| x < 128 } && look(c) == look(anew(c))
      bad += 1
      puts "seed #{seed} step #{i} #{name} => a copy changed" if bad < 5
    end
    a.each { |x| x.to_s.each_byte { |y| sum = (sum * 31 + y) % 1_000_000_007 } }
  end
  puts "seed #{seed} => #{"#{s.bytesize} bytes, #{s.ascii_only?}, #{sum}".inspect}"
end
puts "bad => #{(bad).to_s.inspect}"

b = ("ab" * 50).b
puts "binary => #{([b.ascii_only?, b.encoding, (b << 200).ascii_only?, b.size, b[100].bytes]).to_s.inspect}"
e = ("ab" * 50).encode("UTF-16LE")
puts "utf-16 => #{([e.ascii_only?, e.size, e[3, 2].encode("UTF-8"), e.valid_encoding?]).to_s.inspect}"
j = ("ab" * 50 + "あ").encode("EUC-JP")
puts "euc-jp => #{([j.ascii_only?, j.valid_encoding?, j.size, j[-1].encode("UTF-8"), j[0, 100].ascii_only?]).to_s.inspect}"

# and it costs the same however long the String is
def cost(n)
  s = "lorem ipsum " * (n / 12)
  (1..5).map do
    t = Process.clock_gettime(Process::CLOCK_MONOTONIC)
    2000.times { |i| s[i % 500]; s[i % 500, 5]; s.index("ipsum", i % 500); s.rindex("lorem"); s.ascii_only? }
    Process.clock_gettime(Process::CLOCK_MONOTONIC) - t
  end.min
end
puts "long as fast as short => #{(cost(1_200_000) < cost(1200) * 20).to_s.inspect}"
