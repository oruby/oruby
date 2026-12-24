// Guarded equality at the internal == callers (eqValue) and the guarded
// direct Go calls behind it (TryCallGoDirect): redefinitions, subclasses and
// shapes the guards do not cover must keep the ordinary dispatch semantics.

package pure

import "testing"

func TestEqValueBuiltinParity(t *testing.T) {
	got, err := run(t, `
p ["abc" != "abd", "abc" != "abc"]
p [:sym != "sym", :sym != :sym]
p [1 != 2, 1 != 1, nil != nil, nil != false]
p [1 == 1.0, 1.0 == 1, (2**100) == (2**100), (2**100) != (2**100 + 1)]
p ["a" == 1, 1 == "a", 1 <=> 2]
p [Integer === 3, 3 === Integer]
o = Object.new
p [o == o, o != Object.new]
p [nil == nil, nil == false, false == nil]
p [[1, 2, 3].include?(2), [1, 2, 3].include?(4)]
p [%i[a b c].include?(:b), %i[a b c].include?("b"), %w[a b].include?("a")]
p [[1.0, 2.5].include?(2.5), [1, 2].include?(1.0), [nil].include?(nil)]
k = Class.new
p [[k].include?(k), [k].include?(Class.new)]
p [1.0/0 == 1.0/0, (1.0/0) != 2]
`)
	want := "[true, false]\n[true, false]\n[true, false, false, true]\n[true, true, true, true]\n[false, false, -1]\n[true, false]\n[true, true]\n[true, false, false]\n[true, false]\n[true, false, true]\n[true, true, true]\n[true, false]\n[true, true]\n"
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestEqValueRedefinition(t *testing.T) {
	for _, tc := range []struct {
		name, src, want string
	}{
		{"integer", `
p [1, 2, 3].include?(2)
class Integer
  def ==(o)
    false
  end
end
p [1, 2, 3].include?(2)
p 1 != 1
`, "true\ntrue\ntrue\n"}, // include? as MRI's rb_equal: the identical 2 matches without ==
		{"symbol", `
class Symbol
  def ==(o)
    o.to_s == "flipped"
  end
end
p %i[a b].include?(:a)
p %i[a b].include?(:flipped)
`, "true\ntrue\n"}, // :a is identical (rb_equal), :flipped through the redefined ==
		{"string", `
class String
  def ==(o)
    length == o.length
  end
end
p ["abc" == "xyz", "abc" != "xyz", "abc" == "abcd"]
`, "[true, false, false]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := run(t, tc.src)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q\nwant %q", got, tc.want)
			}
		})
	}
}

func TestEqValueSubclassOverride(t *testing.T) {
	got, err := run(t, `
class Token < String
  def ==(o)
    false
  end
end
p [Token.new("a"), "b"].include?(Token.new("a"))
p [Token.new("a"), "b"].include?("b")
p Token.new("a") == Token.new("a")
`)
	want := "false\ntrue\nfalse\n"
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestEqValueExceptionsPropagate(t *testing.T) {
	got, err := run(t, `
class Boom
  def ==(o)
    raise "boom in =="
  end
end
begin
  [Boom.new].include?(Boom.new)
rescue RuntimeError => e
  p e.message
end
begin
  Boom.new != Boom.new
rescue RuntimeError => e
  p e.message
end
begin
  case Boom.new
  when Boom.new then p :hit
  end
rescue RuntimeError => e
  p e.message
end
`)
	want := "\"boom in ==\"\n\"boom in ==\"\n\"boom in ==\"\n"
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestEqValueMethodObjectsAndBlocks(t *testing.T) {
	got, err := run(t, `
# == called through Method#call and through a block whose closure captures
# redefinition-visible state
class Box
  def initialize(v); @v = v; end
  def ==(o); o.is_a?(Box) && @v == o.get; end
  protected
  def get; @v; end
end
a = Box.new(1)
m = a.method(:==)
p [m.call(Box.new(1)), m.call(Box.new(2)), [a].include?(Box.new(1))]
p [1, 2].any? { |x| x == 2 }
`)
	want := "[true, false, true]\ntrue\n"
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}
