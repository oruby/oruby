# Core methods pure lacked; core_more.txt is Ruby 4.1.0's output.
require "set"
def t(label)
  r = begin
    yield.inspect
  rescue Exception => e
    "#{e.class}: #{e.message}"
  end
  puts "#{label}: #{r}"
end
class Sub < Set; end

t("set inspect") { [Set[1, "a"], Set[], Sub[1], Set[Set[1]].to_s] }
t("set recursive") { s = Set[1]; s << s; s }
t("set key") { [{ Set[1, 2] => :x }[Set[2, 1]], Set[Set[1], Set[1]].size, Set[1].eql?(Set[1]), Set[1] == [1]] }
t("set cmp") { a, b = Set[1], Set[1, 2]; [a < b, a <= b, b > a, b >= a, a < a, a <=> b, b <=> a, a <=> a.dup, a <=> Set[3], a <=> 1] }
t("set cmp error") { Set[1] < [1] }
t("set subset") { [Set[1].subset?(Set[1]), Set[1].proper_subset?(Set[1]), Set[1, 2].superset?(Set[2]), Set[1, 2].proper_superset?(Set[2])] }
t("set ops") { a = Set[1, 2, 3]; [a | [4], a + [5], a - [1], a & [3, 2, 9], a & Set[3, 2], a ^ [3, 4], a.union([9]), a.difference([2]), a.intersection([1])] }
t("set ops bad") { Set[1] | 3 }
t("set ops sub") { [(Sub[1] | [2]).class, (Sub[1] & [1]).class, Sub[1].dup.class, Sub[1].map { 1 }.class, Sub[1].to_set.class, Sub[1].select { true }.class] }
t("set intersect") { [Set[1].intersect?([1]), Set[1].intersect?(Set[2]), Set[1].disjoint?([2]), Set[1].disjoint?(Set[1])] }
t("set intersect bad") { Set[1].intersect?(3) }
t("set add") { s = Set[1]; [s.add?(1), s.add?(2), s.delete?(9), s.delete?(1), s] }
t("set bang") { s = Set[1, 2, 3, 4]; [s.reject! { false }, s.select! { true }, s.reject!(&:even?), s.filter! { |x| x > 1 }, s.delete_if { false }, s.keep_if { true }] }
t("set map!") { [Set[1, 2, 3].map! { |x| x / 2 }, Set[1].collect!(&:to_s)] }
t("set classify") { [Set[1, 2, 3].classify(&:odd?), Set[1, 3, 4, 6, 9].divide { |x| x % 3 }, Set[1, 2, 4, 5, 9].divide { |a, b| (a - b).abs == 1 }] }
t("set flatten") { [Set[1, Set[2, Set[3]]].flatten, Set[1].flatten!, Set[Set[1]].flatten!] }
t("set merge") { [Set[1].merge([2], Set[3]), Set[1].merge, Set[1, 2].subtract([1]), Set[1].replace([7, 7]), Set[2, 1].reset] }
t("set merge bad") { Set[1].merge(5) }
t("set replace bad") { Set[1].replace(5) }
t("set join") { [Set[1, 2].join("-"), Set[1].join] }
t("set frozen") { Set[1].freeze.add(2) }
t("set frozen 2") { [Set[1].freeze.dup.add(2), Set[1].freeze.clone.frozen?] }
t("set frozen 3") { Set[1].freeze.delete(5) }
t("set frozen 4") { Set[1].freeze.clear }
t("set new") { [Set.new([1, 2]) { |x| x * 2 }, Set.new(nil), Set.new(1..3), Set.new({ a: 1 }), [1, 2].to_set { |x| x % 1 }] }
t("set new bad") { Set.new(5) }
t("set enum") { s = Set[3, 4]; [s.each.size, s.each.to_a, s.each.with_index.to_a, s.reject!.class, s.each { 1 }.equal?(s)] }
t("set to_set") { s = Set[1]; [s.to_set.equal?(s), s.to_set { |x| x + 1 }] }
t("set ivar") { s = Set[1]; s.instance_variable_set(:@x, 5); [s.dup.instance_variable_get(:@x), (s | [2]).to_a] }
t("set identity") { s = Set.new.compare_by_identity; s << "a".dup << "a".dup; [s.size, s.compare_by_identity?, s.dup.compare_by_identity?] }

t("hash assoc") { h = { a: 1, 2 => :b }; [h.assoc(:a), h.assoc(2.0), h.assoc(:z), h.rassoc(:b), h.rassoc(9)] }
t("hash rehash") { a = [1]; h = { a => 1 }; a << 2; [h[[1, 2]], h.rehash[[1, 2]], h.rehash.equal?(h)] }
t("hash rehash frozen") { {}.freeze.rehash }
t("isqrt") { [Integer.sqrt(24), Integer.sqrt(25), Integer.sqrt(10**40), Integer.sqrt(4.9)] }
t("isqrt neg") { Integer.sqrt(-1) }
t("isqrt str") { Integer.sqrt("4") }
t("try_convert") { [Integer.try_convert(1), Integer.try_convert(1.9), Integer.try_convert("1"), Integer.try_convert(nil)] }
t("float div") { [7.5.quo(2), 7.5.fdiv(2), 7.5.modulo(2), -7.5.modulo(2), 7.5.modulo(-2), 7.5.modulo(2.5)] }
t("float next") { [1.0.next_float, 1.0.prev_float, 0.0.next_float, Float::MAX.next_float, Float::NAN.next_float.nan?] }
t("float parts") { [0.75.numerator, 0.75.denominator, 1e20.numerator, 2.0.denominator] }
t("float coerce") { [1.5.coerce(2), 1.5.coerce(2.5), 1.5.coerce("3")] }
t("float coerce bad") { 1.5.coerce(nil) }
t("rationalize") { [0.3.rationalize, 1.0.rationalize, 3.14.rationalize(0.01), -0.25.rationalize, 0.333.rationalize(Rational(1, 100)), 1e-20.rationalize, 1e20.rationalize, 0.0.rationalize, 0.1.rationalize(1)] }
t("rationalize 2") { [3.rationalize, Rational(311, 100).rationalize(Rational(1, 100)), Rational(-311, 100).rationalize(0.01), Rational(1, 3).rationalize] }
t("rationalize inf") { Float::INFINITY.rationalize }
t("rational pow") { r = Rational(2, 3); [r**2, r**-2, r**0, r**0.5, r**Rational(2), r**Rational(1, 2), Rational(-1)**3, Rational(0)**2] }
t("rational pow 0") { Rational(0)**-1 }
t("rational more") { [Rational(1, 2).fdiv(2), Rational(-1, 2).magnitude] }
t("compact") { [[1, nil, 2].each.compact, { a: 1 }.each.compact, (1..3).compact, [nil, 1].lazy.compact.to_a] }
t("bsearch") { [(0..100).bsearch { |x| x >= 37 }, (0...10).bsearch { |x| x >= 10 }, (0..).bsearch { |x| x >= 1000 }, (..0).bsearch { |x| x >= -77 }, (0..10).bsearch { |x| 4 <=> x }, (0.0..10.0).bsearch { |x| x >= 2.5 }, (0..4).bsearch { false }] }
t("bsearch bad") { ("a".."c").bsearch { true } }
t("produce") { [Enumerator.produce(1) { |x| x * 2 }.take(5), Enumerator.produce { 7 }.first(2), Enumerator.produce(3) { |x| raise StopIteration if x == 0; x - 1 }.to_a, Enumerator.produce(1, size: 5) { 1 }.size, Enumerator.produce(1, &:succ).lazy.select(&:even?).first(2)] }
t("produce bad") { Enumerator.produce(1) }
t("product") { [Enumerator.product([1, 2], 3..4).to_a, Enumerator.product([1, 2], 3..4).size, Enumerator.product.to_a] }
t("singleton_method") { o = Object.new; def o.hi = 3; o.singleton_method(:hi).call }
t("singleton_method bad") { "x".singleton_method(:size) }
module Mo; end
class Cl; include Mo; @@a = 1; end
t("modules") { [Cl.included_modules - Object.included_modules, Mo.included_modules, Cl.public_constant] }
t("remove cvar") { [Cl.remove_class_variable(:@@a), Cl.class_variables] }
t("remove cvar bad") { Cl.remove_class_variable(:@@b) }
t("gvars") { $zed = 1; [global_variables.include?(:$zed), global_variables.include?(:$stdout)] }
t("sym enc") { [:a.encoding, :"é".encoding] }
t("gamma") { [Math.gamma(5), Math.gamma(0.5).round(12), Math.gamma(1), Math.gamma(0.0), Math.lgamma(0.5).then { |a, b| [a.round(12), b] }, Math.lgamma(-0.0)] }
t("gamma bad") { Math.gamma(-1) }
t("enc") { [Encoding.list.include?(Encoding::UTF_8), Encoding.list.all?(Encoding), Encoding::UTF_8.names.first(2), Encoding::BINARY.names, Encoding.aliases["BINARY"], Encoding.aliases["CP1252"]] }

tm = Time.utc(2024, 2, 3, 4, 5, Rational(6_789_512_345, 1_000_000_000))
t("time round") { [tm.round, tm.round(3), tm.floor, tm.floor(2), tm.ceil, tm.ceil(1), tm.ceil(9)].map(&:inspect) }
t("time iso") { [tm.iso8601, tm.iso8601(3), tm.xmlschema(10), Time.new(2024, 1, 2, 3, 4, 5, "+02:30").iso8601] }
t("time r") { [tm.to_r, tm.subsec, Time.at(5).utc.subsec, Time.at(-1.5).to_r] }
t("time keys") { [tm.deconstruct_keys(nil), tm.deconstruct_keys(%i[year sec])] }
t("time keys bad") { tm.deconstruct_keys(1) }
t("time in") { case tm; in { year: 2024, month: } then month end }

t("thread fetch") { th = Thread.current; th[:zz] = 1; [th.fetch(:zz), th.fetch(:no, 2), th.fetch(:no) { |k| k }] }
t("thread fetch bad") { Thread.current.fetch(:no) }
t("thread stop?") { th = Thread.new { sleep }; Thread.pass until th.stop?; r = [th.stop?, Thread.current.stop?]; th.kill; th.join; r << th.stop? }
t("thread prio") { [Thread.current.priority, Thread.abort_on_exception] }
t("thread abort") { th = Thread.new { Thread.current.report_on_exception = false; Thread.current.abort_on_exception = true; raise "boom" }; sleep 1; :not_raised }
t("thread abort class") { Thread.abort_on_exception = true; begin; Thread.new { Thread.current.report_on_exception = false; raise IOError, "bam" }; sleep 1; ensure; Thread.abort_on_exception = false; end }
t("mutex sleep") { m = Mutex.new; m.lock; [m.sleep(0.01), m.owned?] }

t("complex new") { [Complex(1, 2), Complex(1), Complex("1+2i"), Complex("3"), Complex(1.0, -0.0), 2i, 1 + 2i, Complex::I, Complex("i"), Complex(1, 2).to_s] }
t("complex str") { ["1+2i".to_c, "x".to_c, "3.5-i".to_c, "1/2+3/4i".to_c, "2@0".to_c, "4i z".to_c] }
t("complex bad") { Complex("abc") }
t("complex nil") { Complex(nil) }
t("complex noexc") { [Complex("abc", exception: false), Complex(nil, exception: false)] }
t("complex op") { a, b = Complex(1, 2), Complex(3, -1); [a + b, a - b, a * b, a / b, a * 2, a / 2, a + 1.5, 2 * a, 1 - a, -a, a**2, a**-1, a**0, a.quo(2), 6 / Complex(1, 1)] }
t("complex eq") { [Complex(1, 0) == 1, 1 == Complex(1, 0), Complex(1, 2) == Complex(1, 2), Complex(1, 2).eql?(Complex(1.0, 2)), Complex(1, 0) <=> 2, Complex(1, 1) <=> 1, { Complex(1, 2) => 1 }[Complex(1, 2)]] }
t("complex parts") { c = Complex(3, 4); [c.real, c.imag, c.abs, c.abs2, c.rect, c.conj, c.real?, c.arg.round(9), c.polar.map { |x| x.round(6) }, c.finite?, c.infinite?] }
t("complex conv") { [Complex(3, 0).to_i, Complex(3, 0).to_f, Complex(3, 0).to_r, 3.to_c, 1.5.to_c, nil.to_c, 3.i, Complex.polar(2, 0), Complex.rect(1, 2)] }
t("complex conv bad") { Complex(3, 4).to_i }
t("complex cmp bad") { Complex(1, 2) > 1 }
t("complex rect bad") { Complex.rect("1") }
t("complex case") { [1, 1i].map { |x| case x when Complex then :c when Integer then :i end } }

t("process") { [Process.getpgrp == Process.getpgid(0), Process.groups.all?(Integer), Process.setproctitle("x"), Process.warmup, Process.waitall] }
t("waitall") { spawn("exit 3"); Process.waitall.map { |_, s| s.exitstatus } }
t("process exit") { Process.exit(4) }
t("process abort") { Process.exit(true) }
