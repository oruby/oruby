package pure

import "testing"

func slabCount(mrb *MrbState) (held, dropped int) {
	for _, s := range mrb.objSlabs {
		if s == mrb.noObjSlab {
			dropped++
		} else {
			held++
		}
	}
	for _, s := range mrb.strSlabs {
		if s == mrb.noStrSlab {
			dropped++
		} else {
			held++
		}
	}
	for _, s := range mrb.arySlabs {
		if s == mrb.noArySlab {
			dropped++
		} else {
			held++
		}
	}
	for _, s := range mrb.hashSlabs {
		if s == mrb.noHashSlab {
			dropped++
		} else {
			held++
		}
	}
	return
}

const slabChurn = `
class SlabO; attr_accessor :a; def initialize(a); @a = a; end; end
$keep ||= []
$round = ($round || 0) + 1
tmp = []
6000.times { |i| tmp << SlabO.new("tmp string number #{i} #{$round}") << [i, i.to_s] << { i => "v#{i}" } }
$keep << [SlabO.new("kept object of round #{$round}"), "kept string of round #{$round}", { "k" => $round }, [$round]]
tmp = nil
$keep.each_with_index.all? { |(o, s, h, a), i|
  o.a == "kept object of round #{i + 1}" && s == "kept string of round #{i + 1}" && h["k"] == i + 1 && a == [i + 1]
}
`

// Full collections of a state with a nursery do not leave the slabs of the
// nurseries before behind, and what lives on is untouched.
func TestDropEmptySlabs(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	code := compile(t, slabChurn, false)
	run := func() {
		t.Helper()
		ai := len(mrb.gcArena)
		v, err := mrb.LoadIrepBytes(code)
		if err != nil {
			t.Fatal(err)
		}
		if v != trueValue {
			t.Fatal("a kept object changed")
		}
		mrb.gcArena = mrb.gcArena[:ai]
	}
	run()
	mrb.BeginNursery()
	first := 0
	for i := range 40 {
		run()
		mrb.MinorGC()
		run()
		mrb.FullGC()
		mrb.verifyNoSlabs()
		held, dropped := slabCount(mrb)
		switch {
		case i == 2:
			first = held
		case i == 39 && held > first+8*(i-2):
			// a round leaves up to two kept objects per type: at most 8 slabs
			t.Errorf("%d slabs held after the last round, %d after the third", held, first)
		case i == 39 && dropped < 100:
			t.Errorf("only %d slabs dropped", dropped)
		}
		if s := mrb.objSlabs[0]; s == mrb.noObjSlab {
			t.Fatal("slab 0 dropped")
		}
		for _, s := range mrb.freeObjSlabs {
			if s == mrb.noObjSlab {
				t.Fatal("the stand-in slab is in the pool")
			}
		}
		for _, s := range mrb.freeStrSlabs {
			if s == mrb.noStrSlab {
				t.Fatal("the stand-in slab is in the pool")
			}
		}
		for _, s := range mrb.freeArySlabs {
			if s == mrb.noArySlab {
				t.Fatal("the stand-in slab is in the pool")
			}
		}
		for _, s := range mrb.freeHashSlabs {
			if s == mrb.noHashSlab {
				t.Fatal("the stand-in slab is in the pool")
			}
		}
	}
}

// When everything after the dropped slabs dies too, the tables shrink over
// them and allocation goes on in real slabs.
func TestDropEmptySlabsThenShrink(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	code := compile(t, slabChurn, false)
	drop := compile(t, "$keep = nil; $round = nil", false)
	mrb.BeginNursery()
	for range 6 {
		for _, c := range [][]byte{code, code, drop} {
			ai := len(mrb.gcArena)
			if v, err := mrb.LoadIrepBytes(c); err != nil || c[0] == code[0] && v == falseValue {
				t.Fatal(v, err)
			}
			mrb.gcArena = mrb.gcArena[:ai]
			mrb.FullGC()
			mrb.verifyNoSlabs()
		}
		if s := mrb.objSlabs[len(mrb.objSlabs)-1]; s == mrb.noObjSlab {
			t.Fatal("the last slab, where allocation goes on, is the stand-in")
		}
	}
}
