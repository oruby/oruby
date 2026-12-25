//go:build !oruby_pure

package stdlib_test

import (
	"testing"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/marshal"
)

// clone and dup of a delegator copy the object it wraps (CRuby's results).
func TestDelegatorCopies(t *testing.T) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	v, err := mrb.Eval(`
$out = []
require "delegate"
def t; r = begin; yield.inspect; rescue Exception => e; "#{e.class}: #{e.message}"; end; $out << r; end
t { d = SimpleDelegator.new([1]); c = d.clone(freeze: true); [c.frozen?, c.__getobj__] }
t { d = SimpleDelegator.new([1]); c = d.clone; c << 2; [d.__getobj__, c.__getobj__, c.class] }
t { d = SimpleDelegator.new([1]); c = d.dup; c << 2; [d.__getobj__, c.__getobj__, c.class] }
t { d = SimpleDelegator.new([1]).freeze; c = d.clone; [c.frozen?, c.__getobj__.frozen?] }
t { d = SimpleDelegator.new([1]).freeze; c = d.dup; [c.frozen?, c.__getobj__.frozen?] }
t { d = SimpleDelegator.new([1]).freeze; c = d.clone(freeze: false); [c.frozen?, c.__getobj__.frozen?] }
t { d = SimpleDelegator.new([1].freeze); [d.clone.__getobj__.frozen?, d.dup.__getobj__.frozen?, d.clone(freeze: false).__getobj__.frozen?] }
class W < SimpleDelegator; attr_accessor :x; def initialize_dup(o) = (super; @x = :dup); def initialize_clone(o, freeze: nil) = (super; @x = [:clone, freeze]); end
t { w = W.new([1]); w.x = 1; c = w.clone; d = w.dup; c << 2; d << 3; [w.x, c.x, d.x, w.__getobj__, c.__getobj__, d.__getobj__] }
class V < SimpleDelegator; attr_accessor :x; end
t { v = V.new("s"); v.x = [1]; c = v.clone; [c.x.equal?(v.x), c.__getobj__.equal?(v.__getobj__), c == "s"] }
D = DelegateClass(Array)
class E < D; def initialize(a) = super(a); end
t { e = E.new([1]); c = e.clone; c << 2; d = e.dup; d << 3; [e.__getobj__, c.__getobj__, d.__getobj__, c.class] }
t { d = SimpleDelegator.new([1]); def d.s = 7; [d.clone.s, (d.dup.s rescue :none)] }
t { SimpleDelegator.new(nil).clone.__getobj__ }
t { SimpleDelegator.new(5).dup + 1 }
t { d = SimpleDelegator.new([1]); d.clone(freeze: 3) }
t { d = SimpleDelegator.new([[1]]); Marshal.load(Marshal.dump(d)).__getobj__ }
t { SimpleDelegator.new([1]).respond_to?(:__orig_clone__) }
t { [SimpleDelegator.new([1]).frozen?, SimpleDelegator.new([1]).method(:clone).owner == Array] }
t { SimpleDelegator.new([1]).freeze << 3 }
$out.join("\n")
`)
	if err != nil {
		t.Fatal(err)
	}
	want := `[true, [1]]
[[1], [1, 2], SimpleDelegator]
[[1], [1, 2], SimpleDelegator]
[true, true]
[false, false]
[false, false]
[true, false, false]
[1, [:clone, nil], :dup, [1], [1, 2], [1, 3]]
[true, false, true]
[[1], [1, 2], [1, 3], E]
[7, :none]
nil
6
ArgumentError: unexpected value for freeze: Integer
[[1]]
false
[false, false]
FrozenError: can't modify frozen Array: [1]`
	if got := mrb.String(v); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}
