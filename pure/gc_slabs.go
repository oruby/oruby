package pure

// dropEmptySlabs takes the slabs without a live slot out of the slab tables,
// after a full collection of a state with a nursery. The nursery starts
// behind the last live slot each time, and no slot before it is given out
// again: without this, every full collection left the place of the nursery
// before it behind (Ducien: 10 MB each).
//
// One slab per type and state, whose slots are all dead, stands in for them,
// so that a stale handle finds a dead slot as before and nothing that reads
// a slot has to check for a missing slab. It is never written: slots are
// given out only from the nursery on, and a sweep writes only live slots.
// Slab 0 stays, since a table that empties starts over in it.
func (mrb *MrbState) dropEmptySlabs() {
	dropSlabs(mrb.objSlabs, int(mrb.objLen>>objSlabShift), &mrb.noObjSlab, &mrb.freeObjSlabs,
		func(s *[objSlabSize]RObject) bool {
			for i := range s {
				if s[i].val != 0 {
					return false
				}
			}
			return true
		})
	dropSlabs(mrb.strSlabs, int(mrb.strLen>>strSlabShift), &mrb.noStrSlab, &mrb.freeStrSlabs,
		func(s *[strSlabSize]RString) bool {
			for i := range s {
				if s[i].val != 0 {
					return false
				}
			}
			return true
		})
	dropSlabs(mrb.arySlabs, int(mrb.aryLen>>arySlabShift), &mrb.noArySlab, &mrb.freeArySlabs,
		func(s *[arySlabSize]RArray) bool {
			for i := range s {
				if s[i].val != 0 {
					return false
				}
			}
			return true
		})
	dropSlabs(mrb.hashSlabs, int(mrb.hashLen>>hashSlabShift), &mrb.noHashSlab, &mrb.freeHashSlabs,
		func(s *[hashSlabSize]RHash) bool {
			for i := range s {
				if s[i].val != 0 {
					return false
				}
			}
			return true
		})
}

// dropSlabs does it for slabs[1:n], the slabs wholly before the next free
// slot. The nursery takes the dropped slabs up again from pool.
func dropSlabs[S any](slabs []*S, n int, none **S, pool *[]*S, empty func(*S) bool) {
	for i := 1; i < n; i++ {
		s := slabs[i]
		if s == *none || !empty(s) {
			continue
		}
		if *none == nil {
			*none = new(S)
		}
		slabs[i] = *none
		if len(*pool) < maxFreeSlabs {
			*pool = append(*pool, s)
		}
	}
}

// verifyNoSlabs panics when something wrote to a slab that stands in for the
// dropped ones (tests and the pure_gcverify build).
func (mrb *MrbState) verifyNoSlabs() {
	if s := mrb.noObjSlab; s != nil && *s != ([objSlabSize]RObject{}) {
		panic("write to a dropped RObject slab")
	}
	if s := mrb.noStrSlab; s != nil && *s != ([strSlabSize]RString{}) {
		panic("write to a dropped RString slab")
	}
	if s := mrb.noArySlab; s != nil && *s != ([arySlabSize]RArray{}) {
		panic("write to a dropped RArray slab")
	}
	if s := mrb.noHashSlab; s != nil && *s != ([hashSlabSize]RHash{}) {
		panic("write to a dropped RHash slab")
	}
}
