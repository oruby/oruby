package pure

import "testing"

func TestFullGCReclaimsAndPreserves(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	ai := mrb.GCArenaSave()
	pinned := mrb.StrNew("pinned")
	mrb.GCRegister(pinned)

	before := mrb.gcLive
	for i := 0; i < 500; i++ {
		_ = mrb.StrNew("garbage")
	}
	if mrb.gcLive < before+500 {
		t.Fatalf("expected at least %d live objects, got %d", before+500, mrb.gcLive)
	}

	mrb.GCArenaRestore(ai)
	mrb.FullGC()

	if mrb.gcLive > before+5 {
		t.Fatalf("FullGC did not reclaim garbage: before=%d after=%d", before, mrb.gcLive)
	}
	if len(mrb.gcFree) == 0 {
		t.Fatal("expected freed handle slots in gcFree")
	}
	if pinned.String() != "pinned" {
		t.Fatalf("pinned string corrupted: %q", pinned.String())
	}
	mrb.GCUnregister(pinned)

	// Reusing freed slots works and closures/procEnv stay intact across GC.
	bin := compile(t, `
		closures = []
		i = 0
		while i < 200
			x = "val-#{i}"
			closures << proc { x }
			GC.start if i == 100
			i += 1
		end
		closures.map { |c| c.call }.last
	`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil {
		t.Fatalf("LoadIrepBytes failed: %v", err)
	}
	if v.String() != "val-199" {
		t.Fatalf("closure result = %q, want %q", v.String(), "val-199")
	}
}

func TestFullGCTracesRDataReflect(t *testing.T) {
	type customBox struct {
		single Value
		list   []Value
		m      map[string]Value
	}
	mrb := Open()
	defer mrb.Close()

	ai := mrb.GCArenaSave()
	cls := mrb.DefineClass("CustomGCBox", mrb.ObjectClass())
	MrbSetInstanceTT(cls, MrbTTCData)

	s1 := mrb.StrNew("keep-single")
	s2 := mrb.StrNew("keep-list")
	s3 := mrb.StrNew("keep-map")
	box := &customBox{
		single: s1,
		list:   []Value{s2},
		m:      map[string]Value{"k": s3},
	}
	obj := mrb.DataWrapInterface(cls, box).Value()
	mrb.GCRegister(obj)

	for i := 0; i < 200; i++ {
		_ = mrb.StrNew("trash")
	}
	mrb.GCArenaRestore(ai)
	mrb.FullGC()

	if s1.String() != "keep-single" || s2.String() != "keep-list" || s3.String() != "keep-map" {
		t.Fatalf("RData children swept: %q %q %q", s1.String(), s2.String(), s3.String())
	}
	mrb.GCUnregister(obj)
}

func TestFullGCPurgesWeakFstrings(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	ai := mrb.GCArenaSave()
	bin := compile(t, `
def make_interned
  ("dyn_" + "abc").-@
end
make_interned
`, false)
	v, err := mrb.LoadIrepBytes(bin)
	if err != nil || v.String() != "dyn_abc" {
		t.Fatalf("initial intern = (%v, %v)", v, err)
	}

	// Drop all references and sweep: weakFstrings must be purged.
	mrb.GCArenaRestore(ai)
	mrb.FullGC()

	// Allocate 500 arrays to reuse freed handle IDs.
	for i := 0; i < 500; i++ {
		_ = mrb.AryNew()
	}

	v2, err := mrb.Funcall(mrb.TopSelf(), "make_interned")
	if err != nil || v2.Type() != MrbTTString || v2.String() != "dyn_abc" {
		t.Fatalf("post-GC intern = (%v, type=%v, %v), want dyn_abc", v2, v2.Type(), err)
	}
}

func TestFullGCCompactsTrailingObjs(t *testing.T) {
	mrb := Open()
	defer mrb.Close()

	ai := mrb.GCArenaSave()
	for i := 0; i < 5000; i++ {
		_ = mrb.StrNew("temp")
	}
	beforeLen := len(mrb.objs)
	mrb.GCArenaRestore(ai)
	mrb.FullGC()
	if len(mrb.objs) >= beforeLen {
		t.Fatalf("expected mrb.objs to compact after FullGC: before=%d after=%d", beforeLen, len(mrb.objs))
	}
	// Verify subsequent allocations and GC work cleanly after compaction.
	s := mrb.StrNew("after")
	mrb.GCRegister(s)
	mrb.FullGC()
	if s.String() != "after" {
		t.Fatalf("got %q, want after", s.String())
	}
	mrb.GCUnregister(s)
}
