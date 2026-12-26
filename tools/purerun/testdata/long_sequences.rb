# What long Arrays, Hashes and Strings hold after many shift, unshift, push,
# delete, s[i] = c and the like, in a random order: the room kept at the front
# of an Array, a Hash's first live entry and the remembered characters of a
# String must not show. And JSON.parse of nested text, where only the last
# container is protected from the GC. sum(30) is a checksum.
require "json"
require "stringio"

class Rnd
  def initialize(seed) = @s = seed
  def n(k)
    @s = (@s * 1103515245 + 12345) & 0x7fffffff
    (@s >> 8) % k
  end
end

def check(o) = o.inspect.sum(30) ^ o.size

def arrays(r)
  a, b, out, kept = [], [], [], []
  4000.times do |i|
    x = r.n(5) == 0 ? "s#{i}" : i
    case r.n(24)
    when 0..3 then a.push(x)
    when 4..6 then a << x
    when 7..10 then out << a.shift
    when 11..13 then a.unshift(x)
    when 14 then a.unshift(x, x, i)
    when 15 then out << a.shift(r.n(4))
    when 16
      b = a.dup
      kept << b if r.n(4) == 0
    when 17
      b << x
      b.shift
      b.unshift(i)
    when 18 then a[r.n(a.size + 2)] = x
    when 19 then a.insert(r.n(a.size + 1), x)
    when 20 then a.pop
    when 21 then a.unshift(*a.first(3))
    when 22 then a.concat([x] * r.n(30))
    when 23
      a.delete_at(r.n(a.size + 1))
      a = a[r.n(3)..] || [] if r.n(3) == 0
    end
    GC.start if i % 900 == 0
    out << a.shift(a.size - 150).size if a.size > 300
  end
  [a, b, out, kept].map { check(_1) }
end

def hashes(r, key)
  h, log, d = {}, [], nil
  2500.times do |i|
    k = key.(r.n(120))
    case r.n(16)
    when 0..5 then h[k] = i
    when 6, 7 then log << h.shift
    when 8, 9 then log << h.delete(k)
    when 10 then log << h.first << h.first(2)
    when 11 then log << h.keys.first << h.size
    when 12
      d = h.dup
      d.shift
      log << d.first
    when 13 then h.each { |kk, v| h.delete(kk) if v % 3 == 0 }
    when 14
      h.reject! { |_, v| v % 7 == 0 }
      log << h.min_by { |_, v| v }
    when 15
      h.each { |kk, _| log << kk; break }
      h.compact!
      h.rehash if r.n(9) == 0
      h.clear if r.n(60) == 0
    end
    GC.start if i % 800 == 0
  end
  [h, log, d].map { check(_1) }
end

def strings(r, pieces)
  s = +"abcdefgh " * 30
  t, log = s.dup, []
  2500.times do |i|
    w = pieces[r.n(pieces.size)]
    n = s.size
    case r.n(18)
    when 0..2 then s[r.n(n)] = w[0]
    when 3 then s[r.n(n), r.n(5)] = w
    when 4, 5 then log << s[r.n(n)]
    when 6 then log << s[r.n(n), 4]
    when 7 then log << s.index("a", r.n(n))
    when 8 then t = s.dup
    when 9 then s << w
    when 10 then s.slice!(r.n(n), 2)
    when 11 then s.setbyte(0, 65 + r.n(20)) if s[0].ascii_only?
    when 12
      t[r.n(t.size)] = w
      log << t[5]
    when 13 then s.insert(r.n(n), w)
    when 14 then log << s.rindex("c") << s.length << s.bytesize
    when 15 then s.replace(s.reverse)
    when 16
      s.upcase! if r.n(9) == 0
      s.tr!("A-Z", "a-z")
      b = s.b
      s << "z"
      b << "y"
      log << b[3] << b.size << s.size
    when 17
      s.squeeze!
      u = s.dup.clear
      u << s
      log << u[9] << (s =~ /c/) << s.match(/b/, r.n(s.size))&.end(0)
    end
    s << "abcdefgh" * 20 if s.size < 100
    s.slice!(200..) if s.size > 400
  end
  [s, t, log].map { check(_1) }
end

def nested(r, depth)
  case r.n(depth > 5 ? 4 : 8)
  when 0 then r.n(99)
  when 1 then "é#{r.n(9)}"
  when 2 then nil
  when 3 then 1.5
  when 4, 5 then Array.new(r.n(6)) { nested(r, depth + 1) }
  else (0...r.n(6)).to_h { ["k#{_1}", nested(r, depth + 1)] }
  end
end

keys = { int: -> { _1 }, str: -> { "k#{_1}" }, mixed: -> { _1.even? ? _1 : "k#{_1}" },
         array: -> { [_1, "a"] }, sym: -> { _1 % 3 == 0 ? :"y#{_1}" : _1.to_f } }
4.times do |seed|
  r = Rnd.new(seed * 77 + 5)
  t("array #{seed}") { arrays(r) }
  keys.each { |name, key| t("hash #{name} #{seed}") { hashes(r, key) } }
  t("ascii string #{seed}") { strings(r, ["x", "yy", "q", "ab "]) }
  t("utf-8 string #{seed}") { strings(r, ["x", "yy", "é", "日本"]) }
  v = Array.new(300) { nested(r, 0) }
  t("json #{seed}") { JSON.parse(JSON.generate(v)) == v }
  io, lines = StringIO.new(+"aé\nbc\n" * 40), []
  200.times do
    lines << io.gets
    pos = io.pos
    io.write("zz\n")
    io.pos = pos
  end
  t("stringio #{seed}") { [check(lines), io.string.sum] }
end

# each_char goes by the String as it was, in pieces cut between characters
[4095, 4096, 4097, 9000].each do |n|
  ["abé", "日本", "a\xffé\x80\x80b", "abc"].each_with_index do |w, i|
    s = "x" * (n % 3) + w * (n / w.bytesize)
    t("each_char #{n} #{i}") { cs = []; s.each_char { cs << _1 }.equal?(s) && [cs == s.chars, cs.size, cs.join == s] }
  end
end
t("each_char changing") { s = +"é" * 5000; n = 0; s.each_char { n += 1; s << "x" if n < 9; s.clear if n == 9 }; [n, s] }
t("each_char break") { ("é" * 5000).each_char { |c| break c } }
t("each_char size") { ["ab".each_char.size, "éa".each_char.size, "éa".each_char.next] }

# a block going over a Hash that deletes from it sees every entry once
big = -> { (1..40).to_h { [_1, _1] } }
t("each delete") { h = big[]; s = []; h.each { |k, _| s << k; h.delete(k) }; [s.size, h.size] }
t("each_pair delete") { h = big[]; s = []; h.each_pair { |k, v| s << v; h.delete(k) if v < 35 }; [s.size, h.keys] }
t("each_key shift") { h = big[]; s = []; h.each_key { |k| s << k; h.shift }; [s.size, h.size] }
t("map delete") { h = big[]; h.map { |k, _| h.delete(k); k }.size }
t("select delete") { h = big[]; h.select { |k, _| h.delete(k); true }.size }
t("first after shift") { h = big[]; 30.times { h.shift }; h[99] = 1; [h.first, h.first(2), h.keys, h.shift, h.size, h.dup.first, h.sum { _2 }] }
t("shift until empty") { h = big[]; n = 0; n += 1 while h.shift; h[5] = 6; [n, h.first, h] }
t("first empty") { [{}.first, {}.first(2), Hash.new(3).shift] }
class OwnEach < Hash
  def each = yield([:own, 1])
end
t("first own each") { OwnEach[1, 2].first }

# frozen, shared and copied Arrays
a = (1..100).to_a
3.times { a.shift }
b = a.dup
a.unshift(0)
b.push(:b)
a.push(:a)
t("shared after shift") { [a.size, a[0], a[-1], b.size, b[0], b[-1]] }
a.freeze
t("frozen push") { a.push(1) }
t("frozen unshift") { a.unshift(1) }
t("frozen shift") { a.shift }
t("frozen size") { a.size }
t("unshift self") { c = (1..20).to_a; c.shift; c.unshift(*c); c.unshift(c); [c.size, c[1], c[-1]] }
