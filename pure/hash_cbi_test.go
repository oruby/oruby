package pure

import "testing"

func TestHashCompareByIdentity(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	bin := compile(t, `
class BadKey
  def hash; raise "hash called"; end
  def eql?(other); raise "eql? called"; end
end

h = {}.compare_by_identity
s1 = +"a"
s2 = +"a"
h[s1] = 1
h[s2] = 2

# > hashScanMax (8) entries, including custom #hash/#eql? objects
k1 = BadKey.new
k2 = BadKey.new
h[k1] = 10
h[k2] = 20
10.times { |i| h[+"k#{i}"] = i }

sel = h.select { |k, _| k.equal?(k1) || k.equal?(s1) }
dup_h = h.dup
h2 = {}.compare_by_identity
h2[s1] = 1

rep_norm = { a: 1 }
rep_norm.replace(h2)

cleared = {}.compare_by_identity
cleared[s1] = 1
cleared.clear

[
  h.compare_by_identity?,
  h[s1],
  h[s2],
  h[+"a"],
  s1.frozen?,
  h[k1],
  h[k2],
  sel.compare_by_identity?,
  sel.size,
  dup_h.compare_by_identity?,
  dup_h[s1],
  rep_norm.compare_by_identity?,
  cleared.compare_by_identity?,
  h2.eql?({ s1 => 1 }),
  h2.eql?({}.compare_by_identity.tap { |x| x[s1] = 1 }),
  h.delete(k1),
  h.key?(k1),
]
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatal(err)
	}
	want := `[true, 1, 2, nil, false, 10, 20, true, 2, true, 1, true, true, false, true, 10, false]`
	if got := mrb.inspectString(v); got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
