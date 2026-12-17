package pure

import "testing"

func TestSetMethods(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
s = Set[1, 2, 3, 4]
s.subtract([2, 4])
s2 = Set[1, 3, 5]
cbi = Set.new.compare_by_identity
s3 = Set[1, 2, 3, 4]
s3.keep_if { |x| x.even? }
s4 = Set[1, 2, 3, 4]
s4.delete_if { |x| x > 2 }
[
  s.to_a.sort,
  s.subset?(s2),
  s2.superset?(s),
  s.disjoint?(Set[9]),
  s.intersect?(Set[3, 9]),
  cbi.compare_by_identity?,
  s3.to_a.sort,
  s4.to_a.sort,
]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	want := `[[1, 3], true, true, true, true, true, [2, 4], [1, 2]]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
