package pure

import "fmt"

// weakKeyMap is ObjectSpace::WeakKeyMap: keys are the same if they are eql?,
// as in a Hash, and getkey gives back the key object that was stored. On pure
// the map keeps its keys alive until they are deleted.
type weakKeyMap struct{ h *RHash }

func (w *weakKeyMap) gcMark(mark func(Value)) { mark(w.h.Value()) }

func (mrb *MrbState) initWeakKeyMap(osMod *RClass) {
	cls := mrb.DefineClassUnder(osMod, "WeakKeyMap", mrb.objectClass)
	MrbSetInstanceTT(cls, MrbTTCData)
	get := func(self Value) *RHash {
		w, _ := mrb.DataGetInterface(self).(*weakKeyMap)
		if w == nil {
			w = &weakKeyMap{newHash(mrb)}
			mrb.DataSetInterface(self, w)
		}
		return w.h
	}
	cls.DefineMethodV("[]", func(mrb *MrbState, self Value) Value {
		v, _ := get(self).get(mrb, mrb.GetArgsFirst())
		return v
	}, ArgsReq(1))
	cls.DefineMethodV("[]=", func(mrb *MrbState, self Value) Value {
		k, v := mrb.GetArgs2()
		h := get(self)
		had := h.find(mrb, k) >= 0
		h.set(mrb, k, v)
		if i := h.find(mrb, k); i >= 0 && !had {
			h.ents[i].k = k // the object itself, not a Hash's copy of a String
		}
		return v
	}, ArgsReq(2))
	cls.DefineMethodV("key?", func(mrb *MrbState, self Value) Value {
		return BoolValue(get(self).find(mrb, mrb.GetArgsFirst()) >= 0)
	}, ArgsReq(1))
	cls.DefineMethodV("getkey", func(mrb *MrbState, self Value) Value {
		h := get(self)
		if i := h.find(mrb, mrb.GetArgsFirst()); i >= 0 {
			return h.ents[i].k
		}
		return nilValue
	}, ArgsReq(1))
	cls.DefineMethodV("delete", func(mrb *MrbState, self Value) Value {
		k := mrb.GetArgsFirst()
		if v, ok := get(self).delete(mrb, k); ok {
			return v
		}
		if blk := mrb.GetArgsBlock(); !blk.IsNil() {
			v, err := mrb.Yield(blk, k)
			if err != nil {
				return mrb.RaiseError(err)
			}
			return v
		}
		return nilValue
	}, ArgsReq(1)|ArgsBlock())
	cls.DefineMethodV("clear", func(mrb *MrbState, self Value) Value {
		mrb.DataSetInterface(self, &weakKeyMap{newHash(mrb)})
		return self
	}, ArgsNone())
	cls.DefineMethodV("inspect", func(mrb *MrbState, self Value) Value {
		return mrb.StrNew(fmt.Sprintf("#<ObjectSpace::WeakKeyMap:0x%016x size=%d>", mrb.ObjID(self), get(self).nlive))
	}, ArgsNone())
}
