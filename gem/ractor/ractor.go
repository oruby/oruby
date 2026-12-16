//go:build !oruby_pure

package ractor

import (
	_ "embed"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/gem/rb"
)

//go:embed ractor.rb
var ractorRb []byte

func init() {
	oruby.Gem("ractor", func(mrb *oruby.MrbState) interface{} {
		cRactor := mrb.DefineClass("Ractor", mrb.ObjectClass())
		cRactor.AttachType((*ractorHandle)(nil))

		cPort := mrb.DefineClassUnder(cRactor, "Port", mrb.ObjectClass())
		cPort.AttachType((*ractorPort)(nil))

		// Class methods
		mrb.DefineClassMethod(cRactor, "__oruby_new", ractorNew, mrb.ArgsReq(2)|mrb.ArgsBlock())
		mrb.DefineClassMethod(cRactor, "current", ractorCurrent, mrb.ArgsNone())
		mrb.DefineClassMethod(cRactor, "main", ractorMain, mrb.ArgsNone())
		mrb.DefineClassMethod(cRactor, "main?", ractorMainQ, mrb.ArgsNone())
		mrb.DefineClassMethod(cRactor, "count", ractorCount, mrb.ArgsNone())
		mrb.DefineClassMethod(cRactor, "receive", ractorReceive, mrb.ArgsNone())
		mrb.DefineClassMethod(cRactor, "receive_if", ractorReceiveIf, mrb.ArgsBlock())
		mrb.DefineClassMethod(cRactor, "__oruby_yield", ractorYield, mrb.ArgsReq(2))
		mrb.DefineClassMethod(cRactor, "shareable?", ractorShareableQ, mrb.ArgsReq(1))
		mrb.DefineClassMethod(cRactor, "__oruby_make_shareable", ractorMakeShareable, mrb.ArgsReq(2))
		mrb.DefineClassMethod(cRactor, "__oruby_select", ractorSelect, mrb.ArgsReq(4))
		mrb.DefineClassMethod(cRactor, "__oruby_locals", ractorLocals, mrb.ArgsNone())

		// Instance methods
		cRactor.DefineMethod("__oruby_send", ractorSend, mrb.ArgsReq(2))
		cRactor.DefineMethod("take", ractorTake, mrb.ArgsNone())
		cRactor.DefineMethod("value", ractorValue, mrb.ArgsNone())
		cRactor.DefineMethod("join", ractorJoin, mrb.ArgsNone())
		cRactor.DefineMethod("name", ractorName, mrb.ArgsNone())
		cRactor.DefineMethod("default_port", ractorDefaultPort, mrb.ArgsNone())
		cRactor.DefineMethod("close_incoming", ractorCloseIncoming, mrb.ArgsNone())
		cRactor.DefineMethod("close_outgoing", ractorCloseOutgoing, mrb.ArgsNone())
		cRactor.DefineMethod("__oruby_id", ractorID, mrb.ArgsNone())
		cRactor.DefineMethod("__oruby_status", ractorStatus, mrb.ArgsNone())
		cRactor.DefineMethod("==", ractorEqual, mrb.ArgsReq(1))
		cRactor.DefineMethod("eql?", ractorEqual, mrb.ArgsReq(1))
		cRactor.DefineMethod("hash", ractorHash, mrb.ArgsNone())

		// Ractor::Port methods
		cPort.DefineMethod("initialize", portInitialize, mrb.ArgsNone())
		cPort.DefineMethod("__oruby_send", portSend, mrb.ArgsReq(2))
		cPort.DefineMethod("receive", portReceive, mrb.ArgsNone())
		cPort.DefineMethod("close", portClose, mrb.ArgsNone())
		cPort.DefineMethod("closed?", portClosedQ, mrb.ArgsNone())
		cPort.DefineMethod("__oruby_id", portID, mrb.ArgsNone())
		cPort.DefineMethod("==", portEqual, mrb.ArgsReq(1))
		cPort.DefineMethod("eql?", portEqual, mrb.ArgsReq(1))
		cPort.DefineMethod("hash", portHash, mrb.ArgsNone())

		rb.LoadRuby(mrb, "<internal:ractor>", ractorRb)

		return nil
	})
}

var (
	ractorStates sync.Map // *oruby.MrbState -> *ractorHandle
	portSeq      atomic.Uint64
)

type ractorGroup struct {
	main      *ractorHandle
	nextID    atomic.Uint64
	liveCount atomic.Int64

	poolMu     sync.Mutex
	pool       []*oruby.MrbState
	poolClosed bool
}

const maxCgoRactorPool = 8

func (g *ractorGroup) acquireState(parent *oruby.MrbState) *oruby.MrbState {
	g.poolMu.Lock()
	if !g.poolClosed && len(g.pool) > 0 {
		n := len(g.pool) - 1
		st := g.pool[n]
		g.pool[n] = nil
		g.pool = g.pool[:n]
		g.poolMu.Unlock()
		return st
	}
	g.poolMu.Unlock()

	child := oruby.MrbOpen()
	parent.CopyLazyFeatures(child)
	return child
}

func (g *ractorGroup) releaseState(child *oruby.MrbState) {
	if child == nil {
		return
	}
	cRactor := child.ClassGet("Ractor")
	if !cRactor.IsNil() {
		child.IVSet(cRactor.Value(), child.Intern("@__oruby_ractor_locals"), child.NilValue())
	}
	g.poolMu.Lock()
	if !g.poolClosed && len(g.pool) < maxCgoRactorPool {
		g.pool = append(g.pool, child)
		g.poolMu.Unlock()
		return
	}
	g.poolMu.Unlock()
	child.Close()
}

func (g *ractorGroup) closePool() {
	g.poolMu.Lock()
	g.poolClosed = true
	states := g.pool
	g.pool = nil
	g.poolMu.Unlock()
	for _, st := range states {
		st.Close()
	}
}

type remoteFailure struct {
	className string
	message   string
	backtrace []string
}

type ractorHandle struct {
	group    *ractorGroup
	id       uint64
	name     string
	isMain   bool
	incoming *ractorPort
	outgoing *ractorPort
	done     chan struct{}

	mu          sync.Mutex
	status      string
	result      *wireGraph
	resultTaken bool
	remoteErr   *remoteFailure
}

type ractorPort struct {
	id    uint64
	owner *ractorHandle

	mu            sync.Mutex
	closed        bool
	queue         []*wireGraph
	notify        chan struct{}
	selectWaiters []chan struct{}
}

func newPort(owner *ractorHandle) *ractorPort {
	return &ractorPort{
		id:     portSeq.Add(1),
		owner:  owner,
		notify: make(chan struct{}, 1),
	}
}

func currentHandle(mrb *oruby.MrbState) *ractorHandle {
	if v, ok := ractorStates.Load(mrb); ok {
		return v.(*ractorHandle)
	}
	g := &ractorGroup{}
	g.nextID.Store(1)
	g.liveCount.Store(1)
	h := &ractorHandle{
		group:  g,
		id:     1,
		name:   "main",
		isMain: true,
		done:   make(chan struct{}),
		status: "created",
	}
	h.incoming = newPort(h)
	h.outgoing = newPort(h)
	h.status = "running"
	g.main = h
	actual, loaded := ractorStates.LoadOrStore(mrb, h)
	if loaded {
		return actual.(*ractorHandle)
	}
	mrb.WaitGroup.Add(1)
	go func() {
		defer mrb.WaitGroup.Done()
		<-mrb.ExitChan()
		g.closePool()
	}()
	return h
}

func wrapRactorHandle(mrb *oruby.MrbState, h *ractorHandle) oruby.Value {
	cls := mrb.ClassGet("Ractor")
	return mrb.DataWrapInterface(cls, h).Value()
}

func wrapRactorPort(mrb *oruby.MrbState, p *ractorPort) oruby.Value {
	cRactor := mrb.ClassGet("Ractor")
	cPort := mrb.ClassGetUnder(cRactor, "Port")
	return mrb.DataWrapInterface(cPort, p).Value()
}

func raiseRactorErr(mrb *oruby.MrbState, err error) oruby.MrbValue {
	var re *ractorError
	if errors.As(err, &re) {
		cRactor := mrb.ClassGet("Ractor")
		switch re.kind {
		case errIsolation:
			return mrb.ClassGetUnder(cRactor, "IsolationError").Raise(re.msg)
		case errClosed:
			return mrb.ClassGetUnder(cRactor, "ClosedError").Raise(re.msg)
		case errMoved:
			return mrb.ClassGetUnder(cRactor, "MovedError").Raise(re.msg)
		case errRactor:
			return mrb.ClassGetUnder(cRactor, "Error").Raise(re.msg)
		case errType:
			return mrb.ETypeError().Raise(re.msg)
		case errArg:
			return mrb.EArgumentError().Raise(re.msg)
		}
	}
	return mrb.RaiseError(err)
}

func raiseRemoteError(mrb *oruby.MrbState, h *ractorHandle, rf *remoteFailure) oruby.MrbValue {
	cRactor := mrb.ClassGet("Ractor")
	cRemote := mrb.ClassGetUnder(cRactor, "RemoteError")
	msg := fmt.Sprintf("thrown by remote Ractor: %s (%s)", rf.message, rf.className)
	exc, err := cRemote.New(msg)
	if err != nil {
		return mrb.RaiseError(err)
	}
	mrb.IVSet(exc, mrb.Intern("@ractor"), wrapRactorHandle(mrb, h))
	return mrb.RaiseObj(exc)
}

func (p *ractorPort) broadcast() {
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

func (p *ractorPort) addSelectWaiter(ch chan struct{}) {
	p.mu.Lock()
	p.selectWaiters = append(p.selectWaiters, ch)
	p.mu.Unlock()
}

func (p *ractorPort) removeSelectWaiter(ch chan struct{}) {
	p.mu.Lock()
	for i, w := range p.selectWaiters {
		if w == ch {
			p.selectWaiters = append(p.selectWaiters[:i], p.selectWaiters[i+1:]...)
			break
		}
	}
	p.mu.Unlock()
}

func (p *ractorPort) send(msg *wireGraph) error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return &ractorError{kind: errClosed, msg: "The port was already closed"}
	}
	p.queue = append(p.queue, msg)
	p.broadcast()
	p.mu.Unlock()
	return nil
}

func (p *ractorPort) close() {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		p.broadcast()
	}
	p.mu.Unlock()
}

func (p *ractorPort) tryPop() (*wireGraph, bool, bool) {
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

func (p *ractorPort) recv(mrb *oruby.MrbState) (*wireGraph, error) {
	for {
		if msg, ok, closed := p.tryPop(); ok {
			return msg, nil
		} else if closed {
			return nil, &ractorError{kind: errClosed, msg: "The port was already closed"}
		}
		ctx := mrb.GoContext()
		var waitErr error
		mrb.Blocking(func() {
			select {
			case <-p.notify:
			case <-ctx.Done():
				waitErr = mrb.ContextErr(ctx)
			case <-mrb.SignalWake():
				waitErr = mrb.CheckSignals()
			}
		})
		if waitErr != nil {
			return nil, waitErr
		}
	}
}

func (h *ractorHandle) setStatus(s string) {
	h.mu.Lock()
	h.status = s
	h.mu.Unlock()
}

func ractorNew(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	args, proc := mrb.GetArgsWithBlock()
	nameVal := args.Item(0)
	argsVal := args.Item(1)

	var name string
	if !nameVal.IsNil() {
		if nameVal.Type() != oruby.MrbTTString && nameVal.Type() != oruby.MrbTTSymbol {
			return mrb.Raise(mrb.ETypeError(), "name must be String or Symbol")
		}
		name = nameVal.String()
	}
	if proc.IsNil() || proc.IsCFunc() {
		return mrb.Raise(mrb.EArgumentError(), "must be called with an interpreted Ruby block")
	}

	parent := currentHandle(mrb)
	procData, err := captureProcPayload(mrb, proc, make(map[uintptr]bool))
	if err != nil {
		return raiseRactorErr(mrb, err)
	}

	nArgs := argsVal.Len()
	argPayloads := make([]*wireGraph, nArgs)
	for i := 0; i < nArgs; i++ {
		g, err := snapshotGraph(mrb, mrb.AryEntry(argsVal, i))
		if err != nil {
			return raiseRactorErr(mrb, err)
		}
		argPayloads[i] = g
	}

	child := parent.group.acquireState(mrb)

	h := &ractorHandle{
		group:  parent.group,
		id:     parent.group.nextID.Add(1),
		name:   name,
		done:   make(chan struct{}),
		status: "created",
	}
	h.incoming = newPort(h)
	h.outgoing = newPort(h)
	h.group.liveCount.Add(1)
	ractorStates.Store(child, h)

	mrb.WaitGroup.Add(1)
	go h.run(mrb, child, procData, argPayloads)

	return wrapRactorHandle(mrb, h)
}

func (h *ractorHandle) run(parent, child *oruby.MrbState, procData *procPayload, argPayloads []*wireGraph) {
	defer parent.WaitGroup.Done()
	defer h.group.liveCount.Add(-1)

	startGVCount := child.FGlobalVariables().Len()
	var startConstCount int
	if cv, err := child.Funcall(child.ObjectClass().Value(), child.Intern("constants")); err == nil {
		startConstCount = cv.Len()
	}
	reusable := false
	var registered []oruby.MrbValue

	defer func() {
		for _, rv := range registered {
			child.GCUnregister(rv)
		}
		ractorStates.Delete(child)
		if reusable && !child.ThreadsActive() {
			curGVCount := child.FGlobalVariables().Len()
			curConstCount := startConstCount
			if cv, err := child.Funcall(child.ObjectClass().Value(), child.Intern("constants")); err == nil {
				curConstCount = cv.Len()
			}
			if curGVCount == startGVCount && curConstCount == startConstCount {
				h.group.releaseState(child)
				h.incoming.close()
				close(h.done)
				h.outgoing.close()
				return
			}
		}
		child.Close()
		h.incoming.close()
		close(h.done)
		h.outgoing.close()
	}()

	h.setStatus("running")
	defer func() {
		if r := recover(); r != nil {
			h.mu.Lock()
			h.remoteErr = &remoteFailure{
				className: "RuntimeError",
				message:   fmt.Sprintf("ractor panic: %v", r),
			}
			h.status = "terminated"
			h.mu.Unlock()
		}
	}()

	proc, err := procData.materialize(child)
	if err != nil {
		h.mu.Lock()
		h.remoteErr = &remoteFailure{className: "RuntimeError", message: err.Error()}
		h.status = "terminated"
		h.mu.Unlock()
		return
	}
	child.GCRegister(proc)
	registered = append(registered, proc)

	callArgs := make([]interface{}, len(argPayloads))
	for i, g := range argPayloads {
		v, err := g.materialize(child)
		if err != nil {
			h.mu.Lock()
			h.remoteErr = &remoteFailure{className: "RuntimeError", message: err.Error()}
			h.status = "terminated"
			h.mu.Unlock()
			return
		}
		child.GCRegister(v)
		registered = append(registered, v)
		callArgs[i] = v
	}

	val, err := child.YieldArgvE(proc, callArgs...)
	if err != nil {
		var re *oruby.RubyError
		rf := &remoteFailure{className: "RuntimeError", message: err.Error()}
		if errors.As(err, &re) {
			rf.className = re.Class
			rf.message = re.Message
			rf.backtrace = append([]string(nil), re.Backtrace...)
			re.Release()
		}
		h.mu.Lock()
		h.remoteErr = rf
		h.status = "terminated"
		h.mu.Unlock()
		return
	}

	resGraph, err := snapshotGraph(child, val)
	h.mu.Lock()
	if err != nil {
		h.remoteErr = &remoteFailure{className: "Ractor::IsolationError", message: err.Error()}
	} else {
		h.result = resGraph
		reusable = true
	}
	h.status = "terminated"
	h.mu.Unlock()
}

func ractorCurrent(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	return wrapRactorHandle(mrb, currentHandle(mrb))
}

func ractorMain(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	return wrapRactorHandle(mrb, currentHandle(mrb).group.main)
}

func ractorMainQ(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	return mrb.BoolValue(currentHandle(mrb).isMain)
}

func ractorCount(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	return mrb.Int64Value(currentHandle(mrb).group.liveCount.Load())
}

func ractorLocals(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	cRactor := mrb.ClassGet("Ractor")
	sym := mrb.Intern("@__oruby_ractor_locals")
	h := mrb.IVGet(cRactor.Value(), sym)
	if h.IsNil() {
		h = mrb.HashNew().Value()
		mrb.IVSet(cRactor.Value(), sym, h)
	}
	return h
}

func ractorSend(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor")
	}
	args := mrb.GetArgs().Slice()
	obj, move := args[0], args[1].Bool()
	g, err := snapshotGraph(mrb, obj)
	if err != nil {
		return raiseRactorErr(mrb, err)
	}
	if err := h.incoming.send(g); err != nil {
		return raiseRactorErr(mrb, err)
	}
	if move {
		markMoved(mrb, obj)
	}
	return self
}

func ractorReceive(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	h := currentHandle(mrb)
	h.setStatus("blocking")
	defer h.setStatus("running")
	g, err := h.incoming.recv(mrb)
	if err != nil {
		return raiseRactorErr(mrb, err)
	}
	v, err := g.materialize(mrb)
	if err != nil {
		return raiseRactorErr(mrb, err)
	}
	return v
}

func ractorReceiveIf(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	_, proc := mrb.GetArgsWithBlock()
	if proc.IsNil() {
		return mrb.Raise(mrb.EArgumentError(), "no block given")
	}
	h := currentHandle(mrb)
	h.setStatus("blocking")
	defer h.setStatus("running")

	var checked int
	for {
		p := h.incoming
		p.mu.Lock()
		n := len(p.queue)
		var matched *wireGraph
		var matchIdx int = -1
		if checked < n {
			snap := make([]*wireGraph, n-checked)
			copy(snap, p.queue[checked:])
			p.mu.Unlock()

			for i, g := range snap {
				v, err := g.materialize(mrb)
				if err != nil {
					return raiseRactorErr(mrb, err)
				}
				res, err := mrb.YieldE(proc, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if res.Bool() {
					matched = g
					matchIdx = checked + i
					break
				}
			}
			if matched != nil {
				p.mu.Lock()
				if matchIdx < len(p.queue) && p.queue[matchIdx] == matched {
					p.queue = append(p.queue[:matchIdx], p.queue[matchIdx+1:]...)
				} else {
					for j, q := range p.queue {
						if q == matched {
							p.queue = append(p.queue[:j], p.queue[j+1:]...)
							break
						}
					}
				}
				p.mu.Unlock()
				v, err := matched.materialize(mrb)
				if err != nil {
					return raiseRactorErr(mrb, err)
				}
				return v
			}
			checked += len(snap)
			continue
		}
		closed := p.closed
		p.mu.Unlock()
		if closed {
			return raiseRactorErr(mrb, &ractorError{kind: errClosed, msg: "The port was already closed"})
		}
		ctx := mrb.GoContext()
		var waitErr error
		mrb.Blocking(func() {
			select {
			case <-p.notify:
			case <-ctx.Done():
				waitErr = mrb.ContextErr(ctx)
			case <-mrb.SignalWake():
				waitErr = mrb.CheckSignals()
			}
		})
		if waitErr != nil {
			return mrb.RaiseError(waitErr)
		}
	}
}

func ractorYield(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	args := mrb.GetArgs().Slice()
	obj, move := args[0], args[1].Bool()
	g, err := snapshotGraph(mrb, obj)
	if err != nil {
		return raiseRactorErr(mrb, err)
	}
	h := currentHandle(mrb)
	if err := h.outgoing.send(g); err != nil {
		return raiseRactorErr(mrb, err)
	}
	if move {
		markMoved(mrb, obj)
	}
	return mrb.NilValue()
}

func waitRactorDone(mrb *oruby.MrbState, h *ractorHandle) error {
	for {
		select {
		case <-h.done:
			return nil
		default:
		}
		ctx := mrb.GoContext()
		var waitErr error
		mrb.Blocking(func() {
			select {
			case <-h.done:
			case <-ctx.Done():
				waitErr = mrb.ContextErr(ctx)
			case <-mrb.SignalWake():
				waitErr = mrb.CheckSignals()
			}
		})
		if waitErr != nil {
			return waitErr
		}
	}
}

func ractorTake(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor")
	}
	cur := currentHandle(mrb)
	cur.setStatus("blocking")
	defer cur.setStatus("running")

	for {
		if msg, ok, _ := h.outgoing.tryPop(); ok {
			v, err := msg.materialize(mrb)
			if err != nil {
				return raiseRactorErr(mrb, err)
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
				return raiseRemoteError(mrb, h, rf)
			}
			if taken {
				return raiseRactorErr(mrb, &ractorError{kind: errClosed, msg: "The outgoing port was already closed"})
			}
			v, err := res.materialize(mrb)
			if err != nil {
				return raiseRactorErr(mrb, err)
			}
			return v
		default:
		}
		ctx := mrb.GoContext()
		var waitErr error
		mrb.Blocking(func() {
			select {
			case <-h.outgoing.notify:
			case <-h.done:
			case <-ctx.Done():
				waitErr = mrb.ContextErr(ctx)
			case <-mrb.SignalWake():
				waitErr = mrb.CheckSignals()
			}
		})
		if waitErr != nil {
			return mrb.RaiseError(waitErr)
		}
	}
}

func ractorValue(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor")
	}
	cur := currentHandle(mrb)
	cur.setStatus("blocking")
	defer cur.setStatus("running")

	if err := waitRactorDone(mrb, h); err != nil {
		return mrb.RaiseError(err)
	}
	h.mu.Lock()
	rf := h.remoteErr
	res := h.result
	h.mu.Unlock()
	if rf != nil {
		return raiseRemoteError(mrb, h, rf)
	}
	v, err := res.materialize(mrb)
	if err != nil {
		return raiseRactorErr(mrb, err)
	}
	return v
}

func ractorJoin(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor")
	}
	cur := currentHandle(mrb)
	cur.setStatus("blocking")
	defer cur.setStatus("running")

	if err := waitRactorDone(mrb, h); err != nil {
		return mrb.RaiseError(err)
	}
	h.mu.Lock()
	rf := h.remoteErr
	h.mu.Unlock()
	if rf != nil {
		return raiseRemoteError(mrb, h, rf)
	}
	return self
}

func ractorSelect(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	args := mrb.GetArgs().Slice()
	targetsVal := args[0]
	hasYield := args[1].Bool()
	yieldVal := args[2]

	n := targetsVal.Len()
	if n == 0 && !hasYield {
		return mrb.Raise(mrb.EArgumentError(), "specify at least one Ractor or Port")
	}

	cur := currentHandle(mrb)
	type selTarget struct {
		obj    oruby.Value
		ractor *ractorHandle
		port   *ractorPort
	}
	targets := make([]selTarget, n)
	wakeup := make(chan struct{}, 1)
	var watched []*ractorPort

	for i := 0; i < n; i++ {
		obj := mrb.AryEntry(targetsVal, i)
		switch d := mrb.Data(obj).(type) {
		case *ractorHandle:
			targets[i] = selTarget{obj: obj, ractor: d}
			watched = append(watched, d.outgoing)
			d.outgoing.addSelectWaiter(wakeup)
		case *ractorPort:
			if d.owner != cur {
				for _, p := range watched {
					p.removeSelectWaiter(wakeup)
				}
				return raiseRactorErr(mrb, &ractorError{kind: errRactor, msg: "only the owner Ractor can receive from a Port"})
			}
			targets[i] = selTarget{obj: obj, port: d}
			watched = append(watched, d)
			d.addSelectWaiter(wakeup)
		default:
			for _, p := range watched {
				p.removeSelectWaiter(wakeup)
			}
			return mrb.Raise(mrb.ETypeError(), "Ractor or Ractor::Port expected")
		}
	}
	defer func() {
		for _, p := range watched {
			p.removeSelectWaiter(wakeup)
		}
	}()

	var yieldGraph *wireGraph
	if hasYield {
		var err error
		yieldGraph, err = snapshotGraph(mrb, yieldVal)
		if err != nil {
			return raiseRactorErr(mrb, err)
		}
	}

	cur.setStatus("blocking")
	defer cur.setStatus("running")

	for {
		for _, t := range targets {
			if t.port != nil {
				if msg, ok, closed := t.port.tryPop(); ok {
					v, err := msg.materialize(mrb)
					if err != nil {
						return raiseRactorErr(mrb, err)
					}
					return mrb.AryNewFromValues(t.obj, v).Value()
				} else if closed {
					return raiseRactorErr(mrb, &ractorError{kind: errClosed, msg: "The port was already closed"})
				}
			} else {
				if msg, ok, _ := t.ractor.outgoing.tryPop(); ok {
					v, err := msg.materialize(mrb)
					if err != nil {
						return raiseRactorErr(mrb, err)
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
						return raiseRemoteError(mrb, t.ractor, rf)
					}
					if taken {
						return raiseRactorErr(mrb, &ractorError{kind: errClosed, msg: "The outgoing port was already closed"})
					}
					v, err := res.materialize(mrb)
					if err != nil {
						return raiseRactorErr(mrb, err)
					}
					return mrb.AryNewFromValues(t.obj, v).Value()
				default:
				}
			}
		}

		if hasYield {
			if err := cur.outgoing.send(yieldGraph); err != nil {
				return raiseRactorErr(mrb, err)
			}
			return mrb.AryNewFromValues(mrb.SymbolValue(mrb.Intern("yield")), mrb.NilValue()).Value()
		}

		ctx := mrb.GoContext()
		var waitErr error
		mrb.Blocking(func() {
			select {
			case <-wakeup:
			case <-ctx.Done():
				waitErr = mrb.ContextErr(ctx)
			case <-mrb.SignalWake():
				waitErr = mrb.CheckSignals()
			}
		})
		if waitErr != nil {
			return mrb.RaiseError(waitErr)
		}
	}
}

func ractorShareableQ(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	return mrb.BoolValue(isShareable(mrb, mrb.GetArgsFirst(), make(map[uintptr]bool)))
}

func ractorMakeShareable(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	args := mrb.GetArgs().Slice()
	v, err := makeShareable(mrb, args[0], args[1].Bool())
	if err != nil {
		return raiseRactorErr(mrb, err)
	}
	return v
}

func ractorName(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil || h.name == "" {
		return mrb.NilValue()
	}
	return mrb.StrNew(h.name)
}

func ractorDefaultPort(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor")
	}
	return wrapRactorPort(mrb, h.incoming)
}

func ractorCloseIncoming(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor")
	}
	h.incoming.close()
	return mrb.NilValue()
}

func ractorCloseOutgoing(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor")
	}
	h.outgoing.close()
	return mrb.NilValue()
}

func ractorID(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.Int64Value(0)
	}
	return mrb.Int64Value(int64(h.id))
}

func ractorStatus(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.StrNew("terminated")
	}
	h.mu.Lock()
	s := h.status
	h.mu.Unlock()
	return mrb.StrNew(s)
}

func ractorEqual(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h1, ok1 := mrb.Data(self).(*ractorHandle)
	h2, ok2 := mrb.Data(mrb.GetArgsFirst()).(*ractorHandle)
	return mrb.BoolValue(ok1 && ok2 && h1 == h2)
}

func ractorHash(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	h, ok := mrb.Data(self).(*ractorHandle)
	if !ok || h == nil {
		return mrb.Int64Value(0)
	}
	return mrb.Int64Value(int64(h.id))
}

func portInitialize(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	mrb.DataSetInterface(self, newPort(currentHandle(mrb)))
	return self
}

func portSend(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	p, ok := mrb.Data(self).(*ractorPort)
	if !ok || p == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor::Port")
	}
	args := mrb.GetArgs().Slice()
	obj, move := args[0], args[1].Bool()
	g, err := snapshotGraph(mrb, obj)
	if err != nil {
		return raiseRactorErr(mrb, err)
	}
	if err := p.send(g); err != nil {
		return raiseRactorErr(mrb, err)
	}
	if move {
		markMoved(mrb, obj)
	}
	return self
}

func portReceive(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	p, ok := mrb.Data(self).(*ractorPort)
	if !ok || p == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor::Port")
	}
	cur := currentHandle(mrb)
	if p.owner != cur {
		return raiseRactorErr(mrb, &ractorError{kind: errRactor, msg: "only the owner Ractor can receive from a Port"})
	}
	cur.setStatus("blocking")
	defer cur.setStatus("running")
	g, err := p.recv(mrb)
	if err != nil {
		return raiseRactorErr(mrb, err)
	}
	v, err := g.materialize(mrb)
	if err != nil {
		return raiseRactorErr(mrb, err)
	}
	return v
}

func portClose(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	p, ok := mrb.Data(self).(*ractorPort)
	if !ok || p == nil {
		return mrb.Raise(mrb.ETypeError(), "uninitialized Ractor::Port")
	}
	p.close()
	return self
}

func portClosedQ(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	p, ok := mrb.Data(self).(*ractorPort)
	if !ok || p == nil {
		return mrb.TrueValue()
	}
	p.mu.Lock()
	closed := p.closed
	p.mu.Unlock()
	return mrb.BoolValue(closed)
}

func portID(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	p, ok := mrb.Data(self).(*ractorPort)
	if !ok || p == nil {
		return mrb.Int64Value(0)
	}
	return mrb.Int64Value(int64(p.id))
}

func portEqual(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	p1, ok1 := mrb.Data(self).(*ractorPort)
	p2, ok2 := mrb.Data(mrb.GetArgsFirst()).(*ractorPort)
	return mrb.BoolValue(ok1 && ok2 && p1 == p2)
}

func portHash(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
	p, ok := mrb.Data(self).(*ractorPort)
	if !ok || p == nil {
		return mrb.Int64Value(0)
	}
	return mrb.Int64Value(int64(p.id))
}
