package codegen

import (
	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type scopeArgument struct {
	Index  int
	Column snapshot.Column
}

// scopePlan proves the actual Rails scope lambda is a straight-line chain
// over its relation receiver. Its only variable values are positional
// arguments used in typed where predicates. The final SQL is still compiled
// by invoking the original named scope in the initialized Rails application.
func scopePlan(vm *pure.MrbState, snap *snapshot.Snapshot, model *snapshot.Model, method snapshot.Method, arity int) *queryPlan {
	if arity > 14 {
		return nil
	}
	d := readMethodArity(vm, method, arity)
	if d == nil || len(d.ops) < 3 {
		return nil
	}
	d.scopeBody, d.scopeArity, d.snap = true, arity, snap
	ret := d.ops[len(d.ops)-1]
	if ret.Op != pure.OpRETURN || ret.A <= uint32(arity) {
		return nil
	}
	reg := ret.A
	ops := d.ops[1 : len(d.ops)-1]
	// The first call is an implicit send to the relation (Rails instance_exec).
	// Subsequent calls must use the returned relation in the same register.
	firstCall := false
	for i, op := range ops {
		if op.Op == pure.OpSSEND || op.Op == pure.OpSSEND0 || op.Op == pure.OpSEND || op.Op == pure.OpSEND0 {
			if op.A != reg || (op.Op != pure.OpSSEND && op.Op != pure.OpSSEND0) {
				return nil
			}
			ops[i].Op = pure.OpSEND
			firstCall = true
			break
		}
	}
	if !firstCall {
		return nil
	}
	plan := &queryPlan{Model: model}
	for len(ops) != 0 {
		n := d.lowerRelationStep(plan, ops, reg)
		if n == 0 {
			return nil
		}
		ops = ops[n:]
	}
	return plan
}

// lowerScope resolves a call to a captured scope on the current model and
// verifies its arguments before recording an ordered relation operation.
func (d *decodedMethod) lowerScope(plan *queryPlan, ops []pure.Insn, reg uint32) int {
	if len(plan.Model.NativeScopes) == 0 {
		return 0
	}
	callPos := -1
	for i, op := range ops {
		if op.A == reg && (op.Op == pure.OpSEND || op.Op == pure.OpSEND0) {
			callPos = i
			break
		}
	}
	if callPos < 0 {
		return 0
	}
	call := ops[callPos]
	name, arity := d.symbol(call.B), int(call.C)
	if arity > 14 || !d.call(call, reg, name, uint16(arity)) {
		return 0
	}
	var body *queryPlan
	for _, method := range plan.Model.NativeScopes {
		if method.Name == name {
			body = scopePlan(d.vm, d.snap, plan.Model, method, arity)
			break
		}
	}
	if body == nil || (body.Limit != nil && (plan.Limit != nil || plan.LimitParam != "")) ||
		(body.Offset != nil && (plan.Offset != nil || plan.OffsetParam != "")) {
		return 0
	}
	// Determine the argument types from the actual scope body's usage.
	columns := make([]*snapshot.Column, arity)
	for _, filter := range body.Filters {
		if arg, ok := filter.Value.(scopeArgument); ok {
			col := arg.Column
			typ := snapshot.GoType(col.Type, false)
			if typ != "string" && typ != "int64" {
				return 0
			}
			if previous := columns[arg.Index]; previous != nil && snapshot.GoType(previous.Type, false) != typ {
				return 0
			}
			columns[arg.Index] = &col
		}
	}
	args := make([]any, arity)
	pos := 0
	for i, col := range columns {
		if col == nil || pos >= callPos {
			return 0
		}
		argReg := reg + uint32(i) + 1
		typ := snapshot.GoType(col.Type, false)
		if param, n := d.parameter(ops[pos:callPos], argReg); n != 0 {
			pos += n
			if pos < callPos && d.call(ops[pos], argReg, "to_i", 0) {
				if typ != "int64" {
					return 0
				}
				pos++
			}
			input := queryInput{Name: param, Type: typ}
			if typ == "string" {
				if n := d.downcaseSize(ops[pos:callPos], argReg); n != 0 {
					input.Lowercase = true
					pos += n
				}
			}
			args[i] = input
		} else if input, n := d.slugExpression(ops[pos:callPos], argReg); n != 0 {
			if typ != "string" {
				return 0
			}
			pos += n
			args[i] = input
		} else if key, n := d.sessionParameter(ops[pos:callPos], argReg); n != 0 {
			if typ != "int64" {
				return 0
			}
			pos += n
			args[i] = queryInput{Name: key, Type: typ, Session: true}
		} else if name, n := d.currentParameter(ops[pos:callPos], argReg); n != 0 {
			if typ != "int64" {
				return 0
			}
			pos += n
			args[i] = queryInput{Name: name, Type: typ, Current: true}
		} else {
			if ops[pos].A != argReg {
				return 0
			}
			value, ok := d.filterValue(*col, ops[pos])
			if !ok {
				return 0
			}
			args[i] = value
			pos++
		}
	}
	if pos != callPos {
		return 0
	}
	if !plan.mergeJoins(body.Joined) {
		return 0
	}
	plan.Complex = plan.Complex || body.Complex
	plan.Distinct = plan.Distinct || body.Distinct
	plan.JoinAssociations = append(plan.JoinAssociations, body.JoinAssociations...)
	for _, filter := range body.Filters {
		if arg, ok := filter.Value.(scopeArgument); ok {
			filter.Value = args[arg.Index]
		}
		plan.Filters = append(plan.Filters, filter)
	}
	plan.Orders = append(plan.Orders, body.Orders...)
	if body.Limit != nil {
		plan.Limit = body.Limit
	}
	if body.Offset != nil {
		plan.Offset = body.Offset
	}
	plan.UsesScopes = true
	plan.Steps = append(plan.Steps, relationStep{Name: "scope", Scope: name, Args: args})
	return callPos + 1
}
