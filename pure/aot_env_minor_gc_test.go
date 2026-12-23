package pure

import "testing"

// TestOldAotEnvMinorGC: a minor collection scans an old compiled env only
// while its frame runs, after a nursery store through AotWBVal, and until
// a scan finds no nursery value in it; what such an env holds survives.
func TestOldAotEnvMinorGC(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()
	cx := mrb.AotTopCtx()
	var fn AotFunc = func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, env *AotEnv) (Value, error) {
		return nilValue, nil
	}
	// a finished frame whose block lives on (a define_method body), and a
	// frame still running when the nursery begins (a server loop)
	done := mrb.AotNewEnv(2, nil)
	keep := mrb.AotBlockSig(fn, nilValue, cx, done, false, AotSig{})
	escapeProc(keep.proc())
	mrb.GVSet(mrb.Intern("$keep"), keep)
	done.Done = true
	running := mrb.AotNewEnv(2, nil)
	run := mrb.AotBlockSig(fn, nilValue, cx, running, false, AotSig{})
	escapeProc(run.proc())
	mrb.GVSet(mrb.Intern("$run"), run)

	mrb.BeginNursery()
	if !done.gcOld || !running.gcOld {
		t.Fatal("envs of old procs are not old roots: test premise gone")
	}
	mrb.StrNew("garbage") // a nursery to collect
	mrb.MinorGC()
	if done.gcScan {
		t.Fatal("a finished env with no nursery value stays scanned")
	}

	alive := func(v Value, what string) {
		t.Helper()
		if !mrb.objOwnsSlot(v.basic()) || v.Type() != MrbTTString || mrb.String(v) != what {
			t.Fatalf("%s: freed by a minor collection", what)
		}
	}
	ai := mrb.GCArenaSave()
	s1 := mrb.StrNew("upvar")
	done.R[1] = s1
	mrb.AotWBVal(done, s1)
	s2 := mrb.StrNew("register")
	running.R[1] = s2 // the frame's own register: no barrier
	mrb.GCArenaRestore(ai)
	for i := 0; i < 3; i++ {
		mrb.MinorGC()
		alive(s1, "upvar")
		alive(s2, "register")
	}
	// the frame returns between collections: its registers still count
	ai = mrb.GCArenaSave()
	s3 := mrb.StrNew("last")
	running.R[0] = s3
	mrb.GCArenaRestore(ai)
	running.Done = true
	mrb.StrNew("garbage")
	mrb.MinorGC()
	alive(s3, "last")
}
