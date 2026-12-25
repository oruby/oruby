package pure

import (
	"math/rand"
	"testing"
)

// Hashes that die leave their entries to new ones: many Hashes of many
// sizes, some kept over the collections, always hold what a Go map says.
func TestHashEntriesReused(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.BeginNursery()
	rnd := rand.New(rand.NewSource(3))
	type pair struct {
		h    Value
		want map[int64]int64
	}
	root := mrb.AryNew()
	mrb.GVSet(mrb.Intern("$kept"), root)
	var kept []pair
	fill := func(p pair, n int) {
		for range n {
			k, v := int64(rnd.Intn(3*n+1)), rnd.Int63n(1<<40)
			switch rnd.Intn(8) {
			case 0:
				p.h.hash().delete(mrb, IntValue(k))
				delete(p.want, k)
			default:
				mrb.HashSet(p.h, IntValue(k), IntValue(v))
				p.want[k] = v
			}
		}
	}
	check := func(p pair) {
		t.Helper()
		n := 0
		p.h.hash().each(func(k, v Value) bool {
			if w, ok := p.want[k.Int()]; !ok || w != v.Int() {
				t.Fatalf("entry %d => %d, want %d (%v)", k.Int(), v.Int(), w, ok)
			}
			n++
			return true
		})
		if n != len(p.want) || p.h.hash().size() != n {
			t.Fatalf("%d entries, size %d, want %d", n, p.h.hash().size(), len(p.want))
		}
	}
	reused := false
	for range 60 {
		ai := mrb.GCArenaSave()
		for i := range 200 {
			p := pair{want: map[int64]int64{}}
			switch rnd.Intn(3) {
			case 0:
				p.h = mrb.HashNew()
			case 1:
				p.h = mrb.HashNewCapa(rnd.Intn(80))
			default:
				p.h = mrb.HashNew()
				fill(p, 10)
				p.h = mrb.hashDup(p.h)
			}
			fill(p, rnd.Intn(90))
			check(p)
			if i%40 == 0 {
				mrb.AryPush(root, p.h)
				kept = append(kept, p)
			}
		}
		mrb.GCArenaRestore(ai)
		mrb.MinorGC()
		for _, l := range mrb.freeEnts {
			reused = reused || len(l) > 0
			for _, e := range l {
				if len(e) != 0 {
					t.Fatal("a kept buffer is not empty")
				}
			}
		}
		for _, p := range kept {
			check(p)
			if rnd.Intn(4) == 0 {
				fill(p, 5)
			}
		}
	}
	if !reused {
		t.Fatal("no buffers were kept")
	}
	for c, n := range map[int]int{5: 0, 8: 0, 9: 1, 16: 1, 17: 2, 32: 2, 33: 3, 64: 3, 65: 4} {
		if got := entsClass(c); got != n {
			t.Errorf("entsClass(%d) = %d, want %d", c, got, n)
		}
	}
}
