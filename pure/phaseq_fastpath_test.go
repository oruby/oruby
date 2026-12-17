package pure

import "testing"

func TestPhaseQFastPathsAndLazyConstLoc(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
module PQMod
  CONST_VAL = 42
end

class PQBox
  attr_accessor :x
  def initialize(x)
    @x = x
  end
  def add(a, b = 1)
    @x + a + b
  end
end

b = PQBox.new(10)
r_send = [b.send(:x), b.send(:x=, 20), b.send(:x), b.send(:add, 5, 2)]

sum = 0
[1, 2, 3, 4].each do |n|
  break if n == 4
  sum += n
end

p = ->(v) { break v * 10 if v > 2; v + 1 }
r_proc = [p.call(1), p.call(5)]

r_exec = b.instance_exec(3) { |k| @x + k }
r_loc = PQMod.const_source_location(:CONST_VAL)

[r_send, sum, r_proc, r_exec, r_loc[1], r_loc[0].end_with?("t.rb")]
`, true)

	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	got := mrb.inspectString(v)
	want := `[[10, 20, 20, 27], 6, [2, 50], 23, 3, true]`
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
