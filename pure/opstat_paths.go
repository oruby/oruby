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
	pathCount
)

var opStatPathNames = [pathCount]string{"AotCall", "AotCall0IC", "AotCall1IC", "AotCall2IC", "aotEntry.fill",
	"aotDispatch", "aotInvoke", "aotCallFramed", "aotCallGo", "runFrame", "CallProcKw", "aotBlock.call",
	"AotYield", "AotBlockSig", "AotNewEnv", "AotSuper", "AotSuperForwarded", "aotUnwind",
	"miss: empty site", "miss: same class, new serial", "miss: other class", "miss: other class, a singleton"}

var opStatPaths [pathCount]uint64
