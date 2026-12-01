// RFiber (not implemented yet: see DESIGN.md).
// Port of: mrbgems/mruby-fiber

package pure

// RFiber is a Fiber (struct RFiber).
type RFiber struct {
	RBasic
	cxt *Context
}

// FiberState is enum mrb_fiber_state.
type FiberState uint8

const (
	FiberCreated FiberState = iota
	FiberRunning
	FiberResumed
	FiberSuspended
	FiberTransferred
	FiberTerminated
)

func (mrb *MrbState) fiberTerminate(v Value) (int, Value) {
	// Fibers are not implemented yet: a non-root context never runs.
	return stDone, v
}
