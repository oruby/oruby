package codegen

import (
	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

// joinModels validates every model in Rails' captured reflection chain.
// The Rails visitor supplies the actual join clauses and aliases.
func joinModels(snap *snapshot.Snapshot, model *snapshot.Model, assoc *snapshot.Association) map[string]*snapshot.Model {
	if snap == nil || assoc == nil || !assoc.NativeJoin || len(assoc.JoinModels) == 0 {
		return nil
	}
	joined := map[string]*snapshot.Model{}
	for _, name := range assoc.JoinModels {
		target := modelByName(snap, name)
		if target == nil || !target.NativeRead || target.Adapter != model.Adapter || target.TableName == model.TableName || joined[target.TableName] != nil {
			return nil
		}
		joined[target.TableName] = target
	}
	target := modelByName(snap, assoc.ClassName)
	if target == nil || joined[target.TableName] != target || assoc.Name == model.TableName {
		return nil
	}
	if previous := joined[assoc.Name]; previous != nil && previous != target {
		return nil
	}
	joined[assoc.Name] = target
	return joined
}

func (p *queryPlan) mergeJoins(joined map[string]*snapshot.Model) bool {
	for name := range joined {
		if p.Joined[name] != nil {
			return false
		}
	}
	if len(joined) != 0 && p.Joined == nil {
		p.Joined = map[string]*snapshot.Model{}
	}
	for name, model := range joined {
		p.Joined[name] = model
	}
	return true
}

// relationRoot recognizes a model or a collection on a verified populated
// request context. Rails compiles the latter's actual association scope
// from an in-memory owner with the bound primary key.
func (d *decodedMethod) relationRoot(ops []pure.Insn, reg uint32) (*queryPlan, int) {
	if d.snap == nil || len(ops) == 0 || ops[0].Op != pure.OpGETCONST || ops[0].A != reg {
		return nil, 0
	}
	name := d.symbol(ops[0].B)
	if model := modelByName(d.snap, name); model != nil {
		if model.NativeRead {
			return &queryPlan{Model: model}, 1
		}
		if plan := d.defaultScopePlan(model); plan != nil {
			return plan, 1
		}
		return nil, 0
	}
	if d.auth == nil || len(ops) < 3 || !d.call(ops[1], reg, d.symbol(ops[1].B), 0) ||
		!d.call(ops[2], reg, d.symbol(ops[2].B), 0) {
		return nil, 0
	}
	context := name + "." + d.symbol(ops[1].B)
	binding, ok := d.auth.bindings(d.snap)[context]
	if !ok || binding.model == nil || !binding.model.NativeRead || binding.model.PrimaryKey != "id" {
		return nil, 0
	}
	owner := binding.model
	pk := columnByName(owner, owner.PrimaryKey)
	if pk == nil || snapshot.GoType(pk.Type, pk.Nullable) != "int64" || !nativeScalarColumns([]snapshot.Column{*pk}) {
		return nil, 0
	}
	assoc := associationByName(owner, d.symbol(ops[2].B))
	if assoc == nil || !assoc.NativeSource || assoc.Macro != "has_many" {
		return nil, 0
	}
	joined := joinModels(d.snap, owner, assoc)
	if joined == nil {
		return nil, 0
	}
	target := modelByName(d.snap, assoc.ClassName)
	// An association's intermediary tables are already joined by Rails.
	// The target itself is the base model of this relation.
	for name, model := range joined {
		if model == target {
			delete(joined, name)
		}
	}
	source := &relationSource{Owner: owner, Association: assoc.Name, ID: queryInput{Name: context + ".id", Type: "int64", Current: true}}
	return &queryPlan{Model: target, Source: source, Complex: true, Joined: joined}, 3
}

// defaultScopePlan proves each actual block independently. Rails applies
// those blocks itself during relation capture; the Go plan retains their
// ordering metadata for fusion without replaying the predicates twice.
func (d *decodedMethod) defaultScopePlan(model *snapshot.Model) *queryPlan {
	if !model.NativeScopedRead || len(model.DefaultScopes) == 0 {
		return nil
	}
	plan := &queryPlan{Model: model, Complex: true, DefaultScoped: true}
	for _, method := range model.DefaultScopes {
		body := scopePlan(d.vm, d.snap, model, method, 0)
		if body == nil || len(body.inputs()) != 0 {
			return nil
		}
		for _, step := range body.Steps {
			switch step.Name {
			case "where", "where_not", "order":
			default:
				return nil
			}
		}
		plan.Orders = append(plan.Orders, body.Orders...)
	}
	return plan
}

func (d *decodedMethod) lowerRelationStep(plan *queryPlan, ops []pure.Insn, reg uint32) int {
	if len(ops) >= 3 && containsString(plan.Model.NativeRelationMethods, "unscope") &&
		ops[0].Op == pure.OpLOADSYM && ops[0].A == reg+1 && d.symbol(ops[0].B) == "where" &&
		ops[1].Op == pure.OpLOADSYM && ops[1].A == reg+2 && d.call(ops[2], reg, "unscope", 16) {
		column := d.symbol(ops[1].B)
		if columnByName(plan.Model, column) != nil {
			plan.Complex = true
			plan.Steps = append(plan.Steps, relationStep{Name: "unscope_where", Value: column})
			return 3
		}
	}
	if len(ops) != 0 && containsString(plan.Model.NativeRelationMethods, "all") && d.call(ops[0], reg, "all", 0) {
		return 1
	}
	if n := d.lowerJoin(plan, ops, reg); n != 0 {
		return n
	}
	if len(ops) != 0 && containsString(plan.Model.NativeRelationMethods, "distinct") && d.call(ops[0], reg, "distinct", 0) {
		plan.Distinct = true
		plan.Complex = true
		plan.Steps = append(plan.Steps, relationStep{Name: "distinct"})
		return 1
	}
	if n := d.lowerWhere(plan, ops, reg); n != 0 {
		return n
	}
	if n := d.lowerOrder(plan, ops, reg); n != 0 {
		if d.scopeBody && !containsString(plan.Model.NativeRelationMethods, "order") {
			return 0
		}
		return n
	}
	if n := d.lowerPage(plan, ops, reg); n != 0 {
		return n
	}
	if !d.scopeBody {
		return d.lowerScope(plan, ops, reg)
	}
	return 0
}

func (d *decodedMethod) lowerJoin(plan *queryPlan, ops []pure.Insn, reg uint32) int {
	names := []string{}
	for n := 0; n+1 < len(ops) && n < 14 && ops[n].Op == pure.OpLOADSYM && ops[n].A == reg+uint32(n)+1; n++ {
		names = append(names, d.symbol(ops[n].B))
		for _, method := range []string{"joins", "left_joins", "left_outer_joins"} {
			if !containsString(plan.Model.NativeRelationMethods, method) || !d.call(ops[n+1], reg, method, uint16(n+1)) {
				continue
			}
			joined := &queryPlan{}
			for _, name := range names {
				models := joinModels(d.snap, plan.Model, associationByName(plan.Model, name))
				if models == nil || !joined.mergeJoins(models) {
					return 0
				}
			}
			if !plan.mergeJoins(joined.Joined) {
				return 0
			}
			plan.Complex = true
			plan.JoinAssociations = append(plan.JoinAssociations, names...)
			plan.Steps = append(plan.Steps, relationStep{Name: method, Joins: names})
			return n + 2
		}
	}
	return 0
}

func (d *decodedMethod) lowerJoinedFilters(model *snapshot.Model, table string, ops []pure.Insn, reg uint32) ([]queryFilter, int) {
	var filters []queryFilter
	for pos := 0; pos < len(ops) && len(filters) < 14; {
		keyReg := reg + uint32(2*len(filters))
		key := ops[pos]
		if key.Op != pure.OpLOADSYM || key.A != keyReg || pos+1 >= len(ops) {
			return nil, 0
		}
		name := d.symbol(key.B)
		col := columnByName(model, name)
		if col == nil || !nativeFilterColumn(*col) {
			return nil, 0
		}
		for _, existing := range filters {
			if existing.Column == name {
				return nil, 0
			}
		}
		value, n := d.lowerFilterValue(ops[pos+1:], keyReg+1, col)
		if n == 0 {
			return nil, 0
		}
		pos += n + 1
		filters = append(filters, queryFilter{Table: table, Column: name, Value: value})
		if pos < len(ops) && ops[pos].Op == pure.OpHASH && ops[pos].A == reg && int(ops[pos].B) == len(filters) {
			return filters, pos + 1
		}
	}
	return nil, 0
}

// A relation-valued hash operand remains a relation until Rails' Arel visitor
// compiles the enclosing IN predicate. No Ruby rows or request data are sampled.
func (d *decodedMethod) lowerSubquery(ops []pure.Insn, reg uint32, outer snapshot.Column) (*queryPlan, int) {
	if d.scopeBody {
		return nil, 0
	}
	plan, pos := d.relationRoot(ops, reg)
	if plan == nil {
		return nil, 0
	}
	rootSize := pos
	for pos < len(ops) {
		remaining := ops[pos:]
		if len(remaining) >= 2 && remaining[0].Op == pure.OpLOADSYM && remaining[0].A == reg+1 &&
			containsString(plan.Model.NativeRelationMethods, "select") && d.call(remaining[1], reg, "select", 1) {
			col := columnByName(plan.Model, d.symbol(remaining[0].B))
			if col == nil || !nativeFilterColumn(*col) || snapshot.GoType(outer.Type, false) != snapshot.GoType(col.Type, false) {
				return nil, 0
			}
			if plan.Distinct {
				for _, order := range plan.Orders {
					if order.Column != col.Name {
						return nil, 0
					}
				}
			}
			plan.Columns = []snapshot.Column{*col}
			return plan, pos + 2
		}
		n := d.lowerRelationStep(plan, remaining, reg)
		if n == 0 {
			// A relation without an explicit select is an ActiveRecord
			// primary-key subquery. Require the enclosing hash call as
			// the next instruction, and a proved relation-producing root.
			next := remaining[0]
			if (plan.Source != nil || pos > rootSize) && next.A < reg &&
				(next.Op == pure.OpSEND || next.Op == pure.OpHASH) {
				col := columnByName(plan.Model, plan.Model.PrimaryKey)
				if col != nil && nativeFilterColumn(*col) && snapshot.GoType(outer.Type, false) == snapshot.GoType(col.Type, false) &&
					!plan.Distinct && len(plan.Orders) == 0 {
					plan.Columns = []snapshot.Column{*col}
					return plan, pos
				}
			}
			return nil, 0
		}
		pos += n
	}
	return nil, 0
}

// Rails may materialize only the matching children when includes combines
// with an explicit join or a predicate on that association. The ordinary
// typed preload reads all children; defer those eager-loading shapes.
func compatibleIncludes(snap *snapshot.Snapshot, plan *queryPlan) bool {
	for _, name := range plan.Includes {
		assoc := associationByName(plan.Model, name)
		if assoc == nil {
			return false
		}
		target := modelByName(snap, assoc.ClassName)
		for _, joined := range plan.JoinAssociations {
			other := associationByName(plan.Model, joined)
			if other != nil && other.ClassName == assoc.ClassName {
				return false
			}
		}
		for _, filter := range plan.Filters {
			if filter.Table == name || (target != nil && filter.Table == target.TableName) {
				return false
			}
		}
	}
	return true
}

func (p *queryPlan) subqueryCount() int {
	count := 0
	for _, filter := range p.Filters {
		if subquery, ok := filter.Value.(*queryPlan); ok {
			count += 1 + subquery.subqueryCount()
		}
	}
	return count
}
