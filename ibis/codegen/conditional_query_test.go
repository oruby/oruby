package codegen

import (
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestConditionalRelationVariants(t *testing.T) {
	symbols := []string{"Product", "params", "flag", "present?", "active", "where", "id", "order", "@items"}
	code := []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpMOVE), 2, 3,
		byte(pure.OpSSEND), 3, 1, 0,
		byte(pure.OpLOADSYM), 4, 2,
		byte(pure.OpGETIDX), 3,
		byte(pure.OpSEND0), 3, 3,
		byte(pure.OpJMPNOT), 3, 0, 15,
		byte(pure.OpMOVE), 3, 2,
		byte(pure.OpLOADSYM), 4, 4,
		byte(pure.OpLOADTRUE), 5,
		byte(pure.OpSEND), 3, 5, 16,
		byte(pure.OpMOVE), 2, 3,
		byte(pure.OpMOVE), 3, 2,
		byte(pure.OpLOADSYM), 4, 6,
		byte(pure.OpSEND), 3, 7, 1,
		byte(pure.OpSETIV), 3, 8,
		byte(pure.OpRETURN), 3,
	}
	snap := &snapshot.Snapshot{
		App: snapshot.AppConfig{NativeQueryParams: true, NativeQueryPresence: true},
		Models: []snapshot.Model{{
			Name: "Product", PrimaryKey: "id", Adapter: "postgresql", NativeRead: true,
			NativeRelationMethods: []string{"where", "order"},
			Columns: []snapshot.Column{
				{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
				{Name: "active", Type: "boolean", ValueType: "ActiveModel::Type::Boolean"},
			},
		}},
	}
	vm := pure.MrbOpen()
	defer vm.Close()
	method := relationMethod(t, "index", symbols, code)
	cases := conditionalQueryCases(vm, snap, method)
	if len(cases) != 2 {
		t.Fatalf("expected two query variants, got %d", len(cases))
	}
	for i, variant := range cases {
		plan := lowerQueryCase(vm, snap, method, nil, variant)
		if plan == nil || len(plan.Filters) != i || len(variant.conditions) != 1 ||
			variant.conditions[0].Present != (i == 1) {
			t.Fatalf("wrong conditional SQL plan: %+v", plan)
		}
	}
	snap.App.NativeQueryPresence = false
	if conditionalQueryCases(vm, snap, method) != nil {
		t.Fatal("custom presence predicates must stay in Rails")
	}
	snap.App.NativeQueryPresence = true
	code[25]--
	bad := relationMethod(t, "index", symbols, code)
	if conditionalQueryCases(vm, snap, bad) != nil {
		t.Fatal("unproved branch target must stay in Rails")
	}
}
