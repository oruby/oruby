package pure

import "testing"

// TestAotBlockPoolSurvivesGC: a compiled block proc reused from the pool
// (AotBlockSig) stays alive for its frame as a new one does, and one the
// GC freed anyway comes back from the pool with an id of its own, not with
// the stale id another object took (a String then posed as the Proc).
func TestAotBlockPoolSurvivesGC(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()
	cx := mrb.AotTopCtx()
	var fn AotFunc = func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, env *AotEnv) (Value, error) {
		return IntValue(7), nil
	}
	pool := func() {
		// a frame that made a block returns: the block goes to the pool
		env := mrb.AotNewEnv(2, nil)
		ai := mrb.GCArenaSave()
		mrb.AotBlockSig(fn, nilValue, cx, env, false, AotSig{})
		mrb.GCArenaRestore(ai)
		env.Done = true
		mrb.AotEnvRelease(env)
		if len(mrb.c.freeAotBlk) == 0 {
			t.Fatal("block not pooled")
		}
	}
	call := func(v Value, what string) {
		t.Helper()
		if v.Type() != MrbTTProc || !mrb.objOwnsSlot(&v.proc().RBasic) {
			t.Fatalf("%s: block value does not name its proc", what)
		}
		r, err := mrb.Funcall(v, "call")
		if err != nil || r != IntValue(7) {
			t.Fatalf("%s: call = %v, %v", what, r, err)
		}
	}

	// 1. reused while its frame runs, then a GC: still the proc
	pool()
	env := mrb.AotNewEnv(2, nil)
	ai := mrb.GCArenaSave()
	blk := mrb.AotBlockSig(fn, nilValue, cx, env, false, AotSig{})
	mrb.FullGC()
	call(blk, "reused block after GC")
	mrb.GCArenaRestore(ai)
	env.Done = true
	mrb.AotEnvRelease(env)

	// 2. freed by a GC (nothing holds it), its id taken by new objects, then
	// reused from the pool
	mrb.FullGC()
	for i := 0; i < 64; i++ {
		mrb.StrNew("taken")
	}
	env = mrb.AotNewEnv(2, nil)
	blk = mrb.AotBlockSig(fn, nilValue, cx, env, false, AotSig{})
	call(blk, "block from the pool after its id was reused")
}

// `yield` (BLKCALL) passes no block: a Go-backed block (as compiled blocks
// are) must not find the stale register in its block slot, here the Proc
// the Array literal left there (R5 = R3 + 1 argument + 1).
func TestYieldPassesNoBlockToGoBlock(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	var got Value
	gp := mrb.ProcNewFunc(func(mrb *MrbState, _ Value) Value {
		got = mrb.GetArgsBlock()
		return nilValue
	})
	mrb.GVSet(mrb.Intern("$gp"), gp.Value())
	src := `def yielder; a = [1, 2, proc { :stale }]; yield 1; end; yielder(&$gp)`
	if _, err := mrb.LoadIrepBytes(compile(t, src, false)); err != nil {
		t.Fatal(err)
	}
	if !got.IsNil() {
		t.Fatalf("the Go block got block %s from yield; want nil", mrb.inspectString(got))
	}
}

// A bytecode block passed through a compiled method to a Go iterator keeps
// the iterator's frame: vmBreak unwinds to it (only compiled blocks run the
// iterator frameless, methodFlagFramelessBlock).
func TestBytecodeBlockBreaksThroughCompiledCallToGoIterator(t *testing.T) {
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()
	cx := mrb.AotTopCtx()
	each := mrb.Intern("each")
	var ic AotIC
	var fn AotFunc = func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, env *AotEnv) (Value, error) {
		return mrb.AotCallN(self, args[0], each, blk, false, &ic)
	}
	mrb.AotDefineMethodSig(mrb.objectClass.Value(), mrb.Intern("run_each"), cx, false, fn,
		AotSig{Aspec: uint32(ArgsReq(1) | ArgsBlock()), Known: true, Params: "req:arr;block:b"})
	src := `seen = []
res = run_each([1, 2, 3]) do |x|
  seen << x
  break :stopped if x == 1
end
$out = [res, seen].inspect`
	if _, err := mrb.LoadIrepBytes(compile(t, src, false)); err != nil {
		t.Fatal(err)
	}
	if got := mrb.inspectString(mrb.GVGet(mrb.Intern("$out"))); got != `"[:stopped, [1]]"` {
		t.Fatalf("got %s, want \"[:stopped, [1]]\"", got)
	}
}

// TestAotEscapedEnvPoolsLocalBlocks: when one block of a frame escapes,
// its env lives on, but the frame's other blocks, which only went to their
// calls, return to the pool; the escaped one stays with the env.
func TestAotEscapedEnvPoolsLocalBlocks(t *testing.T) {
	if lazyCheck {
		t.Skip("lazy check poisons instead of pooling")
	}
	mrb := Open()
	defer mrb.Close()
	mrb.AotInit()
	cx := mrb.AotTopCtx()
	var f1 AotFunc = func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, env *AotEnv) (Value, error) {
		return IntValue(1), nil
	}
	var f2 AotFunc = func(mrb *MrbState, self Value, args []Value, blk Value, cx *AotCtx, env *AotEnv) (Value, error) {
		return IntValue(2), nil
	}
	env := mrb.AotNewEnv(2, nil)
	kept := mrb.AotBlockSig(f1, nilValue, cx, env, false, AotSig{})
	mrb.AotBlockSig(f2, nilValue, cx, env, false, AotSig{})
	escapeProc(kept.proc())
	if !env.escaped {
		t.Fatal("env not escaped")
	}
	free := len(mrb.c.freeAotBlk)
	env.Done = true
	mrb.AotEnvRelease(env)
	if got := len(mrb.c.freeAotBlk) - free; got != 1 {
		t.Fatalf("pooled %d blocks, want 1", got)
	}
	if len(env.blocks) != 1 || &env.blocks[0].p != kept.proc() {
		t.Fatalf("escaped block not kept with its env")
	}
	r, err := mrb.Funcall(kept, "call")
	if err != nil || r != IntValue(1) {
		t.Fatalf("escaped block call = %v, %v", r, err)
	}
}
