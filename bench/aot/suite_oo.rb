# Everyday object-oriented Ruby: method calls, ivars, Struct, polymorphism,
# closures, exceptions, string methods, sorting. Unlike suite.rb these are not
# loops over numbers a compiler can unbox, so they show where compiled code
# still depends on the generic paths. Same output format as suite.rb.

def t(name)
  s = Process.clock_gettime(Process::CLOCK_MONOTONIC)
  r = yield
  puts "#{name.ljust(16)} #{((Process.clock_gettime(Process::CLOCK_MONOTONIC) - s) * 1000).round.to_s.rjust(5)} ms  #{r}"
end

class Counter
  attr_reader :n
  def initialize; @n = 0; end
  def bump; @n += 1; end
end

class Point
  attr_accessor :x, :y
  def initialize(x, y); @x = x; @y = y; end
  def dist2; @x * @x + @y * @y; end
end

PointS = Struct.new(:x, :y)

class Shape; def area; 0; end; end
class Sq < Shape; def initialize(s); @s = s; end; def area; @s * @s; end; end
class Rect < Shape; def initialize(w, h); @w = w; @h = h; end; def area; @w * @h; end; end

def method_calls(n)
  c = Counter.new
  i = 0
  while i < n
    c.bump
    i += 1
  end
  c.n
end

def attr_access(n)
  p = Point.new(1, 2)
  s = 0
  n.times { s += p.x + p.y; p.x = p.x + 1 }
  s
end

def object_method(n)
  s = 0
  pt = Point.new(3, 4)
  n.times { s += pt.dist2 }
  s
end

def struct_access(n)
  p = PointS.new(1, 2)
  s = 0
  n.times { s += p.x + p.y; p.x += 1 }
  s
end

def polymorphic(n)
  shapes = [Sq.new(2), Rect.new(2, 3), Sq.new(4)]
  s = 0
  n.times { |i| s += shapes[i % 3].area }
  s
end

def closure_calls(n)
  total = 0
  add = ->(x) { total += x }
  n.times { |i| add.call(i) }
  total
end

def yield_block(n)
  s = 0
  each_up_to(n) { |i| s += i }
  s
end

def each_up_to(n)
  i = 0
  while i < n
    yield i
    i += 1
  end
end

def exceptions(n)
  c = 0
  n.times do |i|
    begin
      raise ArgumentError, "bad" if i % 10 == 0
      c += 1
    rescue ArgumentError
      c += 2
    end
  end
  c
end

def string_methods(n)
  c = 0
  n.times do |i|
    s = "Hello World #{i % 10}"
    c += s.upcase.size + s.downcase.size + (s.include?("World") ? 1 : 0)
  end
  c
end

def split_join(n)
  c = 0
  line = "alpha,beta,gamma,delta"
  n.times { c += line.split(",").join("-").size }
  c
end

def sym_hash(n)
  h = { a: 1, b: 2, c: 3 }
  s = 0
  n.times { |i| s += h[:a] + h[:b] + h[:c] }
  s
end

def sort_objects(n)
  pts = (0...n).map { |i| Point.new((i * 7919) % 1000, i) }
  pts.sort_by { |p| p.x }.first.x + pts.map { |p| p.y }.sum
end

def array_of_arrays(n)
  rows = (0...100).map { |i| (0...20).map { |j| i * j } }
  s = 0
  (n / 2000).times { rows.each { |r| r.each { |v| s += v } } }
  s
end

N = 100_000
t("method call")     { method_calls(N * 3) }
t("attr access")     { attr_access(N * 3) }
t("object method")   { object_method(N * 3) }
t("struct access")   { struct_access(N * 3) }
t("polymorphic")     { polymorphic(N * 3) }
t("lambda call")     { closure_calls(N * 3) }
t("yield block")     { yield_block(N * 3) }
t("exceptions")      { exceptions(N) }
t("string methods")  { string_methods(N) }
t("split/join")      { split_join(N) }
t("symbol hash")     { sym_hash(N * 3) }
t("sort objects")    { sort_objects(N) }
t("nested arrays")   { array_of_arrays(N * 20) }
