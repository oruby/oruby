// Frame-local special variables: $~ (the last match).
// Port of: src/vm.c / include/mruby.h svar handling (mrb_callinfo), as oruby's
// go-mrb.c svar_get/svar_set; MRI's svars in the method's local env.

package pure

// LazyValue is a value built only when it is read: a pending $~ that
// gem/regexp leaves after a match, so a match nobody looks at makes no
// MatchData.
type LazyValue interface {
	Materialize(mrb *MrbState) Value
}

// svarSlot is a frame's $~: a value, or a LazyValue not built yet.
type svarSlot struct {
	v    Value
	lazy LazyValue
}

// svarFrame is the frame whose $~ the running code sees: the nearest Ruby
// frame (a Go method sets and reads its caller's), and for a block the
// method frame it is written in (a block shares its method's $~, as MRI's
// svars live in the method's local env). A block whose method has returned
// uses its own frame. Code eval'd in a Binding sees the binding's frame's,
// and so does Kernel#eval's (its caller's).
func (mrb *MrbState) svarFrame() *CallInfo {
	return mrb.svarFrameFrom(mrb.c.ci)
}

// svarFrameFrom is svarFrame for the code running in frame i.
func (mrb *MrbState) svarFrameFrom(i int) *CallInfo {
	c := mrb.c
	for i > 0 && (c.cis[i].proc == nil || c.cis[i].proc.irep == nil) {
		i--
	}
	ci := c.cis[i]
	for p := ci.proc; p != nil && (!p.isScope() || p.flags&procBindingEval != 0) && p.env != nil; {
		if p.upper != nil && p.upper.flags&procBindingScope != 0 {
			p = p.upper // no frame of its own
			continue
		}
		j := i - 1
		for j >= 0 && c.cis[j].env != p.env {
			j--
		}
		if j < 0 {
			// a binding taken in a block that has returned: the frame the
			// block was written in, as MRI keeps $~ in the method's env
			if p.flags&procBindingEval != 0 && p.upper != nil && !p.upper.isScope() {
				p = p.upper
				continue
			}
			break
		}
		i, ci = j, c.cis[j]
		p = ci.proc
	}
	if ci.proc != nil && ci.proc.flags&procShareSvar != 0 && i > 0 {
		return mrb.svarFrameFrom(i - 1) // it has none of its own: the caller's
	}
	return ci
}

// LastMatch returns $~ of the running Ruby frame, building a pending match.
func (mrb *MrbState) LastMatch() Value {
	ci := mrb.svarFrame()
	if l := ci.svar.lazy; l != nil {
		ci.svar.lazy = nil
		ci.svar.v = l.Materialize(mrb)
	}
	return ci.svar.v
}

// SetLastMatch sets $~ of the running Ruby frame.
func (mrb *MrbState) SetLastMatch(v Value) {
	mrb.svarFrame().svar = svarSlot{v: v}
}

// SetLastMatchLazy sets $~ of the running Ruby frame to a value built when
// first read.
func (mrb *MrbState) SetLastMatchLazy(l LazyValue) {
	mrb.svarFrame().svar = svarSlot{lazy: l}
}
