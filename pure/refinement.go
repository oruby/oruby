package pure

import "slices"

// A refinement module carries methods for a target class or module. The
// active refinements are a snapshot of the lexical scope where a Proc was
// created, with the most recently activated modules searched first.
func (mrb *MrbState) initRefinements() {
	klass := mrb.DefineClass("Refinement", mrb.moduleClass)
	mrb.DefineMethodRaw(mrb.moduleClass, mrb.Intern("refine"), Method{Func: func(mrb *MrbState, self Value) Value {
		target := mrb.GetArgsFirst().Class()
		if target == nil {
			return mrb.Raise(mrb.typeError, "wrong argument type (expected Class or Module)")
		}
		block := mrb.GetArgsBlock()
		if block.IsNil() {
			return mrb.Raise(mrb.argumentError, "no block given")
		}
		owner := self.class()
		refinement := owner.refinements[target]
		if refinement == nil {
			refinement = mrb.allocClass(MrbTTModule, klass, nil)
			refinement.refinedTarget = target
			if owner.refinements == nil {
				owner.refinements = make(map[*RClass]*RClass)
			}
			owner.refinements[target] = refinement
		}
		if _, err := mrb.CallProcUnder(block.proc(), refinement.Value(), refinement, nil); err != nil {
			return mrb.RaiseError(err)
		}
		return refinement.Value()
	}, Aspec: ArgsReq(1) | ArgsBlock(), Vis: VisPrivate})

	using := Method{Func: func(mrb *MrbState, self Value) Value {
		mod := mrb.GetArgsFirst()
		if mod.Type() != MrbTTModule {
			return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Module)", mrb.typeNameForError(mod))
		}
		index := mrb.c.ci
		if !mrb.frameless() {
			index--
		}
		if index < 0 || mrb.c.cis[index].mid != 0 {
			return mrb.Raise(mrb.runtimeError, "using is not permitted in methods")
		}
		caller := mrb.c.cis[index]
		// the refinements of a copy Proc#refined made are fixed then, and so
		// are those of the blocks in it
		for p := caller.proc; p != nil; p = p.upper {
			if p.refined {
				name := "Module#using"
				if self.Type() != MrbTTModule && self.Type() != MrbTTClass {
					name = "main.using"
				}
				return mrb.Raisef(mrb.runtimeError, "%s is not permitted in a proc with refinements", name)
			}
			if p.isScope() {
				break
			}
		}
		var activated []*RClass
		for ancestor := mod.class(); ancestor != nil; ancestor = ancestor.super {
			for _, refinement := range realOwner(ancestor).refinements {
				if !slices.Contains(caller.refinementScope(), refinement) {
					activated = append(activated, refinement)
				}
			}
		}
		if len(activated) != 0 {
			caller.using = append(activated, caller.refinementScope()...)
			mrb.hasRefinements = true
			mrb.bopOrRefined = true
		}
		return self
	}, Aspec: ArgsReq(1), Vis: VisPrivate}
	// a copy of the block with the modules' refinements active in it
	mrb.DefineMethodV(mrb.procClass, "refined", func(mrb *MrbState, self Value) Value {
		mods := mrb.GetArgs()
		if len(mods) == 0 {
			return self
		}
		for _, mod := range mods {
			if mod.Type() != MrbTTModule {
				return mrb.Raisef(mrb.typeError, "wrong argument type %s (expected Module)", mrb.typeNameForError(mod))
			}
		}
		if p := self.proc(); p.irep == nil || p.symMid != 0 {
			return mrb.Raise(mrb.argumentError, "can't apply refinements to a Proc without a Ruby block")
		}
		copied, err := mrb.Funcall(self, "dup")
		if err != nil {
			return mrb.RaiseError(err)
		}
		p := copied.proc()
		scope := p.refinements
		for _, mod := range mods {
			var activated []*RClass
			for ancestor := mod.class(); ancestor != nil; ancestor = ancestor.super {
				for _, refinement := range realOwner(ancestor).refinements {
					if !slices.Contains(scope, refinement) {
						activated = append(activated, refinement)
					}
				}
			}
			scope = append(activated, scope...)
		}
		if len(scope) != len(p.refinements) {
			p.refinements = scope
		}
		p.refined = true
		if len(scope) != 0 {
			mrb.hasRefinements = true
			mrb.bopOrRefined = true
		}
		return copied
	}, ArgsAny())
	mrb.DefineMethodRaw(mrb.kernelModule, mrb.Intern("using"), using)
	mrb.DefineMethodRaw(mrb.moduleClass, mrb.Intern("using"), using)
	klass.DefineMethodV("target", func(_ *MrbState, self Value) Value {
		if target := self.class().refinedTarget; target != nil {
			return target.Value()
		}
		return nilValue
	}, ArgsNone())
}

func (ci *CallInfo) refinementScope() []*RClass {
	if ci.using != nil {
		return ci.using
	}
	if ci.proc != nil {
		return ci.proc.refinements
	}
	return nil
}

func lookupRefinedMethod(scope []*RClass, start *RClass, name MrbSym, skip *RClass) (Method, *RClass) {
	for cls := start; cls != nil; cls = cls.super {
		target := realOwner(cls)
		for _, refinement := range scope {
			if refinement == skip || refinement.refinedTarget != target {
				continue
			}
			if found := lookupMethod(refinement, name); found.m.Defined() {
				return found.m, refinement
			}
		}
		if cls.mt != nil {
			if method, ok := cls.mt.get(name); ok {
				if method.isUndef() {
					break
				}
				return method, cls
			}
		}
	}
	return Method{}, nil
}
