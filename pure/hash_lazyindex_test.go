package pure

import (
	"strconv"
	"testing"
)

// A Symbol or String Hash past hashScanMax gets its index only when large
// or often read; lookups, updates and deletes agree before and after.
func TestHashLazyIndex(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	for _, strs := range []bool{false, true} {
		key := func(i int) Value {
			if strs {
				return mrb.StrNew("k" + strconv.Itoa(i))
			}
			return mrb.SymbolValue(mrb.Intern("k" + strconv.Itoa(i)))
		}
		hv := mrb.HashNew()
		h := hv.hash()
		for i := 0; i < 20; i++ {
			mrb.HashSet(hv, key(i), IntValue(int64(i)))
		}
		mrb.HashSet(hv, key(3), IntValue(103)) // update in place
		if h.ixIdx != 0 {
			t.Fatalf("strs=%v: a 20-key Hash built while not read has an index", strs)
		}
		check := func(when string) {
			t.Helper()
			for i := 0; i < 20; i++ {
				want := int64(i)
				if i == 3 {
					want = 103
				}
				got := mrb.HashGet(hv, key(i))
				if i == 5 {
					if !got.IsNil() {
						t.Fatalf("strs=%v %s: deleted key 5 = %v", strs, when, got)
					}
					continue
				}
				if !got.IsInt() || got.Int() != want {
					t.Fatalf("strs=%v %s: key %d = %v, want %d", strs, when, i, got, want)
				}
			}
			if v := mrb.HashGet(hv, key(99)); !v.IsNil() {
				t.Fatalf("strs=%v %s: missing key = %v", strs, when, v)
			}
		}
		mrb.HashDeleteKey(hv, key(5))
		check("scanning")
		if h.ixIdx == 0 {
			t.Fatalf("strs=%v: no index after %d lookups", strs, 2*hashIndexScans)
		}
		check("indexed")
		// a large Hash is indexed as it grows
		bv := mrb.HashNew()
		for i := 0; i < hashIndexAt; i++ {
			mrb.HashSet(bv, key(i), IntValue(int64(i)))
		}
		if bv.hash().ixIdx == 0 {
			t.Fatalf("strs=%v: a %d-key Hash has no index", strs, hashIndexAt)
		}
		if v := mrb.HashGet(bv, key(hashIndexAt-1)); !v.IsInt() || v.Int() != hashIndexAt-1 {
			t.Fatalf("strs=%v: last key of the large Hash = %v", strs, v)
		}
	}
}
