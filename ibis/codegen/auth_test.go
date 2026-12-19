package codegen

import (
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestLowerSignedAuthentication(t *testing.T) {
	guard := relationMethod(t, "require_identity", []string{"resume_identity", "reject_identity"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpSSEND), 2, 0, 0,
		byte(pure.OpJMPIF), 2, 0, 4,
		byte(pure.OpSSEND), 2, 1, 0,
		byte(pure.OpRETURN), 2,
	})
	resume := relationMethod(t, "resume_identity", []string{"Viewer", "login", "lookup", "login="}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpMOVE), 4, 3,
		byte(pure.OpSEND), 4, 1, 0,
		byte(pure.OpMOVE), 2, 4,
		byte(pure.OpJMPIF), 4, 0, 11,
		byte(pure.OpSSEND), 4, 2, 0,
		byte(pure.OpMOVE), 2, 4,
		byte(pure.OpSEND), 3, 3, 1,
		byte(pure.OpRETURN), 2,
	})
	find := relationMethod(t, "lookup", []string{"Login", "id", "cookies", "signed", "identity_ticket", "find_by"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpSSEND), 4, 2, 0,
		byte(pure.OpSEND0), 4, 3,
		byte(pure.OpLOADSYM), 5, 4,
		byte(pure.OpGETIDX), 4,
		byte(pure.OpSEND), 2, 5, 16,
		byte(pure.OpRETURN), 2,
	})
	resume.TopLevelConstants = true
	find.TopLevelConstants = true
	controller := snapshot.Controller{NativeCookieAccess: true, Methods: []snapshot.Method{resume, find}}
	snap := &snapshot.Snapshot{
		Security:        snapshot.SecurityConfig{NativeSignedCookies: true},
		CurrentContexts: []snapshot.CurrentContext{{Name: "Viewer", Attribute: "login", Delegates: []string{"account"}}},
		Models: []snapshot.Model{{
			Name: "Login", TableName: "logins", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeFindBy: true,
			Columns: []snapshot.Column{{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"}},
		}},
	}
	vm := pure.MrbOpen()
	defer vm.Close()
	plan := lowerAuthentication(vm, snap, &controller, guard)
	if plan == nil || plan.cookie != "identity_ticket" || plan.context.Name != "Viewer" {
		t.Fatalf("unexpected authentication plan: %+v", plan)
	}
	controller.Methods[1].TopLevelConstants = false
	if lowerAuthentication(vm, snap, &controller, guard) != nil {
		t.Fatal("a lexically shadowed model must use Rails authentication")
	}
	controller.Methods[1].TopLevelConstants = true
	snap.Models[0].NativeFindBy = false
	if lowerAuthentication(vm, snap, &controller, guard) != nil {
		t.Fatal("a customized find_by must use Rails authentication")
	}
}
