// Port of: (none; oruby profiling aid)

package pure

// Call paths counted with -tags pure_opstat (opStatPaths), to see how often
// compiled code takes each way into a method or block.
const (
	pathAotCall = iota
	pathIC0
	pathIC1
	pathIC2
	pathFill
	pathDispatch
	pathInvoke
	pathFramed
	pathCallGo
	pathRunFrame
	pathCallProcKw
	pathBlockCall
	pathYield
	pathBlockSig
	pathNewEnv
	pathSuper
	pathSuperFwd
	pathUnwind
	pathMissCold
	pathMissSerial
	pathMissClass
	pathMissSingleton
	pathICAotFast  // AotCall0/1/2IC: a compiled method's fixed-arity function
	pathICAotGen   // AotCall0/1/2IC: a compiled method's generic function
	pathICBuiltin  // AotCall0/1/2IC: answered inline (attr, builtin, <<, attr=)
	pathICGo       // AotCall0/1/2IC: a frameless Go method
	pathICFall     // AotCall0/1/2IC: on to aotDispatch
	pathNBlk       // AotCallN with a block
	pathNNoBlk     // AotCallN without one
	pathInvAotFast // aotInvoke: compiled, fixed-arity function
	pathInvAotGen  // aotInvoke: compiled, generic function, no block nor keywords
	pathInvAotBlk  // aotInvoke: compiled, with a block or keywords
	pathInvGo      // aotInvoke: frameless Go method
	pathInvGoBlk   // aotInvoke: Go iterator with a compiled block
	pathInvBody    // aotInvoke: define_method body
	pathInvNew     // aotInvoke: Class#new
	pathKwDirect
	pathKwOther
	pathSiteNew
	pathAllocObj
	pathIVSetIC
	pathBlkReuse
	pathBlkPool
	pathBlkAlloc
	pathEnvPool
	pathCount
)

var opStatPathNames = [pathCount]string{"AotCall", "AotCall0IC", "AotCall1IC", "AotCall2IC", "aotEntry.fill",
	"aotDispatch", "aotInvoke", "aotCallFramed", "aotCallGo", "runFrame", "CallProcKw", "aotBlock.call",
	"AotYield", "AotBlockSig", "AotNewEnv", "AotSuper", "AotSuperForwarded", "aotUnwind",
	"miss: empty site", "miss: same class, new serial", "miss: other class", "miss: other class, a singleton",
	"IC: compiled fixed", "IC: compiled generic", "IC: inline", "IC: Go", "IC: to aotDispatch",
	"AotCallN with block", "AotCallN no block",
	"invoke: compiled fixed", "invoke: compiled generic", "invoke: compiled blk/kw", "invoke: Go", "invoke: Go iterator",
	"invoke: method body", "invoke: Class#new",
	"kw pairs: passed directly", "kw pairs: Hash or VM frame", "Class#new from a site", "allocObject", "ivar set (site)",
	"block: reused in its frame", "block: from the pool", "block: allocated", "env: from the pool"}

var opStatPaths [pathCount]uint64
