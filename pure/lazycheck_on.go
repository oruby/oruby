//go:build pure_lazycheck

// Lazy-block check: with -tags pure_lazycheck a lazy block's procEnv is
// poisoned instead of reused when its frame returns, and calling such a
// block or reading its env panics, so a capture that escapeProc missed
// fails loudly in the tests instead of running another block.
// Port of: (none; oruby debugging aid)

package pure

const lazyCheck = true

func poisonProcEnv(pe *procEnv) {
	pe.p.flags |= procDead
	pe.e.flags |= procDead
}

// poisonAotEnv marks a compiled frame's env that AotEnvRelease would
// reuse: a block still using it panics on its registers.
func poisonAotEnv(env *AotEnv) {
	env.R = nil
	env.Done = true
	for _, bp := range env.blocks {
		poisonAotBlock(bp)
	}
}

// poisonAotBlock makes a compiled block that AotEnvRelease would reuse
// panic when it is called again.
func poisonAotBlock(bp *aotBlockProc) {
	bp.bd.fn = func(*MrbState, Value, []Value, Value, *AotCtx, *AotEnv) (Value, error) {
		panic("pure: compiled block used after its frame returned (missed escape)")
	}
}

// checkLive panics on a lazy block used after the frame that made it
// returned (see escapeProc).
func checkLive(p *RProc) {
	if p != nil && p.flags&procDead != 0 {
		panic("pure: lazy block used after its frame returned (missed escape)")
	}
}

// checkLiveEnv is checkLive for an env reached through a proc.
func checkLiveEnv(e *REnv) {
	if e != nil && e.flags&procDead != 0 {
		panic("pure: env of a lazy block used after its frame returned (missed escape)")
	}
}
