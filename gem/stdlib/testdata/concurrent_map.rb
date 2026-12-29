# Concurrent::Map backend: compute_if_absent (pure/library_fast.go).
# The .txt file beside it is what MRI prints.
# The backend's contract, with concurrent-ruby's parent class written out.
module Concurrent; NULL = Object.new; module Collection
  class NonConcurrentMapBackend
    def initialize(options = nil, &b) = (@backend = b ? Hash.new(&b) : {}; @default_proc = b)
    def [](k) = @backend[k]
    def []=(k, v); @backend[k] = v; end
    def compute_if_absent(key)
      if NULL != (stored = @backend.fetch(key, NULL)) then stored else @backend[key] = yield end
    end
    def size = @backend.size
  end
end; end
require "concurrent/collection/map/synchronized_map_backend"
$out = []
def t(n = nil); r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end; $out << "#{n}: #{r}"; end
B = Concurrent::Collection::SynchronizedMapBackend
m = B.new
n = 0
t(1) { [m.compute_if_absent(:a) { n += 1 }, m.compute_if_absent(:a) { n += 1 }, n] }
t(2) { [m.compute_if_absent(:nil) { n += 1; nil }, m.compute_if_absent(:nil) { n += 1; 5 }, n] }
t(3) { m.compute_if_absent(:f) { false }; m.compute_if_absent(:f) { 1 } }
t(4) { m.compute_if_absent(:outer) { m.compute_if_absent(:inner) { 3 } + 1 } }
t(5) { m.compute_if_absent(:a) }
t(6) { m.compute_if_absent(:zz) }
t(7) { m.compute_if_absent(:brk) { break 42 } }
def early(m) = (m.compute_if_absent(:ret) { return 43 }; :no)
t(8) { early(m) }
t(9) { m.compute_if_absent(:boom) { raise "b" } }
t(10) { [m[:brk], m[:ret], m[:boom], m.size] }
class Key; attr_reader :x; def initialize(x) = @x = x; def hash = @x.hash; def eql?(o) = o.x == @x; end
t(11) { m.compute_if_absent(Key.new(1)) { :k1 }; m.compute_if_absent(Key.new(1)) { :other } }
t(12) { m.compute_if_absent([1, "s"]) { :ary }; m.compute_if_absent([1, "s"]) { :other } }
t(13) { m.compute_if_absent }
class Sub < B; def compute_if_absent(k) = [:sub, super]; end
t(14) { s = Sub.new; [s.compute_if_absent(1) { 2 }, s.compute_if_absent(1) { 3 }] }
t(15) { d = B.new { |h, k| 9 }; [d.compute_if_absent(1) { 2 }, d[5]] }
t(16) { c = 0; q = B.new; 8.times.map { Thread.new { q.compute_if_absent(:k) { sleep 0.01; c += 1 } } }.map(&:value).uniq + [c] }
t(17) { m.compute_if_absent(:a, &:to_s) }
t(18) { m.compute_if_absent(:lz, &-> { 8 }) }
t(19) { m.method(:compute_if_absent).arity }
puts $out
