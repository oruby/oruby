package pure

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

func (mrb *MrbState) initRactor() {
	cRactor := mrb.DefineClass("Ractor", mrb.objectClass)
	MrbSetInstanceTT(cRactor, MrbTTCData)

	cError := mrb.DefineClassUnder(cRactor, "Error", mrb.standardError)
	mrb.DefineClassUnder(cRactor, "IsolationError", cError)
	mrb.DefineClassUnder(cRactor, "MovedError", cError)
	mrb.DefineClassUnder(cRactor, "UnsafeError", cError)
	cRemote := mrb.DefineClassUnder(cRactor, "RemoteError", cError)
	cRemote.DefineMethodV("ractor", func(mrb *MrbState, self Value) Value {
		return mrb.IVGet(self, mrb.Intern("@ractor"))
	}, ArgsNone())
	mrb.DefineClassUnder(cRactor, "ClosedError", mrb.ClassGet("StopIteration"))

	cPort := mrb.DefineClassUnder(cRactor, "Port", mrb.objectClass)
	MrbSetInstanceTT(cPort, MrbTTCData)
	cPort.DefineMethodV("initialize_copy", func(mrb *MrbState, _ Value) Value {
		return mrb.Raisef(mrb.typeError, "allocator undefined for Ractor::Port")
	}, ArgsReq(1))

	// Class methods
	cRactor.DefineClassMethodV("new", pureRactorNew, ArgsAny()|ArgsBlock())
	cRactor.DefineClassMethodV("current", func(mrb *MrbState, _ Value) Value {
		return wrapPureRactor(mrb, pureCurrentRactor(mrb))
	}, ArgsNone())
	cRactor.DefineClassMethodV("main", func(mrb *MrbState, _ Value) Value {
		return wrapPureRactor(mrb, pureCurrentRactor(mrb).group.main)
	}, ArgsNone())
	cRactor.DefineClassMethodV("main?", func(mrb *MrbState, _ Value) Value {
		return BoolValue(pureCurrentRactor(mrb).isMain)
	}, ArgsNone())
	cRactor.DefineClassMethodV("count", func(mrb *MrbState, _ Value) Value {
		return IntValue(pureCurrentRactor(mrb).group.liveCount.Load())
	}, ArgsNone())
	cRactor.DefineClassMethodV("receive", pureRactorReceive, ArgsNone())
	cRactor.DefineClassMethodV("recv", pureRactorReceive, ArgsNone())
	cRactor.DefineClassMethodV("receive_if", pureRactorReceiveIf, ArgsBlock())
	cRactor.DefineClassMethodV("yield", pureRactorYield, ArgsReq(1)|ArgsOpt(1))
	cRactor.DefineClassMethodV("shareable?", func(mrb *MrbState, _ Value) Value {
		return BoolValue(pureIsShareable(mrb, mrb.GetArgsFirst(), make(map[*RBasic]bool)))
	}, ArgsReq(1))
	cRactor.DefineClassMethodV("make_shareable", pureRactorMakeShareable, ArgsReq(1)|ArgsOpt(1))
	cRactor.DefineClassMethodV("shareable_proc", pureRactorShareableProc(false), ArgsAny()|ArgsBlock())
	cRactor.DefineClassMethodV("shareable_lambda", pureRactorShareableProc(true), ArgsAny()|ArgsBlock())
	cRactor.DefineClassMethodV("select", pureRactorSelect, ArgsAny())
	cRactor.DefineClassMethodV("[]", func(mrb *MrbState, _ Value) Value {
		return pureRactorLocalGet(mrb, mrb.GetArgsFirst())
	}, ArgsReq(1))
	cRactor.DefineClassMethodV("[]=", func(mrb *MrbState, _ Value) Value {
		return pureRactorLocalSet(mrb, mrb.GetArgs()[0], mrb.GetArgs()[1])
	}, ArgsReq(2))
	cRactor.DefineClassMethodV("store_if_absent", pureRactorStoreIfAbsent, ArgsReq(1)|ArgsBlock())

	// Instance methods
	cRactor.DefineMethodV("send", pureRactorSend, ArgsReq(1)|ArgsOpt(1))
	cRactor.DefineMethodV("<<", pureRactorSend, ArgsReq(1)|ArgsOpt(1))
	cRactor.DefineMethodV("take", pureRactorTake, ArgsNone())
	cRactor.DefineMethodV("value", pureRactorValue, ArgsNone())
	cRactor.DefineMethodV("join", pureRactorJoin, ArgsNone())
	cRactor.DefineMethodV("name", func(mrb *MrbState, self Value) Value {
		h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
		if h == nil || h.name == "" {
			return nilValue
		}
		return mrb.StrNew(h.name)
	}, ArgsNone())
	cRactor.DefineMethodV("default_port", func(mrb *MrbState, self Value) Value {
		h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
		if h == nil {
			mrb.Raise(mrb.typeError, "uninitialized Ractor")
			return nilValue
		}
		return wrapPurePort(mrb, h.incoming)
	}, ArgsNone())
	cRactor.DefineMethodV("close_incoming", func(mrb *MrbState, self Value) Value {
		if h, _ := mrb.DataGetInterface(self).(*pureRactorHandle); h != nil {
			h.incoming.close()
		}
		return nilValue
	}, ArgsNone())
	cRactor.DefineMethodV("close_outgoing", func(mrb *MrbState, self Value) Value {
		if h, _ := mrb.DataGetInterface(self).(*pureRactorHandle); h != nil {
			h.outgoing.close()
		}
		return nilValue
	}, ArgsNone())
	cRactor.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
		h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
		if h != pureCurrentRactor(mrb) {
			pureRaiseRactorErr(mrb, &pureRactorErr{kind: pErrIsolation, msg: "can not access Ractor-local storage of another Ractor"})
			return nilValue
		}
		return pureRactorLocalGet(mrb, mrb.GetArgsFirst())
	}, ArgsReq(1))
	cRactor.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
		h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
		if h != pureCurrentRactor(mrb) {
			pureRaiseRactorErr(mrb, &pureRactorErr{kind: pErrIsolation, msg: "can not access Ractor-local storage of another Ractor"})
			return nilValue
		}
		return pureRactorLocalSet(mrb, mrb.GetArgs()[0], mrb.GetArgs()[1])
	}, ArgsReq(2))
	cRactor.DefineMethodV("==", pureRactorEqual, ArgsReq(1))
	cRactor.DefineMethodV("eql?", pureRactorEqual, ArgsReq(1))
	cRactor.DefineMethodV("hash", func(mrb *MrbState, self Value) Value {
		if h, _ := mrb.DataGetInterface(self).(*pureRactorHandle); h != nil {
			return IntValue(int64(h.id))
		}
		return IntValue(0)
	}, ArgsNone())
	cRactor.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
		h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
		if h == nil {
			return mrb.StrNew("#<Ractor:uninitialized>")
		}
		h.mu.Lock()
		st := h.status
		h.mu.Unlock()
		if h.name != "" {
			return mrb.StrNew(fmt.Sprintf("#<Ractor:#%d %s %s>", h.id, h.name, st))
		}
		return mrb.StrNew(fmt.Sprintf("#<Ractor:#%d %s>", h.id, st))
	}, ArgsNone())
	cRactor.DefineAlias("to_s", "inspect")
	cRactor.DefineMethodV("alive?", func(mrb *MrbState, self Value) Value {
		h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
		if h == nil {
			return falseValue
		}
		h.mu.Lock()
		defer h.mu.Unlock()
		return BoolValue(h.status != "terminated")
	}, ArgsNone())

	// Ractor::Port
	cPort.DefineMethodV("initialize", func(mrb *MrbState, self Value) Value {
		mrb.DataSetInterface(self, newPurePort(pureCurrentRactor(mrb)))
		return self
	}, ArgsNone())
	cPort.DefineMethodV("send", purePortSend, ArgsReq(1)|ArgsOpt(1))
	cPort.DefineMethodV("<<", purePortSend, ArgsReq(1)|ArgsOpt(1))
	cPort.DefineMethodV("receive", purePortReceive, ArgsNone())
	cPort.DefineMethodV("close", func(mrb *MrbState, self Value) Value {
		if p, _ := mrb.DataGetInterface(self).(*pureRactorPort); p != nil {
			p.close()
		}
		return self
	}, ArgsNone())
	cPort.DefineMethodV("closed?", func(mrb *MrbState, self Value) Value {
		p, _ := mrb.DataGetInterface(self).(*pureRactorPort)
		if p == nil {
			return trueValue
		}
		p.mu.Lock()
		closed := p.closed
		p.mu.Unlock()
		return BoolValue(closed)
	}, ArgsNone())
	cPort.DefineMethodV("==", purePortEqual, ArgsReq(1))
	cPort.DefineMethodV("eql?", purePortEqual, ArgsReq(1))
	cPort.DefineMethodV("hash", func(mrb *MrbState, self Value) Value {
		if p, _ := mrb.DataGetInterface(self).(*pureRactorPort); p != nil {
			return IntValue(int64(p.id))
		}
		return IntValue(0)
	}, ArgsNone())
}

var (
	pureRactorStates sync.Map // *MrbState -> *pureRactorHandle
	purePortSeq      atomic.Uint64
)

type pureRactorGroup struct {
	main      *pureRactorHandle
	nextID    atomic.Uint64
	liveCount atomic.Int64
}

type pureRemoteErr struct {
	className string
	message   string
}

type pureRactorHandle struct {
	group    *pureRactorGroup
	id       uint64
	name     string
	isMain   bool
	incoming *pureRactorPort
	outgoing *pureRactorPort
	done     chan struct{}

	mu          sync.Mutex
	status      string
	result      *pureWireGraph
	resultTaken bool
	remoteErr   *pureRemoteErr
}

type pureRactorPort struct {
	id    uint64
	owner *pureRactorHandle

	mu            sync.Mutex
	closed        bool
	queue         []*pureWireGraph
	notify        chan struct{}
	selectWaiters []chan struct{}
}

func newPurePort(owner *pureRactorHandle) *pureRactorPort {
	return &pureRactorPort{
		id:     purePortSeq.Add(1),
		owner:  owner,
		notify: make(chan struct{}, 1),
	}
}

func pureCurrentRactor(mrb *MrbState) *pureRactorHandle {
	if v, ok := pureRactorStates.Load(mrb); ok {
		return v.(*pureRactorHandle)
	}
	g := &pureRactorGroup{}
	g.nextID.Store(1)
	g.liveCount.Store(1)
	h := &pureRactorHandle{
		group:  g,
		id:     1,
		name:   "main",
		isMain: true,
		done:   make(chan struct{}),
		status: "running",
	}
	h.incoming = newPurePort(h)
	h.outgoing = newPurePort(h)
	g.main = h
	actual, loaded := pureRactorStates.LoadOrStore(mrb, h)
	if !loaded {
		mrb.AtClose(func() { pureRactorStates.Delete(mrb) })
	}
	return actual.(*pureRactorHandle)
}

func wrapPureRactor(mrb *MrbState, h *pureRactorHandle) Value {
	return mrb.DataWrapInterface(mrb.ClassGet("Ractor"), h).Value()
}

func wrapPurePort(mrb *MrbState, p *pureRactorPort) Value {
	cPort := mrb.ClassGetUnder(mrb.ClassGet("Ractor"), "Port")
	return mrb.DataWrapInterface(cPort, p).Value()
}

type pureErrKind uint8

const (
	pErrIsolation pureErrKind = iota
	pErrClosed
	pErrMoved
	pErrRactor
)

type pureRactorErr struct {
	kind pureErrKind
	msg  string
}

func (e *pureRactorErr) Error() string { return e.msg }

func pureRaiseRactorErr(mrb *MrbState, err error) {
	var re *pureRactorErr
	if errors.As(err, &re) {
		cRactor := mrb.ClassGet("Ractor")
		switch re.kind {
		case pErrIsolation:
			mrb.Raise(mrb.ClassGetUnder(cRactor, "IsolationError"), re.msg)
		case pErrClosed:
			mrb.Raise(mrb.ClassGetUnder(cRactor, "ClosedError"), re.msg)
		case pErrMoved:
			mrb.Raise(mrb.ClassGetUnder(cRactor, "MovedError"), re.msg)
		case pErrRactor:
			mrb.Raise(mrb.ClassGetUnder(cRactor, "Error"), re.msg)
		}
		return
	}
	// an exception of a Ruby method it called (an object's own #freeze)
	mrb.RaiseError(err)
}

func pureRaiseRemoteError(mrb *MrbState, h *pureRactorHandle, rf *pureRemoteErr) {
	cRactor := mrb.ClassGet("Ractor")
	cRemote := mrb.ClassGetUnder(cRactor, "RemoteError")
	msg := fmt.Sprintf("thrown by remote Ractor: %s (%s)", rf.message, rf.className)
	exc := mrb.newExc(cRemote, msg)
	mrb.IVSet(exc, mrb.Intern("@ractor"), wrapPureRactor(mrb, h))
	mrb.exc = exc.basic()
}

func (p *pureRactorPort) broadcast() {
	select {
	case p.notify <- struct{}{}:
	default:
	}
	for _, w := range p.selectWaiters {
		select {
		case w <- struct{}{}:
		default:
		}
	}
}

func (p *pureRactorPort) addSelectWaiter(ch chan struct{}) {
	p.mu.Lock()
	p.selectWaiters = append(p.selectWaiters, ch)
	p.mu.Unlock()
}

func (p *pureRactorPort) removeSelectWaiter(ch chan struct{}) {
	p.mu.Lock()
	for i, w := range p.selectWaiters {
		if w == ch {
			p.selectWaiters = append(p.selectWaiters[:i], p.selectWaiters[i+1:]...)
			break
		}
	}
	p.mu.Unlock()
}

func (p *pureRactorPort) send(msg *pureWireGraph) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return &pureRactorErr{kind: pErrClosed, msg: "The port was already closed"}
	}
	p.queue = append(p.queue, msg)
	p.broadcast()
	p.mu.Unlock()
	return nil
}

func (p *pureRactorPort) close() {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		p.broadcast()
	}
	p.mu.Unlock()
}

func (p *pureRactorPort) tryPop() (*pureWireGraph, bool, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.queue) > 0 {
		msg := p.queue[0]
		copy(p.queue, p.queue[1:])
		p.queue[len(p.queue)-1] = nil
		p.queue = p.queue[:len(p.queue)-1]
		return msg, true, false
	}
	return nil, false, p.closed
}

func (p *pureRactorPort) recv(mrb *MrbState) (*pureWireGraph, error) {
	for {
		if msg, ok, closed := p.tryPop(); ok {
			return msg, nil
		} else if closed {
			return nil, &pureRactorErr{kind: pErrClosed, msg: "The port was already closed"}
		}
		mrb.Blocking(func() {
			<-p.notify
		})
	}
}

func pureRactorLocalGet(mrb *MrbState, key Value) Value {
	cRactor := mrb.ClassGet("Ractor")
	sym := mrb.Intern("@__oruby_ractor_locals")
	h := mrb.IVGet(cRactor.Value(), sym)
	if h.IsNil() {
		return nilValue
	}
	v, _ := h.hash().get(mrb, key)
	return v
}

func pureRactorLocalSet(mrb *MrbState, key, val Value) Value {
	cRactor := mrb.ClassGet("Ractor")
	sym := mrb.Intern("@__oruby_ractor_locals")
	h := mrb.IVGet(cRactor.Value(), sym)
	if h.IsNil() {
		h = mrb.HashNew().Value()
		mrb.IVSet(cRactor.Value(), sym, h)
	}
	h.hash().set(mrb, key, val)
	return val
}

func pureRactorStoreIfAbsent(mrb *MrbState, _ Value) Value {
	key := mrb.GetArgsFirst()
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		mrb.Raise(mrb.localJumpError, "no block given")
		return nilValue
	}
	cRactor := mrb.ClassGet("Ractor")
	sym := mrb.Intern("@__oruby_ractor_locals")
	h := mrb.IVGet(cRactor.Value(), sym)
	if h.IsNil() {
		h = mrb.HashNew().Value()
		mrb.IVSet(cRactor.Value(), sym, h)
	}
	if v, ok := h.hash().get(mrb, key); ok {
		return v
	}
	v, err := mrb.Yield(blk)
	if err != nil {
		return nilValue
	}
	h.hash().set(mrb, key, v)
	return v
}

func pureRactorNew(mrb *MrbState, _ Value) Value {
	args := mrb.GetArgs()
	blk := mrb.GetArgsBlock()
	if blk.IsNil() || blk.Type() != MrbTTProc || blk.proc().isGo() {
		mrb.Raise(mrb.argumentError, "must be called with a Ruby block")
		return nilValue
	}

	var name string
	if len(args) > 0 && args[len(args)-1].Type() == MrbTTHash {
		kw := args[len(args)-1].hash()
		if nv, ok := kw.get(mrb, SymbolValue(mrb.Intern("name"))); ok {
			if !nv.IsNil() {
				name = mrb.String(nv)
			}
			args = args[:len(args)-1]
		}
	}

	parent := pureCurrentRactor(mrb)
	procData, err := pureCaptureProc(mrb, blk.proc(), make(map[*RBasic]bool))
	if err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	argPayloads := make([]*pureWireGraph, len(args))
	for i, a := range args {
		g, err := pureSnapshot(mrb, a)
		if err != nil {
			pureRaiseRactorErr(mrb, err)
			return nilValue
		}
		argPayloads[i] = g
	}

	var child *MrbState
	if mrb.shared != nil {
		child = mrb.shared.acquireRactorState()
	} else {
		child = Open()
		procData.cloneSyms(mrb, child)
	}

	h := &pureRactorHandle{
		group:  parent.group,
		id:     parent.group.nextID.Add(1),
		name:   name,
		done:   make(chan struct{}),
		status: "created",
	}
	h.incoming = newPurePort(h)
	h.outgoing = newPurePort(h)
	h.group.liveCount.Add(1)
	pureRactorStates.Store(child, h)

	go h.run(child, procData, argPayloads)
	return wrapPureRactor(mrb, h)
}

func (h *pureRactorHandle) run(child *MrbState, procData *pureProcPayload, argPayloads []*pureWireGraph) {
	defer h.group.liveCount.Add(-1)
	startConstSerial := child.constSerial
	startGVLen := len(child.globals.vals)
	startAtExit := len(child.atExit)
	startFin := len(child.finalizers)
	reusable := false

	defer func() {
		pureRactorStates.Delete(child)
		if reusable && child.shared != nil && child.isRactorClean(startConstSerial, startGVLen, startAtExit, startFin) {
			child.shared.releaseRactorState(child)
		} else {
			child.Close()
		}
		h.incoming.close()
		close(h.done)
		h.outgoing.close()
	}()

	h.mu.Lock()
	h.status = "running"
	h.mu.Unlock()

	proc, err := procData.materialize(child)
	if err != nil {
		h.mu.Lock()
		h.remoteErr = &pureRemoteErr{className: "RuntimeError", message: err.Error()}
		h.status = "terminated"
		h.mu.Unlock()
		return
	}
	callArgs := make([]Value, len(argPayloads))
	for i, g := range argPayloads {
		v, err := g.materialize(child)
		if err != nil {
			h.mu.Lock()
			h.remoteErr = &pureRemoteErr{className: "RuntimeError", message: err.Error()}
			h.status = "terminated"
			h.mu.Unlock()
			return
		}
		callArgs[i] = v
	}

	val, err := child.YieldArgv(objValue(&proc.RBasic), callArgs)
	if err != nil {
		clsName := "RuntimeError"
		if re, ok := err.(*RubyError); ok && re.exc != nil {
			clsName = child.ClassName(child.ClassOf(objValue(re.exc)))
		}
		h.mu.Lock()
		h.remoteErr = &pureRemoteErr{className: clsName, message: err.Error()}
		h.status = "terminated"
		h.mu.Unlock()
		return
	}
	resGraph, err := pureSnapshot(child, val)
	h.mu.Lock()
	if err != nil {
		h.remoteErr = &pureRemoteErr{className: "Ractor::IsolationError", message: err.Error()}
	} else {
		h.result = resGraph
		reusable = true
	}
	h.status = "terminated"
	h.mu.Unlock()
}

func pureParseMoveArg(mrb *MrbState, arg Value) bool {
	if arg.Type() == MrbTTHash {
		if mv, ok := arg.hash().get(mrb, SymbolValue(mrb.Intern("move"))); ok {
			return mv.Truthy()
		}
	}
	return false
}

func pureRactorSend(mrb *MrbState, self Value) Value {
	h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
	if h == nil {
		mrb.Raise(mrb.typeError, "uninitialized Ractor")
		return nilValue
	}
	args := mrb.GetArgs()
	obj := args[0]
	move := len(args) > 1 && pureParseMoveArg(mrb, args[1])
	g, err := pureSnapshot(mrb, obj)
	if err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	if err := h.incoming.send(g); err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	if move {
		pureMarkMoved(mrb, obj)
	}
	return self
}

func pureRactorReceive(mrb *MrbState, _ Value) Value {
	h := pureCurrentRactor(mrb)
	g, err := h.incoming.recv(mrb)
	if err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	v, err := g.materialize(mrb)
	if err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	return v
}

func pureRactorReceiveIf(mrb *MrbState, _ Value) Value {
	blk := mrb.GetArgsBlock()
	if blk.IsNil() {
		mrb.Raise(mrb.argumentError, "no block given")
		return nilValue
	}
	h := pureCurrentRactor(mrb)
	checked := 0
	for {
		p := h.incoming
		p.mu.Lock()
		n := len(p.queue)
		if checked < n {
			snap := make([]*pureWireGraph, n-checked)
			copy(snap, p.queue[checked:])
			p.mu.Unlock()
			var matched *pureWireGraph
			var matchIdx int
			for i, g := range snap {
				v, err := g.materialize(mrb)
				if err != nil {
					pureRaiseRactorErr(mrb, err)
					return nilValue
				}
				res, err := mrb.Yield(blk, v)
				if err != nil {
					return nilValue
				}
				if res.Truthy() {
					matched = g
					matchIdx = checked + i
					break
				}
			}
			if matched != nil {
				p.mu.Lock()
				if matchIdx < len(p.queue) && p.queue[matchIdx] == matched {
					p.queue = append(p.queue[:matchIdx], p.queue[matchIdx+1:]...)
				}
				p.mu.Unlock()
				v, err := matched.materialize(mrb)
				if err != nil {
					pureRaiseRactorErr(mrb, err)
					return nilValue
				}
				return v
			}
			checked += len(snap)
			continue
		}
		closed := p.closed
		p.mu.Unlock()
		if closed {
			pureRaiseRactorErr(mrb, &pureRactorErr{kind: pErrClosed, msg: "The port was already closed"})
			return nilValue
		}
		mrb.Blocking(func() { <-p.notify })
	}
}

func pureRactorYield(mrb *MrbState, _ Value) Value {
	args := mrb.GetArgs()
	obj := args[0]
	move := len(args) > 1 && pureParseMoveArg(mrb, args[1])
	g, err := pureSnapshot(mrb, obj)
	if err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	if err := pureCurrentRactor(mrb).outgoing.send(g); err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	if move {
		pureMarkMoved(mrb, obj)
	}
	return nilValue
}

func pureRactorTake(mrb *MrbState, self Value) Value {
	h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
	if h == nil {
		mrb.Raise(mrb.typeError, "uninitialized Ractor")
		return nilValue
	}
	for {
		if msg, ok, _ := h.outgoing.tryPop(); ok {
			v, err := msg.materialize(mrb)
			if err != nil {
				pureRaiseRactorErr(mrb, err)
				return nilValue
			}
			return v
		}
		select {
		case <-h.done:
			h.mu.Lock()
			rf := h.remoteErr
			res := h.result
			taken := h.resultTaken
			if rf == nil && !taken {
				h.resultTaken = true
			}
			h.mu.Unlock()
			if rf != nil {
				pureRaiseRemoteError(mrb, h, rf)
				return nilValue
			}
			if taken {
				pureRaiseRactorErr(mrb, &pureRactorErr{kind: pErrClosed, msg: "The outgoing port was already closed"})
				return nilValue
			}
			v, err := res.materialize(mrb)
			if err != nil {
				pureRaiseRactorErr(mrb, err)
				return nilValue
			}
			return v
		default:
		}
		mrb.Blocking(func() {
			select {
			case <-h.outgoing.notify:
			case <-h.done:
			}
		})
	}
}

func pureRactorValue(mrb *MrbState, self Value) Value {
	h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
	if h == nil {
		mrb.Raise(mrb.typeError, "uninitialized Ractor")
		return nilValue
	}
	mrb.Blocking(func() { <-h.done })
	h.mu.Lock()
	rf := h.remoteErr
	res := h.result
	h.mu.Unlock()
	if rf != nil {
		pureRaiseRemoteError(mrb, h, rf)
		return nilValue
	}
	v, err := res.materialize(mrb)
	if err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	return v
}

func pureRactorJoin(mrb *MrbState, self Value) Value {
	h, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
	if h == nil {
		mrb.Raise(mrb.typeError, "uninitialized Ractor")
		return nilValue
	}
	mrb.Blocking(func() { <-h.done })
	h.mu.Lock()
	rf := h.remoteErr
	h.mu.Unlock()
	if rf != nil {
		pureRaiseRemoteError(mrb, h, rf)
		return nilValue
	}
	return self
}

func pureRactorMakeShareable(mrb *MrbState, _ Value) Value {
	args := mrb.GetArgs()
	v := args[0]
	copyFlag := false
	if len(args) > 1 && args[1].Type() == MrbTTHash {
		if cv, ok := args[1].hash().get(mrb, SymbolValue(mrb.Intern("copy"))); ok {
			copyFlag = cv.Truthy()
		}
	}
	if pureIsShareable(mrb, v, make(map[*RBasic]bool)) {
		return v
	}
	target := v
	if copyFlag {
		g, err := pureSnapshot(mrb, v)
		if err != nil {
			pureRaiseRactorErr(mrb, err)
			return nilValue
		}
		target, err = g.materialize(mrb)
		if err != nil {
			pureRaiseRactorErr(mrb, err)
			return nilValue
		}
	}
	if err := pureFreezeForShare(mrb, target, make(map[*RBasic]bool)); err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	return target
}

func pureRactorSelect(mrb *MrbState, _ Value) Value {
	args := mrb.GetArgs()
	if len(args) == 0 {
		mrb.Raise(mrb.argumentError, "specify at least one Ractor or Port")
		return nilValue
	}
	cur := pureCurrentRactor(mrb)
	type selTarget struct {
		obj    Value
		ractor *pureRactorHandle
		port   *pureRactorPort
	}
	targets := make([]selTarget, len(args))
	wakeup := make(chan struct{}, 1)
	var watched []*pureRactorPort
	for i, obj := range args {
		switch d := mrb.DataGetInterface(obj).(type) {
		case *pureRactorHandle:
			targets[i] = selTarget{obj: obj, ractor: d}
			watched = append(watched, d.outgoing)
			d.outgoing.addSelectWaiter(wakeup)
		case *pureRactorPort:
			if d.owner != cur {
				for _, p := range watched {
					p.removeSelectWaiter(wakeup)
				}
				pureRaiseRactorErr(mrb, &pureRactorErr{kind: pErrRactor, msg: "only the owner Ractor can receive from a Port"})
				return nilValue
			}
			targets[i] = selTarget{obj: obj, port: d}
			watched = append(watched, d)
			d.addSelectWaiter(wakeup)
		default:
			for _, p := range watched {
				p.removeSelectWaiter(wakeup)
			}
			mrb.Raise(mrb.typeError, "Ractor or Ractor::Port expected")
			return nilValue
		}
	}
	defer func() {
		for _, p := range watched {
			p.removeSelectWaiter(wakeup)
		}
	}()

	for {
		for _, t := range targets {
			if t.port != nil {
				if msg, ok, closed := t.port.tryPop(); ok {
					v, err := msg.materialize(mrb)
					if err != nil {
						pureRaiseRactorErr(mrb, err)
						return nilValue
					}
					return mrb.AryNewFromValues(t.obj, v).Value()
				} else if closed {
					pureRaiseRactorErr(mrb, &pureRactorErr{kind: pErrClosed, msg: "The port was already closed"})
					return nilValue
				}
			} else {
				if msg, ok, _ := t.ractor.outgoing.tryPop(); ok {
					v, err := msg.materialize(mrb)
					if err != nil {
						pureRaiseRactorErr(mrb, err)
						return nilValue
					}
					return mrb.AryNewFromValues(t.obj, v).Value()
				}
				select {
				case <-t.ractor.done:
					t.ractor.mu.Lock()
					rf := t.ractor.remoteErr
					res := t.ractor.result
					taken := t.ractor.resultTaken
					if rf == nil && !taken {
						t.ractor.resultTaken = true
					}
					t.ractor.mu.Unlock()
					if rf != nil {
						pureRaiseRemoteError(mrb, t.ractor, rf)
						return nilValue
					}
					if taken {
						pureRaiseRactorErr(mrb, &pureRactorErr{kind: pErrClosed, msg: "The outgoing port was already closed"})
						return nilValue
					}
					v, err := res.materialize(mrb)
					if err != nil {
						pureRaiseRactorErr(mrb, err)
						return nilValue
					}
					return mrb.AryNewFromValues(t.obj, v).Value()
				default:
				}
			}
		}
		mrb.Blocking(func() { <-wakeup })
	}
}

func pureRactorEqual(mrb *MrbState, self Value) Value {
	h1, _ := mrb.DataGetInterface(self).(*pureRactorHandle)
	h2, _ := mrb.DataGetInterface(mrb.GetArgsFirst()).(*pureRactorHandle)
	return BoolValue(h1 != nil && h1 == h2)
}

func purePortSend(mrb *MrbState, self Value) Value {
	p, _ := mrb.DataGetInterface(self).(*pureRactorPort)
	if p == nil {
		mrb.Raise(mrb.typeError, "uninitialized Ractor::Port")
		return nilValue
	}
	args := mrb.GetArgs()
	obj := args[0]
	move := len(args) > 1 && pureParseMoveArg(mrb, args[1])
	g, err := pureSnapshot(mrb, obj)
	if err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	if err := p.send(g); err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	if move {
		pureMarkMoved(mrb, obj)
	}
	return self
}

func purePortReceive(mrb *MrbState, self Value) Value {
	p, _ := mrb.DataGetInterface(self).(*pureRactorPort)
	if p == nil {
		mrb.Raise(mrb.typeError, "uninitialized Ractor::Port")
		return nilValue
	}
	if p.owner != pureCurrentRactor(mrb) {
		pureRaiseRactorErr(mrb, &pureRactorErr{kind: pErrRactor, msg: "only the owner Ractor can receive from a Port"})
		return nilValue
	}
	g, err := p.recv(mrb)
	if err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	v, err := g.materialize(mrb)
	if err != nil {
		pureRaiseRactorErr(mrb, err)
		return nilValue
	}
	return v
}

func purePortEqual(mrb *MrbState, self Value) Value {
	p1, _ := mrb.DataGetInterface(self).(*pureRactorPort)
	p2, _ := mrb.DataGetInterface(mrb.GetArgsFirst()).(*pureRactorPort)
	return BoolValue(p1 != nil && p1 == p2)
}

// --- Pure Wire Graph & Proc Transfer ---

type pureWireNode struct {
	kind   uint8
	intVal int64
	fltVal float64
	strVal string
	frozen bool
	excl   bool
	elems  []int
	ractor *pureRactorHandle
	port   *pureRactorPort
}

const (
	pwNil uint8 = iota
	pwTrue
	pwFalse
	pwFixnum
	pwFloat
	pwSymbol
	pwString
	pwArray
	pwHash
	pwRange
	pwRactor
	pwPort
	pwClass
)

type pureWireGraph struct {
	nodes []pureWireNode
	root  int
}

func pureSnapshot(mrb *MrbState, root Value) (*pureWireGraph, error) {
	seen := make(map[*RBasic]int)
	var nodes []pureWireNode
	add := func(n pureWireNode) int {
		idx := len(nodes)
		nodes = append(nodes, n)
		return idx
	}
	movedSym := mrb.Intern("@__oruby_moved")
	var cap func(v Value) (int, error)
	cap = func(v Value) (int, error) {
		switch v.Type() {
		case MrbTTFalse:
			if v.IsNil() {
				return add(pureWireNode{kind: pwNil}), nil
			}
			return add(pureWireNode{kind: pwFalse}), nil
		case MrbTTTrue:
			return add(pureWireNode{kind: pwTrue}), nil
		case MrbTTInteger:
			return add(pureWireNode{kind: pwFixnum, intVal: v.Int()}), nil
		case MrbTTFloat:
			return add(pureWireNode{kind: pwFloat, fltVal: v.Float64()}), nil
		case MrbTTSymbol:
			return add(pureWireNode{kind: pwSymbol, strVal: mrb.Name(v.Symbol())}), nil
		case MrbTTClass, MrbTTModule:
			path := mrb.ClassPath((*RClass)(unsafe.Pointer(v.objBasic())))
			if path.IsNil() {
				return -1, &pureRactorErr{kind: pErrIsolation, msg: "can not transfer anonymous class/module"}
			}
			return add(pureWireNode{kind: pwClass, strVal: mrb.String(path)}), nil
		case MrbTTCData:
			switch d := mrb.DataGetInterface(v).(type) {
			case *pureRactorHandle:
				return add(pureWireNode{kind: pwRactor, ractor: d}), nil
			case *pureRactorPort:
				return add(pureWireNode{kind: pwPort, port: d}), nil
			default:
				return -1, &pureRactorErr{kind: pErrIsolation, msg: "can not isolate " + mrb.ClassName(mrb.ClassOf(v))}
			}
		case MrbTTString:
			if !mrb.IVGet(v, movedSym).IsNil() {
				return -1, &pureRactorErr{kind: pErrMoved, msg: "can not access moved object"}
			}
			ptr := v.objBasic()
			if idx, ok := seen[ptr]; ok {
				return idx, nil
			}
			idx := add(pureWireNode{kind: pwString, strVal: mrb.String(v), frozen: v.objBasic().frozen})
			seen[ptr] = idx
			return idx, nil
		case MrbTTArray:
			if !mrb.IVGet(v, movedSym).IsNil() {
				return -1, &pureRactorErr{kind: pErrMoved, msg: "can not access moved object"}
			}
			ptr := v.objBasic()
			if idx, ok := seen[ptr]; ok {
				return idx, nil
			}
			elems := v.ary().slice()
			idx := add(pureWireNode{kind: pwArray, frozen: v.objBasic().frozen, elems: make([]int, len(elems))})
			seen[ptr] = idx
			for i, el := range elems {
				ei, err := cap(el)
				if err != nil {
					return -1, err
				}
				nodes[idx].elems[i] = ei
			}
			return idx, nil
		case MrbTTHash:
			if !mrb.IVGet(v, movedSym).IsNil() {
				return -1, &pureRactorErr{kind: pErrMoved, msg: "can not access moved object"}
			}
			ptr := v.objBasic()
			if idx, ok := seen[ptr]; ok {
				return idx, nil
			}
			idx := add(pureWireNode{kind: pwHash, frozen: v.objBasic().frozen})
			seen[ptr] = idx
			var capErr error
			v.hash().each(func(k, val Value) bool {
				ki, err := cap(k)
				if err != nil {
					capErr = err
					return false
				}
				vi, err := cap(val)
				if err != nil {
					capErr = err
					return false
				}
				nodes[idx].elems = append(nodes[idx].elems, ki, vi)
				return true
			})
			if capErr != nil {
				return -1, capErr
			}
			return idx, nil
		case MrbTTRange:
			ptr := v.objBasic()
			if idx, ok := seen[ptr]; ok {
				return idx, nil
			}
			r := v.rng()
			idx := add(pureWireNode{kind: pwRange, frozen: v.objBasic().frozen, excl: r.excl, elems: make([]int, 2)})
			seen[ptr] = idx
			bi, err := cap(r.beg)
			if err != nil {
				return -1, err
			}
			ei, err := cap(r.end)
			if err != nil {
				return -1, err
			}
			nodes[idx].elems[0] = bi
			nodes[idx].elems[1] = ei
			return idx, nil
		default:
			return -1, &pureRactorErr{kind: pErrIsolation, msg: "can not isolate " + mrb.ClassName(mrb.ClassOf(v))}
		}
	}
	idx, err := cap(root)
	if err != nil {
		return nil, err
	}
	return &pureWireGraph{nodes: nodes, root: idx}, nil
}

func (g *pureWireGraph) materialize(mrb *MrbState) (Value, error) {
	if g == nil || len(g.nodes) == 0 || g.root < 0 {
		return nilValue, nil
	}
	built := make([]Value, len(g.nodes))
	done := make([]bool, len(g.nodes))
	var build func(idx int) (Value, error)
	build = func(idx int) (Value, error) {
		if done[idx] {
			return built[idx], nil
		}
		n := &g.nodes[idx]
		switch n.kind {
		case pwNil:
			built[idx] = nilValue
			done[idx] = true
		case pwTrue:
			built[idx] = trueValue
			done[idx] = true
		case pwFalse:
			built[idx] = falseValue
			done[idx] = true
		case pwFixnum:
			built[idx] = IntValue(n.intVal)
			done[idx] = true
		case pwFloat:
			built[idx] = mrb.FloatValue(n.fltVal)
			done[idx] = true
		case pwSymbol:
			built[idx] = SymbolValue(mrb.Intern(n.strVal))
			done[idx] = true
		case pwClass:
			cur := mrb.objectClass
			for _, part := range strings.Split(n.strVal, "::") {
				c := mrb.ClassGetUnder(cur, part)
				if c == nil {
					return nilValue, &pureRactorErr{kind: pErrIsolation, msg: "undefined class " + n.strVal}
				}
				cur = c
			}
			built[idx] = cur.Value()
			done[idx] = true
		case pwRactor:
			built[idx] = wrapPureRactor(mrb, n.ractor)
			done[idx] = true
		case pwPort:
			built[idx] = wrapPurePort(mrb, n.port)
			done[idx] = true
		case pwString:
			s := mrb.StrNew(n.strVal)
			if n.frozen {
				s.Freeze()
			}
			built[idx] = s
			done[idx] = true
		case pwArray:
			ary := mrb.AryNewCapa(len(n.elems))
			built[idx] = ary
			done[idx] = true
			for _, ei := range n.elems {
				ev, err := build(ei)
				if err != nil {
					return nilValue, err
				}
				mrb.AryPush(ary, ev)
			}
			if n.frozen {
				ary.Freeze()
			}
		case pwHash:
			h := mrb.HashNewCapa(len(n.elems) / 2)
			built[idx] = h.Value()
			done[idx] = true
			for i := 0; i < len(n.elems); i += 2 {
				k, err := build(n.elems[i])
				if err != nil {
					return nilValue, err
				}
				v, err := build(n.elems[i+1])
				if err != nil {
					return nilValue, err
				}
				h.hash().set(mrb, k, v)
			}
			if n.frozen {
				h.Freeze()
			}
		case pwRange:
			beg, err := build(n.elems[0])
			if err != nil {
				return nilValue, err
			}
			end, err := build(n.elems[1])
			if err != nil {
				return nilValue, err
			}
			rng := mrb.RangeNew(beg, end, n.excl)
			if n.frozen {
				rng.Freeze()
			}
			built[idx] = rng
			done[idx] = true
		}
		return built[idx], nil
	}
	return build(g.root)
}

func pureIsShareable(mrb *MrbState, v Value, seen map[*RBasic]bool) bool {
	switch v.Type() {
	case MrbTTFalse, MrbTTTrue, MrbTTInteger, MrbTTFloat, MrbTTSymbol,
		MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass,
		MrbTTBigInt, MrbTTRational, MrbTTComplex:
		return true
	case MrbTTCData:
		switch mrb.DataGetInterface(v).(type) {
		case *pureRactorHandle, *pureRactorPort:
			return true
		default:
			cname := mrb.ClassName(mrb.ClassOf(v))
			if cname == "Regexp" || cname == "Time" {
				return v.objBasic().frozen
			}
			return false
		}
	case MrbTTProc:
		return v.objBasic().frozen
	case MrbTTObject:
		ptr := v.objBasic()
		if !ptr.frozen {
			return false
		}
		if seen[ptr] {
			return true
		}
		seen[ptr] = true
		for _, iv := range mrb.objVals(mrb.obj(v)) {
			if !pureIsShareable(mrb, iv, seen) {
				return false
			}
		}
		return true
	case MrbTTString:
		return v.objBasic().frozen
	case MrbTTArray:
		if !v.objBasic().frozen {
			return false
		}
		ptr := v.objBasic()
		if seen[ptr] {
			return true
		}
		seen[ptr] = true
		for _, el := range v.ary().slice() {
			if !pureIsShareable(mrb, el, seen) {
				return false
			}
		}
		return true
	case MrbTTHash:
		if !v.objBasic().frozen {
			return false
		}
		ptr := v.objBasic()
		if seen[ptr] {
			return true
		}
		seen[ptr] = true
		ok := true
		v.hash().each(func(k, val Value) bool {
			if !pureIsShareable(mrb, k, seen) || !pureIsShareable(mrb, val, seen) {
				ok = false
				return false
			}
			return true
		})
		return ok
	case MrbTTRange:
		if !v.objBasic().frozen {
			return false
		}
		ptr := v.objBasic()
		if seen[ptr] {
			return true
		}
		seen[ptr] = true
		r := v.rng()
		return pureIsShareable(mrb, r.beg, seen) && pureIsShareable(mrb, r.end, seen)
	default:
		return false
	}
}

// pureSendFreeze freezes v as MRI's make_shareable does, before its
// references are walked: by sending it freeze, so that an override runs
// (ActiveModel::Name#freeze memoizes its i18n keys first).
func pureSendFreeze(mrb *MrbState, v Value) error {
	if ObjFrozen(v) {
		return nil
	}
	if _, err := mrb.Funcall(v, "freeze"); err != nil {
		return err
	}
	if !ObjFrozen(v) {
		return &pureRactorErr{kind: pErrRactor, msg: "#freeze does not freeze object correctly"}
	}
	return nil
}

func pureFreezeForShare(mrb *MrbState, v Value, seen map[*RBasic]bool) error {
	switch v.Type() {
	case MrbTTFalse, MrbTTTrue, MrbTTInteger, MrbTTFloat, MrbTTSymbol,
		MrbTTClass, MrbTTModule, MrbTTSClass, MrbTTIClass,
		MrbTTBigInt, MrbTTRational, MrbTTComplex:
		return nil
	case MrbTTCData:
		switch mrb.DataGetInterface(v).(type) {
		case *pureRactorHandle, *pureRactorPort:
			return nil
		default:
			cname := mrb.ClassName(mrb.ClassOf(v))
			if cname == "Regexp" || cname == "Time" {
				v.Freeze()
				return nil
			}
			return &pureRactorErr{kind: pErrIsolation, msg: "can not make " + cname + " shareable"}
		}
	case MrbTTProc:
		if p := v.proc(); p != nil && p.env != nil && p.irep != nil {
			used := pureReferencedUpvars(p.irep)
			for i := 0; i < p.env.n; i++ {
				if !used[uint16(i)] {
					continue
				}
				val := p.env.get(i)
				if i == 0 && val.objBasic() == mrb.topSelf.objBasic() {
					continue
				}
				if err := pureFreezeForShare(mrb, val, seen); err != nil {
					return err
				}
			}
		}
		v.Freeze()
		return nil
	case MrbTTObject:
		ptr := v.objBasic()
		if seen[ptr] {
			return nil
		}
		seen[ptr] = true
		if err := pureSendFreeze(mrb, v); err != nil {
			return err
		}
		for _, iv := range mrb.objVals(mrb.obj(v)) {
			if err := pureFreezeForShare(mrb, iv, seen); err != nil {
				return err
			}
		}
		return nil
	case MrbTTString:
		return pureSendFreeze(mrb, v)
	case MrbTTArray:
		ptr := v.objBasic()
		if seen[ptr] {
			return nil
		}
		seen[ptr] = true
		if err := pureSendFreeze(mrb, v); err != nil {
			return err
		}
		for _, el := range v.ary().slice() {
			if err := pureFreezeForShare(mrb, el, seen); err != nil {
				return err
			}
		}
		return nil
	case MrbTTHash:
		ptr := v.objBasic()
		if seen[ptr] {
			return nil
		}
		seen[ptr] = true
		if err := pureSendFreeze(mrb, v); err != nil {
			return err
		}
		var ferr error
		v.hash().each(func(k, val Value) bool {
			if err := pureFreezeForShare(mrb, k, seen); err != nil {
				ferr = err
				return false
			}
			if err := pureFreezeForShare(mrb, val, seen); err != nil {
				ferr = err
				return false
			}
			return true
		})
		if ferr != nil {
			return ferr
		}
		return nil
	case MrbTTRange:
		ptr := v.objBasic()
		if seen[ptr] {
			return nil
		}
		seen[ptr] = true
		r := v.rng()
		if err := pureFreezeForShare(mrb, r.beg, seen); err != nil {
			return err
		}
		if err := pureFreezeForShare(mrb, r.end, seen); err != nil {
			return err
		}
		v.Freeze()
		return nil
	default:
		return &pureRactorErr{kind: pErrIsolation, msg: "can not make " + mrb.ClassName(mrb.ClassOf(v)) + " shareable"}
	}
}

func pureMarkMoved(mrb *MrbState, v Value) {
	if pureIsShareable(mrb, v, make(map[*RBasic]bool)) {
		return
	}
	sym := mrb.Intern("@__oruby_moved")
	switch v.Type() {
	case MrbTTString:
		mrb.strClear(mrb.str(v))
		mrb.IVSet(v, sym, trueValue)
		v.Freeze()
	case MrbTTArray:
		mrb.aryClear(mrb.ary(v))
		mrb.IVSet(v, sym, trueValue)
		v.Freeze()
	case MrbTTHash:
		v.hash().clear(mrb)
		mrb.IVSet(v, sym, trueValue)
		v.Freeze()
	}
}

type pureProcPayload struct {
	sharedIrep *Irep
	clonedIrep *Irep
	env        []*pureWireGraph
	envSelf    []bool
	upper      *pureProcPayload
}

func pureReferencedUpvars(ir *Irep) map[uint16]bool {
	used := make(map[uint16]bool)
	var walk func(cur *Irep, depth uint16)
	walk = func(cur *Irep, depth uint16) {
		for pc := 0; pc < len(cur.Iseq); {
			in := Decode(cur.Iseq, pc)
			if in.Invalid {
				break
			}
			if (in.Op == OpGETUPVAR || in.Op == OpSETUPVAR) && in.C == depth {
				used[in.B] = true
			}
			pc = in.Next
		}
		for _, sub := range cur.Reps {
			walk(sub, depth+1)
		}
	}
	walk(ir, 0)
	return used
}

func pureCloneIrep(src, dst *MrbState, ir *Irep) *Irep {
	if ir == nil {
		return nil
	}
	syms := make([]MrbSym, len(ir.Syms))
	for i, s := range ir.Syms {
		syms[i] = dst.Intern(src.Name(s))
	}
	reps := make([]*Irep, len(ir.Reps))
	for i, r := range ir.Reps {
		reps[i] = pureCloneIrep(src, dst, r)
	}
	return &Irep{
		Nlocals: ir.Nlocals,
		Nregs:   ir.Nregs,
		Flags:   ir.Flags,
		Iseq:    ir.Iseq,
		Pool:    ir.Pool,
		Syms:    syms,
		Reps:    reps,
		Catch:   ir.Catch,
		Debug:   ir.Debug,
	}
}

func pureCaptureProc(src *MrbState, p *RProc, seen map[*RBasic]bool) (*pureProcPayload, error) {
	if p == nil || p.isGo() {
		return nil, &pureRactorErr{kind: pErrIsolation, msg: "native blocks cannot be isolated"}
	}
	if p.strict() || p.isOrphan() {
		return nil, &pureRactorErr{kind: pErrIsolation, msg: "strict/orphan closures cannot be isolated"}
	}
	if seen[&p.RBasic] {
		return nil, &pureRactorErr{kind: pErrIsolation, msg: "recursive closures cannot be isolated"}
	}
	seen[&p.RBasic] = true

	out := &pureProcPayload{}
	if src.shared != nil {
		out.sharedIrep = p.irep
	} else {
		out.clonedIrep = p.irep
	}
	if p.env != nil {
		used := pureReferencedUpvars(p.irep)
		n := p.env.n
		out.env = make([]*pureWireGraph, n)
		out.envSelf = make([]bool, n)
		for i := 0; i < n; i++ {
			val := p.env.get(i)
			if i == 0 && val.objBasic() == src.topSelf.objBasic() {
				out.envSelf[i] = true
				continue
			}
			if !used[uint16(i)] {
				continue
			}
			if !pureIsShareable(src, val, make(map[*RBasic]bool)) {
				return nil, &pureRactorErr{kind: pErrIsolation, msg: "can not isolate proc (captures non-shareable " + src.ClassName(src.ClassOf(val)) + ")"}
			}
			g, err := pureSnapshot(src, val)
			if err != nil {
				return nil, err
			}
			out.env[i] = g
		}
	}
	if p.upper != nil {
		up, err := pureCaptureProc(src, p.upper, seen)
		if err != nil {
			return nil, err
		}
		out.upper = up
	}
	return out, nil
}

func (p *pureProcPayload) cloneSyms(src, dst *MrbState) {
	if p.clonedIrep != nil {
		p.clonedIrep = pureCloneIrep(src, dst, p.clonedIrep)
	}
	if p.upper != nil {
		p.upper.cloneSyms(src, dst)
	}
}

func (p *pureProcPayload) materialize(dst *MrbState) (*RProc, error) {
	ir := p.sharedIrep
	if ir == nil {
		ir = p.clonedIrep
	}
	proc := &RProc{irep: ir, tc: dst.objectClass}
	proc.tt = MrbTTProc
	proc.setClass(dst.procClass)
	dst.registerObj(&proc.RBasic)
	if len(p.env) > 0 {
		stack := make([]Value, len(p.env))
		for i, g := range p.env {
			if p.envSelf[i] {
				stack[i] = dst.topSelf
				continue
			}
			if g == nil {
				stack[i] = nilValue
				continue
			}
			v, err := g.materialize(dst)
			if err != nil {
				return nil, err
			}
			stack[i] = v
		}
		env := &REnv{heap: stack, n: len(stack), cxt: dst.c}
		env.tt = MrbTTEnv
		dst.registerObj(&env.RBasic)
		proc.env = env
	}
	if p.upper != nil {
		up, err := p.upper.materialize(dst)
		if err != nil {
			return nil, err
		}
		proc.upper = up
	}
	return proc, nil
}

// pureRactorShareableProc is Ruby 4.0's Ractor.shareable_proc and
// shareable_lambda (Rails defines constants with them), as gem/ractor's
// ractor.rb: the block keeps its own self (no Ractor runs Ruby in parallel
// with another), which define_method rebinds as on MRI; a self: that is not
// shareable is an error, as there.
func pureRactorShareableProc(lambda bool) MrbFuncV {
	return func(mrb *MrbState, _ Value) Value {
		args := mrb.GetArgs()
		if n := len(args); n > 0 && args[n-1].Type() == MrbTTHash {
			kw := args[n-1].hash()
			selfSym := SymbolValue(mrb.Intern("self"))
			var unknown []string
			kw.each(func(k, _ Value) bool {
				if k != selfSym {
					unknown = append(unknown, mrb.inspectString(k))
				}
				return true
			})
			if len(unknown) > 0 {
				word := "keyword"
				if len(unknown) > 1 {
					word = "keywords"
				}
				return mrb.Raise(mrb.argumentError, "unknown "+word+": "+strings.Join(unknown, ", "))
			}
			if recv, ok := kw.get(mrb, selfSym); ok && !pureIsShareable(mrb, recv, make(map[*RBasic]bool)) {
				return mrb.Raise(mrb.ClassGetUnder(mrb.ClassGet("Ractor"), "IsolationError"), "self should be shareable: "+mrb.inspectString(recv))
			}
			args = args[:n-1]
		}
		if len(args) > 0 {
			return mrb.Raise(mrb.argumentError, fmt.Sprintf("wrong number of arguments (given %d, expected 0)", len(args)))
		}
		blk := mrb.GetArgsBlock()
		if blk.Type() != MrbTTProc {
			return mrb.Raise(mrb.argumentError, "tried to create Proc object without a block")
		}
		// MRI converts only a literal block and returns a Proc passed with
		// & as it is. A literal block is never a lambda, so shareable_proc
		// keeps a lambda (net-imap passes one with &, its return must stay
		// local); shareable_lambda converts any proc, as Kernel#lambda here
		// (a Proc does not record whether it was literal)
		escapeValue(blk)
		src := blk.proc()
		if src.strict() == lambda || !lambda {
			return blk
		}
		p := mrb.procAlloc(src.irep)
		p.fn, p.upper, p.env, p.tc, p.aot, p.r2kw = src.fn, src.upper, src.env, src.tc, src.aot, src.r2kw
		p.refinements = src.refinements
		p.flags = src.flags&^(procLazy|procOrphan|procInPE) | procStrict
		return p.Value()
	}
}
