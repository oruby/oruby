//go:build !pure_lazycheck

// Lazy-block check stubs: see lazycheck_on.go.
// Port of: (none; oruby debugging aid)

package pure

const lazyCheck = false

func poisonProcEnv(pe *procEnv) {}

func poisonAotEnv(env *AotEnv) {}

func checkLive(p *RProc) {}

func checkLiveEnv(e *REnv)            {}
func poisonAotBlock(bp *aotBlockProc) {}
