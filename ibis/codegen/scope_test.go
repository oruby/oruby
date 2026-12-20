package codegen

import (
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestNamedScopeChain(t *testing.T) {
	category := relationMethod(t, "by_category", []string{"category", "where"}, []byte{
		byte(pure.OpENTER), 4, 0, 0,
		byte(pure.OpLOADSYM), 4, 0,
		byte(pure.OpMOVE), 5, 1,
		byte(pure.OpSSEND), 3, 1, 16,
		byte(pure.OpRETURN), 3,
	})
	ordered := relationMethod(t, "ordered", []string{"id", "desc", "order"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpLOADSYM), 3, 0,
		byte(pure.OpLOADSYM), 4, 1,
		byte(pure.OpSSEND), 2, 2, 16,
		byte(pure.OpRETURN), 2,
	})
	controller := relationMethod(t, "index", []string{"Product", "category", "params", "expect", "by_category", "ordered", "limit", "@products"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpSSEND), 3, 2, 0,
		byte(pure.OpLOADSYM), 4, 1,
		byte(pure.OpSEND), 3, 3, 1,
		byte(pure.OpSEND), 2, 4, 1,
		byte(pure.OpSEND0), 2, 5,
		byte(pure.OpLOADI_2), 3,
		byte(pure.OpSEND), 2, 6, 1,
		byte(pure.OpSETIV), 2, 7,
		byte(pure.OpRETURN), 2,
	})
	snap := &snapshot.Snapshot{Models: []snapshot.Model{{Name: "Product", NativeRead: true, NativeRelationMethods: []string{"where", "order", "limit"}, NativeScopes: []snapshot.Method{category, ordered}, Columns: []snapshot.Column{{Name: "id", Type: "integer"}, {Name: "category", Type: "string", ValueType: "ActiveModel::Type::String"}}}}}
	vm := pure.MrbOpen()
	defer vm.Close()
	plan := lowerQuery(vm, snap, controller)
	if plan == nil || !plan.UsesScopes || len(plan.inputs()) != 1 || len(plan.Steps) != 3 {
		t.Fatalf("unexpected scope plan: %+v", plan)
	}
	if got := plan.inputs()[0]; got != (queryInput{Name: "category", Type: "string"}) {
		t.Fatalf("unexpected scope argument: %+v", got)
	}
	spec := querySpec(snap, plan)
	if spec.Steps[0].Scope != "by_category" || spec.Steps[1].Scope != "ordered" || spec.Steps[2].Name != "limit" ||
		len(spec.Steps[0].Args) != 1 || spec.Steps[0].Args[0].Input == nil || *spec.Steps[0].Args[0].Input != 0 {
		t.Fatalf("unexpected ordered Rails scope spec: %+v", spec.Steps)
	}
	snap.Models[0].NativeScopes = []snapshot.Method{category}
	if lowerQuery(vm, snap, controller) != nil {
		t.Fatal("unknown scope must use Rails")
	}
}

func TestRejectScopeWithCapturedState(t *testing.T) {
	method := relationMethod(t, "ambient", []string{"category", "where"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpLOADSYM), 3, 0,
		byte(pure.OpGETUPVAR), 4, 1, 0,
		byte(pure.OpSSEND), 2, 1, 16,
		byte(pure.OpRETURN), 2,
	})
	model := &snapshot.Model{NativeRelationMethods: []string{"where"}, Columns: []snapshot.Column{{Name: "category", Type: "string", ValueType: "ActiveModel::Type::String"}}}
	vm := pure.MrbOpen()
	defer vm.Close()
	if scopePlan(vm, nil, model, method, 0) != nil {
		t.Fatal("closure with a captured dynamic value was accepted")
	}
}

func TestBooleanNamedScope(t *testing.T) {
	method := relationMethod(t, "available", []string{"active", "where"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpLOADSYM), 3, 0,
		byte(pure.OpLOADTRUE), 4,
		byte(pure.OpSSEND), 2, 1, 16,
		byte(pure.OpRETURN), 2,
	})
	model := &snapshot.Model{NativeRelationMethods: []string{"where"}, Columns: []snapshot.Column{{Name: "active", Type: "boolean", ValueType: "ActiveModel::Type::Boolean"}}}
	vm := pure.MrbOpen()
	defer vm.Close()
	plan := scopePlan(vm, nil, model, method, 0)
	if plan == nil || len(plan.Filters) != 1 || plan.Filters[0].Value != true {
		t.Fatalf("unexpected boolean scope: %+v", plan)
	}
}
