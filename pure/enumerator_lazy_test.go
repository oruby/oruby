package pure

import "testing"

func TestEnumeratorLazy(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
seen = []
res1 = [nil, false, true, "never"].lazy.map { |x| seen << x; x }.reject(&:nil?).first
res2 = (1..100).lazy.select(&:odd?).map { |x| x * 10 }.take(3).force
res3 = [1, 2, 3, 4].lazy.filter_map { |x| x * 2 if x.even? }.to_a
res4 = [1, 2, 3].lazy.drop(1).flat_map { |x| [x, x * 10] }.force
[res1, seen, res2, res3, res4]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	want := `[false, [nil, false], [10, 30, 50], [4, 8], [2, 20, 3, 30]]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
