package pure

import (
	"sync"
	"testing"
)

// The shapes of one path share an index; a branch, or a shape the index
// was extended past, still finds exactly its own names.
func TestShapeIndexShared(t *testing.T) {
	for _, root := range []*shape{newRootShape(), newSharedRootShape()} {
		testShapeIndex(t, root)
	}
}

func testShapeIndex(t *testing.T, root *shape) {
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
	if path[20].index.Load() != path[60].index.Load() || path[30].index.Load() != path[60].index.Load() {
		t.Errorf("shapes of one path do not share an index")
	}
	// a branch off the path at 25, with other names
	b := path[25]
	for i := 101; i <= 130; i++ {
		b = b.child(MrbSym(i))
	}
	check(b, names(b))
	if b.index.Load() == path[60].index.Load() {
		t.Errorf("a branch extended the path's index")
	}
	check(path[60], names(path[60]))
	check(path[18], names(path[18]))
}

// States of a SharedRuntime look names up in shared shapes while others
// extend the same index.
func TestShapeIndexConcurrent(t *testing.T) {
	root := newSharedRootShape()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			s := root
			for i := 1; i <= 300; i++ {
				k := MrbSym(i)
				if g%2 == 1 && i > 150 {
					k = MrbSym(1000*g + i) // branches
				}
				s = s.child(k)
				for range shapeIndexThreshold + 1 {
					if got := s.slot(k); got != i-1 {
						t.Errorf("slot(%d) = %d, want %d", k, got, i-1)
						return
					}
				}
				if got := s.slot(MrbSym(1)); got != 0 {
					t.Errorf("slot(1) = %d", got)
					return
				}
				if got := s.slot(MrbSym(999999)); got != -1 {
					t.Errorf("slot(missing) = %d", got)
					return
				}
			}
		}(g)
	}
	wg.Wait()
}

// More shapes than shapeChunks has room for go on working, and a closed
// state's shapes leave the registry.
func TestShapeRegistryGrows(t *testing.T) {
	shapeMu.Lock()
	from := shapeNext
	if limit := uint32(maxShapeChunks * shapeChunkSize); from < limit-8 {
		shapeNext = limit - 8
	}
	shapeMu.Unlock()

	root := newRootShape()
	var ids []uint32
	for i := 0; i < 3*shapeChunkSize; i++ {
		c := root.child(MrbSym(i + 1))
		if shapeByID(c.id) != c {
			t.Fatalf("shape %d is not found by its id %d", i, c.id)
		}
		ids = append(ids, c.id)
	}
	releaseShapes(root)
	for _, id := range ids {
		if shapeByID(id) != nil {
			t.Fatalf("shape id %d is still registered", id)
		}
	}
}
