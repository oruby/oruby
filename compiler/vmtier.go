package compiler

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/oruby/oruby"
)

// Go-compiled methods keep locals in Go variables. Constructs such as eval
// and binding need a VM frame so Ruby can access those locals. Method bodies
// can fall back independently unless a construct changes how sibling code
// executes, as refinements and ruby2_keywords can.

// vmSendNames need Ruby frame information for locals, scope, or refinements.
var vmSendNames = map[string]bool{
	"eval":                    true,
	"binding":                 true,
	"local_variables":         true,
	"local_variable_get":      true,
	"local_variable_set":      true,
	"local_variable_defined?": true,
}

// vmEvalNames evaluate a string in the scope of the caller when given one
// (a block, which a compiled call passes as a block, is compiled as usual).
var vmEvalNames = map[string]bool{
	"instance_eval": true,
	"class_eval":    true,
	"module_eval":   true,
}

func isSendOp(op Opcode) bool {
	info, ok := opInfos[op]
	return ok && (strings.HasPrefix(info.Name, "SEND") || strings.HasPrefix(info.Name, "SSEND"))
}

// sendsLiteralEval recognizes reflective sends whose bytecode names eval as
// a symbol or String. These calls require the same live frame as direct eval.
func sendsLiteralEval(u *IRepUnit) bool {
	for i, ins := range u.Instructions {
		if !isSendOp(ins.Op) || ins.C&0xf == 0 || int(ins.B) >= len(u.Syms) {
			continue
		}
		switch u.Syms[ins.B] {
		case "send", "__send__", "public_send":
		default:
			continue
		}
		for j := i - 1; j >= 0; j-- {
			arg := u.Instructions[j]
			if arg.IsJump() || isSendOp(arg.Op) {
				break
			}
			if arg.A != ins.A+1 {
				continue
			}
			if arg.Op == OpLOADSYM && int(arg.B) < len(u.Syms) && u.Syms[arg.B] == "eval" {
				return true
			}
			if arg.Op == OpSTRING && int(arg.B) < len(u.Pool) && u.Pool[arg.B] == "eval" {
				return true
			}
			break
		}
	}
	return false
}

// unitDirectVMReason checks only u.Instructions (not children) for VM-tier constructs.
func unitDirectVMReason(u *IRepUnit) (need bool, wholeModule bool, reason string) {
	if u.reflectiveEval {
		reason = "reflective eval"
	}
	for _, ins := range u.Instructions {
		switch {
		case isSendOp(ins.Op):
			name := ""
			if int(ins.B) < len(u.Syms) {
				name = u.Syms[ins.B]
			}
			if name == "using" || (name == "refine" && u.pureRuntime) || (name == "ruby2_keywords" && !u.pureRuntime) {
				// on cgo, ruby2_keywords sets a flag on the target method's
				// irep, which is only available in the VM tier.
				return true, true, name
			}
			if reason == "" && vmSendNames[name] {
				reason = name
			}
			// Calls with a block alone can run in compiled code. A
			// positional argument may be a string evaluated in the caller.
			if reason == "" && vmEvalNames[name] && ins.C > 0 {
				reason = name + " with a string"
			}
		case ins.Op == OpGETCONST:
			if reason == "" && int(ins.B) < len(u.Syms) && u.Syms[ins.B] == "TOPLEVEL_BINDING" {
				reason = "TOPLEVEL_BINDING"
			}
		}
	}
	return reason != "", false, reason
}

// subtreeNeedsVM checks u and all its descendants.
func subtreeNeedsVM(u *IRepUnit) (need bool, wholeModule bool, reason string) {
	need, wholeModule, reason = unitDirectVMReason(u)
	if wholeModule {
		return need, wholeModule, reason
	}
	for _, ch := range u.Children {
		n, whole, why := subtreeNeedsVM(ch)
		if whole {
			return n, whole, why
		}
		if n && !need {
			need, reason = n, why
		}
	}
	return need, false, reason
}

// unitNeedsVM reports whether the whole module must stay in the VM tier.
// If only individual def methods need the VM (and have VMBytecode), the module
// compiles to Go and those methods are registered via AotDefineVMMethod.
func unitNeedsVM(u *IRepUnit) (bool, string) {
	var check func(cur *IRepUnit) (bool, string)
	check = func(cur *IRepUnit) (bool, string) {
		if n, _, why := unitDirectVMReason(cur); n {
			return true, why
		}
		methodChild := make(map[int]bool)
		for idx, ins := range cur.Instructions {
			switch ins.Op {
			case OpTDEF, OpSDEF:
				methodChild[int(ins.C)] = true
			case OpMETHOD:
				if idx+1 < len(cur.Instructions) && cur.Instructions[idx+1].Op == OpDEF && cur.Instructions[idx+1].A+1 == ins.A {
					methodChild[int(ins.B)] = true
				}
			}
		}
		for i, ch := range cur.Children {
			if methodChild[i] {
				if n, wholeModule, why := subtreeNeedsVM(ch); n {
					if wholeModule || len(ch.VMBytecode) == 0 {
						return true, why
					}
				}
				continue
			}
			if n, why := check(ch); n {
				return true, why
			}
		}
		return false, ""
	}
	return check(u)
}

// markVM puts mod in the VM tier when it needs it, keeping its bytecode.
// payload is the file's bytecode when it came as such, nil when irep must be
// dumped.
func (r *DependencyResolver) markVM(mod *ModuleUnit, irep oruby.MrbIrep, payload []byte) error {
	need, why := unitNeedsVM(mod.Root)
	if !need {
		return nil
	}
	if payload == nil {
		var buf bytes.Buffer
		if _, err := r.mrb.DumpIrep(irep, oruby.DumpDebugInfo, &buf); err != nil {
			return fmt.Errorf("dumping bytecode of %s: %w", mod.RelPath, err)
		}
		payload = buf.Bytes()
	}
	mod.VM = true
	mod.VMReason = why
	mod.Bytecode = payload
	return nil
}

// emitVMStub writes the entry function of a VM tier module: it has the
// signature of a compiled module's and runs the module's bytecode.
func (g *CodeGen) emitVMStub(b *bytes.Buffer, mod *ModuleUnit) {
	fn := g.info[mod.Root].fn
	file := mod.FilePath
	if file == "" {
		file = mod.RelPath
	}
	fmt.Fprintf(b, "// %s runs %s as bytecode: it uses %s, which needs its own frame\n", fn, mod.RelPath, mod.VMReason)
	fmt.Fprintf(b, "func %s(mrb *oruby.MrbState, self oruby.Value, args []oruby.Value, blk oruby.Value, cx *oruby.AotCtx, up *oruby.AotEnv) (oruby.Value, error) {\n", fn)
	// base64: the text of a grouped package is searched for its sym_N names, which bytecode could hold
	fmt.Fprintf(b, "\treturn mrb.AotRunVM(%q, %q)\n}\n\n", base64.StdEncoding.EncodeToString(mod.Bytecode), file)
}

// compiledModules are the modules compiled to Go: the whole-program analysis
// of top-level definitions is of these alone.
func compiledModules(modules []*ModuleUnit) []*ModuleUnit {
	out := make([]*ModuleUnit, 0, len(modules))
	for _, m := range modules {
		if !m.VM {
			out = append(out, m)
		}
	}
	return out
}
