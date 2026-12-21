package codegen

import (
	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

type parameterCondition struct {
	Name    string `json:"name"`
	Present bool   `json:"present"`
}

type queryCase struct {
	conditions []parameterCondition
	ops        []pure.Insn
}

type conditionalRelationStep struct {
	key     string
	present bool
	thenOps []pure.Insn
	elseOps []pure.Insn
}

// conditionalQueryCases recognizes an initialized relation stored in a local
// or instance variable, guarded updates of that same receiver, and a final
// assignment. Each feasible flat-query shape uses the ordinary relation
// compiler on the corresponding sequence of actual bytecode operands.
func conditionalQueryCases(vm *pure.MrbState, snap *snapshot.Snapshot, method snapshot.Method) []*queryCase {
	d := readMethod(vm, method)
	if d == nil || len(d.ops) < 6 || d.ops[1].Op != pure.OpGETCONST {
		return nil
	}
	o := d.ops
	reg := o[1].A
	last := len(o) - 2
	if o[last].Op != pure.OpSETIV || o[last].A != reg || o[last+1].Op != pure.OpRETURN || o[last+1].A != reg {
		return nil
	}

	// Locate the initial store. Only an explicitly assigned relation receiver
	// is eligible; no arbitrary code can run between guarded updates.
	store := -1
	for i := 2; i < last; i++ {
		if (o[i].Op == pure.OpMOVE && uint32(o[i].B) == reg && o[i].A >= 2 && o[i].A < reg) ||
			(o[i].Op == pure.OpSETIV && o[i].A == reg && o[i].B == o[last].B) {
			store = i
			break
		}
	}
	if store < 0 {
		return nil
	}
	saved := o[store]
	read := func(op pure.Insn) bool {
		if saved.Op == pure.OpMOVE {
			return op.Op == pure.OpMOVE && op.A == reg && uint32(op.B) == saved.A
		}
		return op.Op == pure.OpGETIV && op.A == reg && op.B == saved.B
	}
	write := func(op pure.Insn) bool {
		return op.Op == saved.Op && op.A == saved.A && op.B == saved.B
	}
	at := func(addr int) int {
		for i, op := range o {
			if op.Addr == addr {
				return i
			}
		}
		return -1
	}
	var steps []conditionalRelationStep
	var keys []string
	pos := store + 1
	for pos < last && !read(o[pos]) {
		if !snap.App.NativeQueryPresence || !snap.App.NativeQueryParams || pos+4 >= last {
			return nil
		}
		// params[:key], then the standard String/NilClass presence test.
		condition := o[pos : pos+5]
		key, n := d.parameter(condition, reg)
		if n != 3 || !(condition[2].Op == pure.OpGETIDX || d.call(condition[2], reg, "[]", 1)) {
			return nil
		}
		present := d.call(condition[3], reg, "present?", 0)
		if !present && !d.call(condition[3], reg, "blank?", 0) {
			return nil
		}
		jump := condition[4]
		if jump.A != reg || (jump.Op != pure.OpJMPNOT && jump.Op != pure.OpJMPIF) {
			return nil
		}
		if jump.Op == pure.OpJMPIF {
			present = !present
		}
		first, target := pos+5, at(branchTarget(jump))
		if target <= first+1 || target > last || !read(o[first]) {
			return nil
		}
		end, join := target, target
		var alternate []pure.Insn
		if o[target-1].Op == pure.OpJMP {
			branch := o[target-1]
			join = at(branch.Next + int(int16(branch.A)))
			end--
			if join <= target+1 || join > last || !read(o[target]) || !write(o[join-1]) {
				return nil
			}
			alternate = o[target+1 : join-1]
		}
		if end <= first+1 || !write(o[end-1]) {
			return nil
		}
		steps = append(steps, conditionalRelationStep{key: key, present: present, thenOps: o[first+1 : end-1], elseOps: alternate})
		if !containsString(keys, key) {
			keys = append(keys, key)
			// Bound the number of independently generated SQL specializations.
			if len(keys) > 6 {
				return nil
			}
		}
		pos = join
	}
	if pos >= last || !read(o[pos]) {
		return nil
	}

	cases := make([]*queryCase, 0, 1<<len(keys))
	for mask := 0; mask < 1<<len(keys); mask++ {
		q := &queryCase{ops: append([]pure.Insn(nil), o[:store]...)}
		for i, key := range keys {
			q.conditions = append(q.conditions, parameterCondition{Name: key, Present: mask&(1<<i) != 0})
		}
		for _, step := range steps {
			for _, condition := range q.conditions {
				if condition.Name == step.key {
					if condition.Present == step.present {
						q.ops = append(q.ops, step.thenOps...)
					} else {
						q.ops = append(q.ops, step.elseOps...)
					}
					break
				}
			}
		}
		q.ops = append(q.ops, o[pos+1:]...)
		cases = append(cases, q)
	}
	return cases
}

func routeQueryCases(vm *pure.MrbState, snap *snapshot.Snapshot, route snapshot.Route) []*queryCase {
	for _, controller := range snap.Controllers {
		if controller.Path != route.Controller {
			continue
		}
		for _, action := range controller.Actions {
			if action.Name == route.Action {
				if cases := conditionalQueryCases(vm, snap, action); len(cases) != 0 {
					return cases
				}
			}
		}
		break
	}
	return []*queryCase{nil}
}
