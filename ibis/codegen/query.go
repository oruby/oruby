package codegen

import (
	"encoding/base64"
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// queryPlan represents the read-only ActiveRecord idioms that can be lowered
// without evaluating arbitrary Ruby. Identifiers are resolved against the
// captured schema; request values are bound as SQL parameters.
type queryPlan struct {
	Model         *snapshot.Model
	Assign        string
	Associations  []associationPlan
	OrderColumn   string
	Filters       []queryFilter
	Limit, Offset *int64
	Fresh         bool
	Descending    bool
	Param         string
	Columns       []snapshot.Column
}

type associationPlan struct {
	*snapshot.Association
	CountOnly bool
	Columns   []snapshot.Column
}

func (p *queryPlan) association(a *snapshot.Association) *associationPlan {
	for i := range p.Associations {
		if p.Associations[i].Name == a.Name {
			return &p.Associations[i]
		}
	}
	p.Associations = append(p.Associations, associationPlan{Association: a})
	return &p.Associations[len(p.Associations)-1]
}

type queryFilter struct {
	Column string
	Value  any
}

func (p *queryPlan) readsDB() bool { return p.Model != nil && !p.Fresh }

func modelByName(snap *snapshot.Snapshot, name string) *snapshot.Model {
	for i := range snap.Models {
		if snap.Models[i].Name == name {
			return &snap.Models[i]
		}
	}
	return nil
}

func columnByName(model *snapshot.Model, name string) *snapshot.Column {
	for i := range model.Columns {
		if model.Columns[i].Name == name {
			return &model.Columns[i]
		}
	}
	return nil
}

func associationByName(model *snapshot.Model, name string) *snapshot.Association {
	for i := range model.Associations {
		if model.Associations[i].Name == name {
			return &model.Associations[i]
		}
	}
	return nil
}

type decodedMethod struct {
	vm   *pure.MrbState
	irep *pure.Irep
	ops  []pure.Insn
}

func readMethod(vm *pure.MrbState, method snapshot.Method) *decodedMethod {
	if method.Closure || method.RITE == "" {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(method.RITE)
	if err != nil {
		return nil
	}
	binary, err := pure.ReadIrep(vm, data)
	if err != nil || binary.Irep == nil || len(binary.Irep.Reps) != 0 || len(binary.Irep.Catch) != 0 {
		return nil
	}
	d := &decodedMethod{vm: vm, irep: binary.Irep}
	for pc := 0; pc < len(d.irep.Iseq); {
		op := pure.Decode(d.irep.Iseq, pc)
		if op.Invalid {
			return nil
		}
		// ORuby annotates chilled string literals with an OP_DEBUG tag
		// (pure/code.go). A literal bound to SQL is never mutated.
		if op.Op == pure.OpDEBUG && op.B == 0xce && op.C == 0 && len(d.ops) != 0 &&
			d.ops[len(d.ops)-1].Op == pure.OpSTRING && d.ops[len(d.ops)-1].A == op.A {
			pc = op.Next
			continue
		}
		d.ops = append(d.ops, op)
		pc = op.Next
	}
	if len(d.ops) < 2 || d.ops[0].Op != pure.OpENTER || d.ops[0].A != 0 {
		return nil
	}
	return d
}

func (d *decodedMethod) symbol(index uint16) string {
	if int(index) >= len(d.irep.Syms) {
		return ""
	}
	return d.vm.Name(d.irep.Syms[index])
}

func (d *decodedMethod) call(op pure.Insn, reg uint32, method string, argSpec uint16) bool {
	return (op.Op == pure.OpSEND || (argSpec == 0 && op.Op == pure.OpSEND0)) && op.A == reg && d.symbol(op.B) == method && op.C == argSpec
}

// lowerQuery recognizes straight-line relation construction and primary-key
// lookup from the captured bytecode, regardless of model/controller names.
func lowerQuery(vm *pure.MrbState, snap *snapshot.Snapshot, method snapshot.Method) *queryPlan {
	d := readMethod(vm, method)
	if d == nil || len(d.ops) < 5 || d.ops[1].Op != pure.OpGETCONST {
		return nil
	}
	reg := d.ops[1].A
	model := modelByName(snap, d.symbol(d.ops[1].B))
	if model == nil || !model.NativeRead {
		return nil
	}
	assign, ret := d.ops[len(d.ops)-2], d.ops[len(d.ops)-1]
	if assign.Op != pure.OpSETIV || assign.A != reg || ret.Op != pure.OpRETURN || ret.A != reg {
		return nil
	}
	plan := &queryPlan{Model: model, Assign: d.symbol(assign.B)}
	if !strings.HasPrefix(plan.Assign, "@") || len(plan.Assign) < 2 {
		return nil
	}
	ops := d.ops[2 : len(d.ops)-2]
	if len(ops) == 1 && d.call(ops[0], reg, "new", 0) && model.NativeNew {
		plan.Fresh = true
		return plan
	}
	// Model.find(params.expect(:id))
	if len(ops) == 4 && ops[0].Op == pure.OpSSEND && ops[0].A == reg+1 && ops[0].C == 0 && d.symbol(ops[0].B) == "params" &&
		ops[1].Op == pure.OpLOADSYM && ops[1].A == reg+2 && d.call(ops[2], reg+1, "expect", 1) && d.call(ops[3], reg, "find", 1) {
		pk := columnByName(model, model.PrimaryKey)
		if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" {
			return nil
		}
		plan.Param = d.symbol(ops[1].B)
		if plan.Param == "" {
			return nil
		}
		return plan
	}
	// Recognize a chain of independent, side-effect-free relation operations.
	// Order is required for lists so the application defines row ordering.
	for len(ops) > 0 {
		switch {

		case len(ops) >= 3 && ops[0].Op == pure.OpLOADSYM && ops[0].A == reg+1 && ops[1].Op == pure.OpLOADSYM && ops[1].A == reg+2 && d.call(ops[2], reg, "order", 16):
			if plan.OrderColumn != "" {
				return nil
			}
			plan.OrderColumn = d.symbol(ops[0].B)
			order := d.symbol(ops[1].B)
			if columnByName(model, plan.OrderColumn) == nil || (order != "asc" && order != "desc") {
				return nil
			}
			plan.Descending = order == "desc"
			ops = ops[3:]
		case len(ops) >= 3 && ops[0].Op == pure.OpLOADSYM && ops[0].A == reg+1 && ops[1].A == reg+2 && d.call(ops[2], reg, "where", 16):
			if !containsString(model.NativeRelationMethods, "where") {
				return nil
			}
			col := columnByName(model, d.symbol(ops[0].B))
			if col == nil {
				return nil
			}
			value, ok := d.filterValue(*col, ops[1])
			if !ok {
				return nil
			}
			plan.Filters = append(plan.Filters, queryFilter{Column: col.Name, Value: value})
			ops = ops[3:]
		case len(ops) >= 2 && ops[0].A == reg+1 && (d.call(ops[1], reg, "limit", 1) || d.call(ops[1], reg, "offset", 1)):
			name := d.symbol(ops[1].B)
			if !containsString(model.NativeRelationMethods, name) {
				return nil
			}
			value, ok := d.integer(ops[0])
			if !ok || value < 0 {
				return nil
			}
			if name == "limit" {
				if plan.Limit != nil {
					return nil
				}
				plan.Limit = &value
			} else {
				if plan.Offset != nil {
					return nil
				}
				plan.Offset = &value
			}
			ops = ops[2:]
		default:
			// includes(:first, :second, ...) uses consecutive symbol arguments.
			n := 0
			for n < len(ops) && n < 14 && ops[n].Op == pure.OpLOADSYM && ops[n].A == reg+uint32(n)+1 {
				n++
			}
			if n == 0 || n >= len(ops) || !d.call(ops[n], reg, "includes", uint16(n)) {
				return nil
			}
			for _, op := range ops[:n] {
				assoc := associationByName(model, d.symbol(op.B))
				if assoc == nil || assoc.Macro != "has_many" || assoc.Polymorphic || assoc.Scoped {
					return nil
				}
				target := modelByName(snap, assoc.ClassName)
				if target == nil || !target.NativeRead || target.Adapter != model.Adapter || columnByName(target, assoc.ForeignKey) == nil {
					return nil
				}
				plan.association(assoc)
			}
			ops = ops[n+1:]
		}
	}
	if plan.OrderColumn == "" || (plan.Offset != nil && plan.Limit == nil) {
		return nil
	}

	return plan
}

func (d *decodedMethod) integer(op pure.Insn) (int64, bool) {
	switch op.Op {
	case pure.OpLOADI8:
		return int64(op.B), true
	case pure.OpLOADINEG:
		return -int64(op.B), true
	case pure.OpLOADI__1, pure.OpLOADI_0, pure.OpLOADI_1, pure.OpLOADI_2, pure.OpLOADI_3, pure.OpLOADI_4, pure.OpLOADI_5, pure.OpLOADI_6, pure.OpLOADI_7:
		return int64(op.Op) - int64(pure.OpLOADI_0), true
	case pure.OpLOADI16:
		return int64(int16(op.B)), true
	case pure.OpLOADI32:
		return int64(int32(uint32(op.B)<<16 | uint32(op.C))), true
	}
	return 0, false
}

func (d *decodedMethod) filterValue(col snapshot.Column, op pure.Insn) (any, bool) {
	if !nativeScalarColumns([]snapshot.Column{col}) {
		return nil, false
	}
	if op.Op == pure.OpLOADNIL {
		return nil, true
	}
	switch snapshot.GoType(col.Type, false) {
	case "int64":
		return d.integer(op)
	case "string":
		if op.Op == pure.OpSTRING && int(op.B) < len(d.irep.Pool) {
			pool := d.irep.Pool[op.B]
			if pool.Type == pure.PoolStr || pool.Type == pure.PoolSStr {
				return string(pool.Str), true
			}
		}
	}
	return nil, false
}

func emptyAction(vm *pure.MrbState, method snapshot.Method) bool {
	d := readMethod(vm, method)
	return d != nil && len(d.ops) == 2 && d.ops[1].Op == pure.OpRETNIL
}
