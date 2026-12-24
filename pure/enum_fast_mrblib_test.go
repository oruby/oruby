package pure

import "testing"

// The Go fast paths for mrblib's each_key/each_value, map!, drop_while,
// take_while, drop and Comparable#>= (enum_fast.go) answer as MRI does.
func TestEnumFastMrblibMethods(t *testing.T) {
	out, err := run(t, `r = []
h = {a: 1, b: 2, c: 3}
ks = []; r << h.each_key { |k| ks << k }.size; r << ks.inspect
vs = []; r << h.each_value { |v| vs << v }.equal?(h); r << vs.inspect
a = [1, 2, 3]; r << a.map! { |x| x * 2 }.inspect
a = [1, 2, 3]; r << a.collect! { |x| a.pop if x == 1; x }.inspect
fz = [1].freeze; r << (begin; fz.map! { |x| x }; rescue => e; e.class.name; end)
fz2 = [1, 2]; r << (begin; fz2.map! { |x| fz2.freeze; x }; rescue => e; e.class.name; end)
r << [1, 2, 3, 1].drop_while { |x| x < 3 }.inspect
r << [1, 2, 3, 1].take_while { |x| x < 3 }.inspect
r << h.drop_while { |k, v| v < 2 }.inspect
r << h.take_while { |(k, v)| v < 3 }.inspect
r << (1..6).drop(4).inspect << [1, 2].drop(0).inspect << h.drop(1).inspect
r << (begin; [1].drop(-1); rescue => e; e.class.name; end)
r << [[1, 2], [3, 4]].drop_while { |a, b| a < 3 }.inspect
class V; include Comparable; attr_reader :n; def initialize(n) = @n = n; def <=>(o) = o.is_a?(V) ? n <=> o.n : nil; end
r << (V.new(2) >= V.new(1)) << (V.new(1) >= V.new(2)) << (V.new(1) >= V.new(1))
r << (begin; V.new(1) >= 3; rescue => e; "#{e.class}: #{e.message}"; end)
class W; include Comparable; def <=>(o) = 0.5; end
r << (W.new >= W.new)
puts r.join(" | ")
`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "3 | [:a, :b, :c] | true | [1, 2, 3] | [2, 4, 6] | [1, 2] | FrozenError | FrozenError | [3, 1] | [1, 2] | [[:b, 2], [:c, 3]] | [[:a, 1], [:b, 2]] | [5, 6] | [1, 2] | [[:b, 2], [:c, 3]] | ArgumentError | [[3, 4]] | true | false | true | ArgumentError: comparison of V with 3 failed: comparator returned nil | true\n"; out != want {
		t.Errorf("got  %q\nwant %q", out, want)
	}
}
