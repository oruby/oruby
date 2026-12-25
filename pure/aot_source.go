package pure

import (
	"sync"
	"sync/atomic"
)

type rubySourceFrame struct {
	file  string
	line  int
	label string
}

// aotSourceFrame is a compiled Ruby frame: its file and label by their
// AotSourceMeta id, so the frame holds no pointers (pushing it needs no GC
// write barrier) and is 12 bytes.
type aotSourceFrame struct {
	meta uint32
	line int32
	ci   int32
}

type aotSourceMeta struct{ file, label string }

// the file and label of every compiled method, by id (AotSourceMeta);
// list is replaced, never changed in place, so readers need no lock
var aotSourceMetas struct {
	sync.Mutex
	list atomic.Pointer[[]aotSourceMeta]
	ids  map[aotSourceMeta]uint32
}

// AotSourceMeta is the id of a compiled method's file and label, for
// AotSourcePushMeta. Generated code calls it once per method, at package
// initialization.
func AotSourceMeta(file, label string) uint32 {
	m := &aotSourceMetas
	m.Lock()
	defer m.Unlock()
	k := aotSourceMeta{file, label}
	var old []aotSourceMeta
	if p := m.list.Load(); p != nil {
		old = *p
	}
	if m.ids == nil {
		m.ids = make(map[aotSourceMeta]uint32, len(old))
		for i, o := range old {
			m.ids[o] = uint32(i)
		}
	}
	if id, ok := m.ids[k]; ok {
		return id
	}
	id := uint32(len(old))
	// a new backing array when it grows; appending in place within capacity
	// is safe too, as readers only index below their own length
	list := append(old, k)
	m.list.Store(&list)
	m.ids[k] = id
	return id
}

// dropSourceMetaIDs frees the index AotSourceMeta finds known methods by:
// once a program serves requests its packages are initialized, and with
// lazy frames nothing else asks for an id. A later AotSourceMeta builds the
// index again.
func dropSourceMetaIDs() {
	if !aotLazyFrames() {
		return
	}
	aotSourceMetas.Lock()
	aotSourceMetas.ids = nil
	aotSourceMetas.Unlock()
}

func (f aotSourceFrame) source() rubySourceFrame {
	k := (*aotSourceMetas.list.Load())[f.meta]
	return rubySourceFrame{file: k.file, line: int(f.line), label: k.label}
}

// AotSourcePushMeta records a compiled Ruby frame above the current VM
// frame. The stack lives in the execution context so suspended fibers
// retain it.
func (mrb *MrbState) AotSourcePushMeta(meta uint32, line int) int {
	c := mrb.c
	n := len(c.aotFrames)
	c.aotFrames = append(c.aotFrames, aotSourceFrame{meta, int32(line), int32(c.ci)})
	return n
}

// AotSourcePush is AotSourcePushMeta by file and label.
func (mrb *MrbState) AotSourcePush(file string, line int, label string) int {
	return mrb.AotSourcePushMeta(AotSourceMeta(file, label), line)
}

func (mrb *MrbState) AotSourceLine(index, line int) {
	mrb.c.aotFrames[index].line = int32(line)
}

func (mrb *MrbState) AotSourcePop(index int) {
	mrb.c.aotFrames = mrb.c.aotFrames[:index]
}

// walkSourceFrames merges compiled bodies and bytecode frames in Ruby call
// order, from VM frame start down. Several direct compiled calls can share
// one VM frame index.
func (mrb *MrbState) walkSourceFrames(start int, yield func(rubySourceFrame) bool) {
	for _, it := range mrb.sourceItems() {
		if int(it.ci) > start {
			continue
		}
		f := it.src
		if it.vm {
			var ok bool
			if f, ok = mrb.vmSourceFrame(int(it.ci)); !ok {
				continue
			}
		}
		if !yield(f) {
			return
		}
	}
}
