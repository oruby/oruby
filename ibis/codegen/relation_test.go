package codegen

import (
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func relationTestSnapshot() *snapshot.Snapshot {
	integer := func(name string) snapshot.Column {
		return snapshot.Column{Name: name, Type: "integer", ValueType: "ActiveModel::Type::Integer"}
	}
	active := snapshot.Column{Name: "active", Type: "boolean", ValueType: "ActiveModel::Type::Boolean"}
	methods := []string{"where", "order", "limit", "select", "joins", "distinct"}
	return &snapshot.Snapshot{Models: []snapshot.Model{
		{Name: "Project", TableName: "projects", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeRelationMethods: methods,
			Columns:      []snapshot.Column{integer("id")},
			Associations: []snapshot.Association{{Name: "members", Macro: "has_many", ClassName: "Account", NativeJoin: true, JoinModels: []string{"Membership", "Account"}}}},
		{Name: "Membership", TableName: "memberships", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeRelationMethods: methods,
			Columns: []snapshot.Column{integer("id"), integer("account_id"), integer("project_id"), active}},
		{Name: "Account", TableName: "accounts", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeRelationMethods: methods,
			Columns:      []snapshot.Column{integer("id")},
			Associations: []snapshot.Association{{Name: "projects", Macro: "has_many", ClassName: "Project", NativeJoin: true, NativeSource: true, JoinModels: []string{"Membership", "Project"}}}},
	}}
}

func TestJoinAndSubqueryBindings(t *testing.T) {
	snap := relationTestSnapshot()
	method := relationMethod(t, "index", []string{"Project", "members", "joins", "memberships", "active", "where", "id", "Membership", "account_id", "Current", "account", "project_id", "select", "distinct", "order", "limit", "@projects"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpSEND), 2, 2, 1,
		byte(pure.OpLOADSYM), 3, 3,
		byte(pure.OpLOADSYM), 4, 4,
		byte(pure.OpLOADTRUE), 5,
		byte(pure.OpHASH), 4, 1,
		byte(pure.OpSEND), 2, 5, 16,
		byte(pure.OpLOADSYM), 3, 6,
		byte(pure.OpGETCONST), 4, 7,
		byte(pure.OpLOADSYM), 5, 8,
		byte(pure.OpGETCONST), 6, 9,
		byte(pure.OpSEND0), 6, 10,
		byte(pure.OpSEND0), 6, 6,
		byte(pure.OpSEND), 4, 5, 16,
		byte(pure.OpLOADSYM), 5, 11,
		byte(pure.OpSEND), 4, 12, 1,
		byte(pure.OpSEND), 2, 5, 16,
		byte(pure.OpSEND0), 2, 13,
		byte(pure.OpLOADSYM), 3, 6,
		byte(pure.OpSEND), 2, 14, 1,
		byte(pure.OpLOADI_5), 3,
		byte(pure.OpSEND), 2, 15, 1,
		byte(pure.OpSETIV), 2, 16,
		byte(pure.OpRETURN), 2,
	})
	vm := pure.MrbOpen()
	defer vm.Close()
	plan := lowerQuery(vm, snap, method)
	if plan == nil || !plan.Distinct || !plan.Complex || plan.subqueryCount() != 1 ||
		len(plan.JoinAssociations) != 1 || len(plan.inputs()) != 1 {
		t.Fatalf("expected joined subquery plan, got %+v", plan)
	}
	spec := querySpec(snap, plan)
	child := spec.Filters[1].Value.Subquery
	if spec.Filters[0].Table != "memberships" || child == nil || child.Model != "Membership" ||
		len(child.Columns) != 1 || child.Columns[0] != "project_id" || child.Filters[0].Value.Input == nil ||
		*child.Filters[0].Value.Input != 0 {
		t.Fatalf("incorrect relation specification: %+v", spec)
	}
	plan.Includes = []string{"members"}
	if compatibleIncludes(snap, plan) {
		t.Fatal("filtered joined eager load needs Rails")
	}
	snap.Models[0].Associations[0].NativeJoin = false
	if lowerQuery(vm, snap, method) != nil {
		t.Fatal("unproved through join must use Rails")
	}
}

func TestAssociationSubqueryOwnerBinding(t *testing.T) {
	snap := relationTestSnapshot()
	method := relationMethod(t, "index", []string{"Project", "id", "Viewer", "account", "projects", "memberships", "active", "where", "order", "limit", "@projects"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpGETCONST), 4, 2,
		byte(pure.OpSEND0), 4, 3,
		byte(pure.OpSEND0), 4, 4,
		byte(pure.OpLOADSYM), 5, 5,
		byte(pure.OpLOADSYM), 6, 6,
		byte(pure.OpLOADTRUE), 7,
		byte(pure.OpHASH), 6, 1,
		byte(pure.OpSEND), 4, 7, 16,
		byte(pure.OpSEND), 2, 7, 16,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpSEND), 2, 8, 1,
		byte(pure.OpLOADI_5), 3,
		byte(pure.OpSEND), 2, 9, 1,
		byte(pure.OpSETIV), 2, 10,
		byte(pure.OpRETURN), 2,
	})
	auth := &authPlan{context: snapshot.CurrentContext{Name: "Viewer", Attribute: "account"}, query: &queryPlan{Model: &snap.Models[2], Param: "cookie"}}
	vm := pure.MrbOpen()
	defer vm.Close()
	plan := lowerQueryWithAuth(vm, snap, method, auth)
	if plan == nil || len(plan.inputs()) != 1 || plan.inputs()[0].Name != "Viewer.account.id" {
		t.Fatalf("expected a bound association subquery: %+v", plan)
	}
	spec := querySpec(snap, plan)
	child := spec.Filters[0].Value.Subquery
	if child == nil || child.Source == nil || child.Source.Model != "Account" || child.Source.Association != "projects" ||
		child.Source.ID.Input == nil || *child.Source.ID.Input != 0 || child.Columns[0] != "id" {
		t.Fatalf("incorrect association source: %+v", child)
	}
	snap.Models[2].Associations[0].NativeSource = false
	if lowerQueryWithAuth(vm, snap, method, auth) != nil {
		t.Fatal("unproved association receiver must use Rails")
	}
}
