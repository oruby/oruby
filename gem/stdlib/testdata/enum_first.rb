# Enumerable#first and #reverse_each walk #each, not #to_a; enum_first.txt is Ruby 4.1.0's output.
def t(label)
  r = begin
    yield.inspect
  rescue StandardError => e
    "#{e.class}: #{e.message}"
  end
  puts "#{label}: #{r}"
end
class Own # its to_a is something else, as CSV::Table's
  include Enumerable
  def each
    yield 1
    yield 2, 3
    yield
    yield [4]
  ensure
    $ensured = true
  end
  def to_a = [:wrong]
end
class Endless
  include Enumerable
  def each
    i = 0
    loop { yield((i += 1).to_s * 3) }
  end
end
class Bad
  include Enumerable
  def each = raise("no")
end
t("first") { [Own.new.first, $ensured] }
t("first n") { [0, 1, 2, 3, 9].map { |n| Own.new.first(n) } }
t("reverse_each") { a = []; r = Own.new.reverse_each { |x| a << x }; [a, r.class] }
t("endless") { [Endless.new.first, Endless.new.first(3)] }
t("negative") { Own.new.first(-1) }
t("nil") { Own.new.first(nil) }
t("string") { Own.new.first("1") }
t("to_int") { o = Object.new; def o.to_int = 2; Own.new.first(o) }
t("empty") { e = Class.new { include Enumerable; def each = self }.new; [e.first, e.first(2)] }
t("raises") { Bad.new.first }
t("raises, 0") { Bad.new.first(0) }
t("hash") { [{ a: 1 }.first, { a: 1, b: 2 }.first(1), { a: 1, b: 2 }.reverse_each.to_a] }
t("enumerator") { [[1, 2].each.first, [5, 6].each_with_index.first, [5, 6].each_with_index.first(1), (1..).each.first(2)] }
t("break") { Own.new.reverse_each { |x| break x } }
t("many") { a = Class.new { include Enumerable; def each = 5000.times { |i| yield "s#{i}" * 5 } }.new; [a.first(4000).uniq.size, a.first(4000).last] }
