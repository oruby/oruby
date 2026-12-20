package codegen

import (
	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// conditionalResume recognizes the cookie success branch of a controller
// that also supports token authentication. The token method can be arbitrary:
// its calls are unreachable on this guarded native path.
func conditionalResume(vm *pure.MrbState, controller *snapshot.Controller, d *decodedMethod) (context, attribute, finder, cache string) {
	if d == nil || !controller.NativeBrowserRequest || len(d.ops) != 18 {
		return "", "", "", ""
	}
	o := d.ops
	r := o[1].A
	arg := r + 1
	cache, ok := browserRequestPredicate(vm, controller, d.symbol(o[2].B))
	if o[1].Op != pure.OpGETCONST || !d.selfCall(o[2], arg) ||
		!ok ||
		o[3].Op != pure.OpJMPNOT || o[3].A != arg || branchTarget(o[3]) != o[9].Addr ||
		d.authorizationHeader(o[4:9], arg) != 5 ||
		o[9].Op != pure.OpJMPNOT || o[9].A != arg || branchTarget(o[9]) != o[12].Addr ||
		!d.selfCall(o[10], arg) || o[11].Op != pure.OpJMP || o[11].Next+int(int16(o[11].A)) != o[15].Addr ||
		!d.selfCall(o[12], arg) || o[13].Op != pure.OpJMPIF || o[13].A != arg || branchTarget(o[13]) != o[15].Addr ||
		!d.selfCall(o[14], arg) {
		return "", "", "", ""
	}
	contextName := d.symbol(o[1].B)
	setter := d.symbol(o[15].B)
	if len(setter) < 2 || setter[len(setter)-1] != '=' || !d.call(o[15], r, setter, 1) ||
		!d.selfCall(o[16], r) || o[17].Op != pure.OpRETURN || o[17].A != r {
		return "", "", "", ""
	}
	attribute = setter[:len(setter)-1]
	if !queryParameterName(attribute) || !authenticatedPresence(controllerMethod(vm, controller, d.symbol(o[16].B)), contextName, attribute) {
		return "", "", "", ""
	}
	return contextName, attribute, d.symbol(o[12].B), cache
}

// A persisted record already proved present is truthy for Rails' standard
// present? method. The second branch of an OR is unreachable.
func authenticatedPresence(d *decodedMethod, context, attribute string) bool {
	if d == nil || len(d.ops) < 5 {
		return false
	}
	o := d.ops
	r := o[1].A
	if o[1].Op != pure.OpGETCONST || d.symbol(o[1].B) != context ||
		!d.call(o[2], r, attribute, 0) || !d.call(o[3], r, "present?", 0) {
		return false
	}
	if o[4].Op == pure.OpRETURN {
		return len(o) == 5 && o[4].A == r
	}
	last := o[len(o)-1]
	return o[4].Op == pure.OpJMPIF && o[4].A == r && last.Op == pure.OpRETURN &&
		last.A == r && branchTarget(o[4]) == last.Addr
}

func (d *decodedMethod) stringLiteral(op pure.Insn, reg uint32, value string) bool {
	if op.Op != pure.OpSTRING || op.A != reg || int(op.B) >= len(d.irep.Pool) {
		return false
	}
	pool := d.irep.Pool[op.B]
	return (pool.Type == pure.PoolStr || pool.Type == pure.PoolSStr) && string(pool.Str) == value
}

func (d *decodedMethod) authorizationHeader(ops []pure.Insn, reg uint32) int {
	if len(ops) >= 5 && d.selfCall(ops[0], reg) && d.symbol(ops[0].B) == "request" &&
		d.call(ops[1], reg, "headers", 0) && d.stringLiteral(ops[2], reg+1, "Authorization") &&
		(ops[3].Op == pure.OpGETIDX && ops[3].A == reg || d.call(ops[3], reg, "[]", 1)) &&
		d.call(ops[4], reg, "present?", 0) {
		return 5
	}
	return 0
}

// browserRequestPredicate proves an API indicator false for ordinary HTML
// requests admitted by BrowserAuthenticationRequest. Only OR chains of
// standard request inspections and optional controller-local memoization
// are allowed.
func browserRequestPredicate(vm *pure.MrbState, controller *snapshot.Controller, name string) (cache string, ok bool) {
	if !controller.NativeBrowserRequest {
		return "", false
	}
	d := controllerMethod(vm, controller, name)
	if d == nil || len(d.ops) < 5 {
		return "", false
	}
	o := d.ops
	r := o[1].A
	start, end := 1, len(o)-1
	if o[end].Op != pure.OpRETURN || o[end].A != r {
		return "", false
	}
	if o[1].Op == pure.OpGETIV {
		if len(o) < 10 || !d.call(o[2], r, "nil?", 0) || o[3].Op != pure.OpJMPIF ||
			o[3].A != r || branchTarget(o[3]) != o[6].Addr ||
			o[4].Op != pure.OpGETIV || o[4].A != r || o[4].B != o[1].B ||
			o[5].Op != pure.OpRETURN || o[5].A != r ||
			o[end-1].Op != pure.OpSETIV || o[end-1].A != r || o[end-1].B != o[1].B {
			return "", false
		}
		cache = d.symbol(o[1].B)
		start, end = 6, end-1
	}
	previousJump := -1
	for pos := start; pos < end; {
		n := d.browserPredicateTerm(o[pos:end], r)
		if n == 0 {
			return "", false
		}
		pos += n
		if previousJump >= 0 && branchTarget(o[previousJump]) != o[pos].Addr && branchTarget(o[previousJump]) != o[end].Addr {
			return "", false
		}
		if pos == end {
			return cache, true
		}
		if o[pos].Op != pure.OpJMPIF || o[pos].A != r {
			return "", false
		}
		previousJump = pos
		pos++
	}
	return "", false
}

func (d *decodedMethod) browserPredicateTerm(ops []pure.Insn, r uint32) int {
	if n := d.authorizationHeader(ops, r); n != 0 {
		return n
	}
	if len(ops) < 3 || !d.selfCall(ops[0], r) || d.symbol(ops[0].B) != "request" {
		return 0
	}
	if d.call(ops[1], r, "format", 0) && (d.call(ops[2], r, "json?", 0) || d.call(ops[2], r, "jsonapi?", 0)) {
		return 3
	}
	if d.call(ops[1], r, "authorization", 0) && d.call(ops[2], r, "present?", 0) {
		return 3
	}
	if len(ops) >= 4 && d.call(ops[1], r, "content_type", 0) &&
		(d.stringLiteral(ops[2], r+1, "application/json") || d.stringLiteral(ops[2], r+1, "application/vnd.api+json")) &&
		ops[3].Op == pure.OpEQ && ops[3].A == r {
		return 4
	}
	return 0
}
