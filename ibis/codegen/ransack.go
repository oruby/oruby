package codegen

import (
	"strings"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func stripTrailingResponder(d *decodedMethod, ops []pure.Insn, jsonFormat bool) ([]pure.Insn, bool) {
	if jsonFormat || len(ops) < 4 {
		return ops, true
	}
	last := ops[len(ops)-1]
	if last.Op != pure.OpRETURN {
		return ops, true
	}
	callOp := ops[len(ops)-2]
	if (callOp.Op == pure.OpSSEND || callOp.Op == pure.OpSEND) && d.symbol(callOp.B) == "respond_for" && callOp.C == 1 {
		argOp := ops[len(ops)-3]
		if argOp.Op == pure.OpGETIV && argOp.A == callOp.A+1 {
			out := make([]pure.Insn, 0, len(ops)-2)
			out = append(out, ops[:len(ops)-3]...)
			out = append(out, last)
			return out, true
		}
		return nil, false
	}
	if (callOp.Op == pure.OpSSENDB || callOp.Op == pure.OpSENDB || callOp.Op == pure.OpSSEND || callOp.Op == pure.OpSEND) && d.symbol(callOp.B) == "respond_to" && callOp.C == 0 {
		blkOp := ops[len(ops)-3]
		if (blkOp.Op == pure.OpBLOCK || blkOp.Op == pure.OpLAMBDA) && blkOp.A == callOp.A+1 && int(blkOp.B) < len(d.irep.Reps) {
			rep := d.irep.Reps[blkOp.B]
			hasHTML := false
			for _, sym := range rep.Syms {
				name := d.vm.Name(sym)
				switch name {
				case "html":
					hasHTML = true
				case "json", "jsonapi", "turbo_stream", "js", "xml", "render", "redirect_to", "head":
					return nil, false
				}
			}
			if !hasHTML {
				return nil, false
			}
			out := make([]pure.Insn, 0, len(ops)-2)
			out = append(out, ops[:len(ops)-3]...)
			out = append(out, last)
			return out, true
		}
		return nil, false
	}
	return ops, true
}

func (d *decodedMethod) ransackBaseRelation(snap *snapshot.Snapshot, auth *authPlan, ops []pure.Insn, reg uint32) (*queryPlan, int) {
	if plan, n := d.relationRoot(ops, reg); plan != nil {
		return plan, n
	}
	if auth == nil || len(ops) < 3 || ops[0].Op != pure.OpGETCONST || ops[0].A != reg ||
		!d.call(ops[1], reg, d.symbol(ops[1].B), 0) || !d.call(ops[2], reg, d.symbol(ops[2].B), 0) {
		return nil, 0
	}
	context := d.symbol(ops[0].B) + "." + d.symbol(ops[1].B)
	binding, ok := auth.bindings(snap)[context]
	if !ok || binding.model == nil || !binding.model.NativeRead || binding.model.PrimaryKey != "id" {
		return nil, 0
	}
	owner := binding.model
	assoc := associationByName(owner, d.symbol(ops[2].B))
	if assoc == nil || assoc.Macro != "has_many" || assoc.Polymorphic {
		return nil, 0
	}
	target := modelByName(snap, assoc.ClassName)
	if target == nil || (!target.NativeRead && !target.NativeScopedRead) || target.Adapter != owner.Adapter {
		return nil, 0
	}
	fk := columnByName(target, assoc.ForeignKey)
	if fk == nil || snapshot.GoType(fk.Type, fk.Nullable) != "int64" {
		return nil, 0
	}
	source := &relationSource{
		Owner:       owner,
		Association: assoc.Name,
		ID:          queryInput{Name: context + ".id", Type: "int64", Current: true},
	}
	return &queryPlan{
		Model:         target,
		Source:        source,
		Complex:       true,
		DefaultScoped: target.NativeScopedRead && len(target.DefaultScopes) > 0,
	}, 3
}

// lowerRansackUnfiltered lowers Ransack + Kaminari index actions on their
// unfiltered path (params[:q] absent, optional filter params absent) into a
// standard bounded queryPlan. Requests with ?q[...] or extra filter params fall
// back to Ruby via QueryValuesWithOptional.
func lowerRansackUnfiltered(vm *pure.MrbState, snap *snapshot.Snapshot, auth *authPlan, action snapshot.Method, jsonFormat bool) *queryPlan {
	if jsonFormat || !action.TopLevelConstants || !snap.App.NativeQueryParams {
		return nil
	}
	d, rawOps := decodeOuterIrepOps(vm, action)
	if d == nil || len(rawOps) < 8 {
		return nil
	}
	ops := make([]pure.Insn, 0, len(rawOps))
	for _, op := range rawOps {
		if op.Op != pure.OpDEBUG {
			ops = append(ops, op)
		}
	}
	syms := map[string]bool{}
	for i := range d.irep.Syms {
		sym := d.symbol(uint16(i))
		syms[sym] = true
		switch sym {
		case "save", "save!", "create", "create!", "update", "update!", "destroy", "destroy!", "delete",
			"redirect_to", "render", "head", "session", "cookies":
			return nil
		}
	}
	if !syms["ransack"] || !syms["result"] {
		return nil
	}
	var ok bool
	ops, ok = stripTrailingResponder(d, ops, jsonFormat)
	if !ok || len(ops) < 8 || ops[0].Op != pure.OpENTER || ops[len(ops)-1].Op != pure.OpRETURN {
		return nil
	}
	d.snap, d.auth = snap, auth

	// Locate `@q = ...` followed by `@q.result`.
	qIvar := ""
	setQIdx := -1
	resultIdx := -1
	for i := 1; i+2 < len(ops); i++ {
		if ops[i].Op == pure.OpSETIV {
			sym := d.symbol(ops[i].B)
			if ops[i+1].Op == pure.OpGETIV && d.symbol(ops[i+1].B) == sym &&
				d.call(ops[i+2], ops[i+1].A, "result", 0) {
				qIvar = sym
				setQIdx = i
				resultIdx = i + 3
				break
			}
		}
	}
	if qIvar == "" || setQIdx < 3 || resultIdx >= len(ops) {
		return nil
	}

	// Find where the base relation ends (either saved to a local register via
	// OpMOVE before `params[:q].present?`, or directly before `params[:q]`).
	baseEnd := -1
	for i := 2; i < setQIdx; i++ {
		if ops[i].Op == pure.OpMOVE && uint32(ops[i].B) == ops[1].A && ops[i].A < ops[1].A {
			if i+1 < setQIdx {
				if name, n := d.parameter(ops[i+1:setQIdx], ops[i+1].A); n != 0 && name == "q" {
					baseEnd = i
					break
				}
			}
		}
		if name, n := d.parameter(ops[i:setQIdx], ops[i].A); n != 0 && name == "q" {
			baseEnd = i
			break
		}
	}
	if baseEnd < 2 {
		return nil
	}

	baseReg := ops[1].A
	baseOps := ops[1:baseEnd]
	plan, n := d.ransackBaseRelation(snap, auth, baseOps, baseReg)
	if plan == nil {
		return nil
	}
	remBase := baseOps[n:]
	for len(remBase) > 0 {
		stepN := d.lowerRelationStep(plan, remBase, baseReg)
		if stepN == 0 {
			return nil
		}
		remBase = remBase[stepN:]
	}

	at := func(addr int) int {
		for i, op := range ops {
			if op.Addr == addr {
				return i
			}
		}
		return -1
	}

	pos := resultIdx
	resultReg := ops[resultIdx-1].A
	last := len(ops) - 1
	for pos < last {
		if ops[pos].Op == pure.OpSETIV {
			name := d.symbol(ops[pos].B)
			if !strings.HasPrefix(name, "@") || len(name) < 2 {
				return nil
			}
			if plan.Assign != "" && plan.Assign != name {
				return nil
			}
			plan.Assign = name
			pos++
			continue
		}
		if ops[pos].Op == pure.OpGETIV {
			name := d.symbol(ops[pos].B)
			if plan.Assign == "" || name != plan.Assign {
				return nil
			}
			resultReg = ops[pos].A
			pos++
			continue
		}
		// Skip guarded optional filter branches like `if params[:read] == "unread"`.
		if paramName, pn := d.parameter(ops[pos:last], ops[pos].A); pn != 0 && paramName != "page" && paramName != "per_page" && paramName != "q" {
			jumped := false
			for j := pos + pn; j < pos+pn+4 && j < last; j++ {
				if (ops[j].Op == pure.OpJMPNOT || ops[j].Op == pure.OpJMPIF) && ops[j].A == ops[pos].A {
					target := at(branchTarget(ops[j]))
					if target > j && target <= last {
						pos = target
						jumped = true
						break
					}
				}
			}
			if jumped {
				continue
			}
			return nil
		}
		if stepN := d.lowerRelationStep(plan, ops[pos:last], resultReg); stepN != 0 {
			pos += stepN
			continue
		}
		// includes(:a, :b)
		incN := 0
		for incN < last-pos && incN < 14 && ops[pos+incN].Op == pure.OpLOADSYM && ops[pos+incN].A == resultReg+uint32(incN)+1 {
			incN++
		}
		if incN > 0 && pos+incN < last && d.call(ops[pos+incN], resultReg, "includes", uint16(incN)) {
			for _, op := range ops[pos : pos+incN] {
				assoc := associationByName(plan.Model, d.symbol(op.B))
				if assoc == nil || !validAssociation(snap, plan.Model, assoc) {
					return nil
				}
				plan.association(assoc)
				plan.Includes = append(plan.Includes, assoc.Name)
			}
			pos += incN + 1
			continue
		}
		return nil
	}

	if plan.Assign == "" || plan.PageLimit <= 0 || len(plan.Orders) == 0 || !compatibleIncludes(snap, plan) {
		return nil
	}
	return plan
}
