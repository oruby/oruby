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
