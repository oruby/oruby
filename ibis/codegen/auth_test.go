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

func TestConditionalAuthentication(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()
	symbols := []string{"Viewer", "api_request?", "request", "headers", "present?", "find_token", "find_cookie", "login=", "authenticated?"}
	code := []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpSSEND0), 3, 1,
		byte(pure.OpJMPNOT), 3, 0, 15,
		byte(pure.OpSSEND), 3, 2, 0,
		byte(pure.OpSEND0), 3, 3,
		byte(pure.OpSTRING), 4, 0,
		byte(pure.OpGETIDX), 3,
		byte(pure.OpSEND0), 3, 4,
		byte(pure.OpJMPNOT), 3, 0, 7,
		byte(pure.OpSSEND), 3, 5, 0,
		byte(pure.OpJMP), 0, 12,
		byte(pure.OpSSEND), 3, 6, 0,
		byte(pure.OpJMPIF), 3, 0, 4,
		byte(pure.OpSSEND), 3, 5, 0,
		byte(pure.OpSEND), 2, 7, 1,
		byte(pure.OpSSEND0), 2, 8,
		byte(pure.OpRETURN), 2,
	}
	header := pure.PoolValue{Type: pure.PoolStr, Str: []byte("Authorization")}
	resume := relationMethod(t, "resume", symbols, code, header)
	api := relationMethod(t, "api_request?", []string{"request", "authorization", "present?"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpSSEND), 2, 0, 0,
		byte(pure.OpSEND0), 2, 1,
		byte(pure.OpSEND0), 2, 2,
		byte(pure.OpRETURN), 2,
	})
	present := relationMethod(t, "authenticated?", []string{"Viewer", "login", "present?"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpSEND0), 2, 1,
		byte(pure.OpSEND0), 2, 2,
		byte(pure.OpRETURN), 2,
	})
	find := relationMethod(t, "find_cookie", []string{"Login", "id", "cookies", "signed", "identity_ticket", "find_by"}, []byte{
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
	controller := snapshot.Controller{NativeCookieAccess: true, NativeBrowserRequest: true, Methods: []snapshot.Method{resume, api, present, find}}
	for i := range controller.Methods {
		controller.Methods[i].TopLevelConstants = true
	}
	snap := &snapshot.Snapshot{
		Security:        snapshot.SecurityConfig{NativeSignedCookies: true},
		CurrentContexts: []snapshot.CurrentContext{{Name: "Viewer", Attribute: "login"}},
		Models: []snapshot.Model{{
			Name: "Login", TableName: "logins", Adapter: "postgresql", PrimaryKey: "id",
			NativeRead: true, NativeFindBy: true, NativePresent: true,
			Columns: []snapshot.Column{{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"}},
		}},
	}
	plan := lowerAuthentication(vm, snap, &controller, resume)
	if plan == nil || !plan.browserOnly || plan.cookie != "identity_ticket" {
		t.Fatalf("expected proved browser authentication: %+v", plan)
	}
	controller.NativeBrowserRequest = false
	if lowerAuthentication(vm, snap, &controller, resume) != nil {
		t.Fatal("overridden request inspection must fall back")
	}
	controller.NativeBrowserRequest = true
	snap.Models[0].NativePresent = false
	if lowerAuthentication(vm, snap, &controller, resume) != nil {
		t.Fatal("overridden presence predicate must fall back")
	}
	snap.Models[0].NativePresent = true
	code[13]--
	bad := relationMethod(t, "resume", symbols, code, header)
	bad.TopLevelConstants = true
	controller.Methods[0] = bad
	if lowerAuthentication(vm, snap, &controller, bad) != nil {
		t.Fatal("unexpected credential branch must fall back")
	}
}
