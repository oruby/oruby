package pure

import "testing"

// The shapes of one path share an index; a branch, or a shape the index
// was extended past, still finds exactly its own names.
func TestShapeIndexShared(t *testing.T) {
	root := newRootShape()
	path := []*shape{root}
	for i := 1; i <= 60; i++ {
		path = append(path, path[i-1].child(MrbSym(i)))
	}
	lookup := func(s *shape, k MrbSym) int {
		for range shapeIndexThreshold + 1 {
			s.slot(k)
		}
		return s.slot(k)
	}
	check := func(s *shape, want map[MrbSym]int) {
		t.Helper()
		for k := MrbSym(1); k <= 200; k++ {
			w, ok := want[k]
			if !ok {
				w = -1
			}
			if got := lookup(s, k); got != w {
				t.Fatalf("shape n=%d: slot(%d) = %d, want %d", s.n, k, got, w)
			}
		}
	}
	names := func(s *shape) map[MrbSym]int {
		m := map[MrbSym]int{}
		for x := s; x.n > 0; x = x.parent {
			m[x.key] = x.n - 1
		}
		return m
	}
	// shapes indexed as a module grows, then one between two indexed ones
	for _, n := range []int{20, 21, 22, 40, 60, 30, 17} {
		check(path[n], names(path[n]))
	}
	if path[20].index != path[60].index || path[30].index != path[60].index {
		t.Errorf("shapes of one path do not share an index")
	}
	// a branch off the path at 25, with other names
	b := path[25]
	for i := 101; i <= 130; i++ {
		b = b.child(MrbSym(i))
	}
	check(b, names(b))
	if b.index == path[60].index {
		t.Errorf("a branch extended the path's index")
	}
	check(path[60], names(path[60]))
	check(path[18], names(path[18]))
}
