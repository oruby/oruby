package codegen

import (
	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// sessionGuard recognizes a before_action that returns immediately when a
// session key is truthy.
// The success path must have no side effects beyond reading the session.
// The failure path is always executed in Rails.
func sessionGuard(vm *pure.MrbState, method snapshot.Method) string {
	d := readMethod(vm, method)
	if d == nil || len(d.ops) < 7 {
		return ""
	}
	reg := d.ops[1].A
	name, n := d.sessionParameter(d.ops[1:], reg)
	branch := d.ops[4]
	if n != 3 || branch.Op != pure.OpJMPNOT || branch.A != reg {
		return ""
	}
	failure := branch.Next + int(int16(branch.B))
	if d.ops[5].Op == pure.OpRETNIL && failure == d.ops[6].Addr {
		return name
	}
	if len(d.ops) >= 9 && failure == d.ops[7].Addr {
		nilValue, jump := d.ops[5], d.ops[6]
		if nilValue.Op == pure.OpLOADNIL && nilValue.A == reg && jump.Op == pure.OpJMP {
			target := jump.Next + int(int16(jump.A))
			for _, op := range d.ops[8:] {
				if op.Addr == target && op.Op == pure.OpRETURN && op.A == reg {
					return name
				}
			}
		}
	}
	return ""
}

// sessionParameter recognizes a read of an application key in the standard
// Rails session. Runtime dispatch validates its type and authenticated value.
func (d *decodedMethod) sessionParameter(ops []pure.Insn, reg uint32) (string, int) {
	if d.scopeBody || len(ops) < 3 {
		return "", 0
	}
	read, key, index := ops[0], ops[1], ops[2]
	if read.A != reg || (read.Op != pure.OpSSEND && read.Op != pure.OpSSEND0) || d.symbol(read.B) != "session" || read.C != 0 ||
		key.Op != pure.OpLOADSYM || key.A != reg+1 ||
		!(index.Op == pure.OpGETIDX && index.A == reg || d.call(index, reg, "[]", 1)) {
		return "", 0
	}
	name := d.symbol(key.B)
	if !queryParameterName(name) || name == "session_id" || name == "_csrf_token" || name == "flash" {
		return "", 0
	}
	return name, 3
}
