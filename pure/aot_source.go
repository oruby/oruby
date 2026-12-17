package pure

type rubySourceFrame struct {
	file  string
	line  int
	label string
}

type aotSourceFrame struct {
	rubySourceFrame
	ci int
}

// AotSourcePush records a compiled Ruby frame above the current VM frame.
// The stack lives in the execution context so suspended fibers retain it.
func (mrb *MrbState) AotSourcePush(file string, line int, label string) int {
	c := mrb.c
	n := len(c.aotFrames)
	c.aotFrames = append(c.aotFrames, aotSourceFrame{rubySourceFrame{file, line, label}, c.ci})
	return n
}

func (mrb *MrbState) AotSourceLine(index, line int) {
	mrb.c.aotFrames[index].line = line
}

func (mrb *MrbState) AotSourcePop(index int) {
	mrb.c.aotFrames = mrb.c.aotFrames[:index]
}

// walkSourceFrames merges compiled bodies and bytecode frames in Ruby call
// order. Several direct compiled calls can share one VM frame index.
func (mrb *MrbState) walkSourceFrames(start int, yield func(rubySourceFrame) bool) {
	c := mrb.c
	aot := len(c.aotFrames) - 1
	for aot >= 0 && c.aotFrames[aot].ci > start {
		aot--
	}
	for i := start; i >= 0; i-- {
		for aot >= 0 && c.aotFrames[aot].ci == i {
			if !yield(c.aotFrames[aot].rubySourceFrame) {
				return
			}
			aot--
		}
		ci := c.cis[i]
		if ci.proc == nil || ci.proc.irep == nil {
			continue
		}
		ir := ci.proc.irep
		pc := ci.pc - 1
		if cd := mrb.irepCode(ir); cd != nil {
			pc = cd.byteAddr(pc)
		}
		pc = max(pc, 0)
		frame := rubySourceFrame{file: ir.Filename(pc), line: ir.Line(pc)}
		if ci.mid != 0 {
			frame.label = mrb.Name(ci.mid)
		}
		if !yield(frame) {
			return
		}
	}
}
