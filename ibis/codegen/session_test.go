package codegen

import (
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestSessionGuardProof(t *testing.T) {
	symbols := []string{"session", "member_id", "unauthorized", "head"}
	code := []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpSSEND), 2, 0, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpGETIDX), 2,
		byte(pure.OpJMPNOT), 2, 0, 1,
		byte(pure.OpRETNIL),
		byte(pure.OpLOADSYM), 3, 2,
		byte(pure.OpSSEND), 2, 3, 1,
		byte(pure.OpRETURN), 2,
	}
	vm := pure.MrbOpen()
	defer vm.Close()
	if got := sessionGuard(vm, relationMethod(t, "require_login", symbols, code)); got != "member_id" {
		t.Fatalf("unexpected guard: %q", got)
	}
	code[13] = byte(pure.OpJMPIF)
	if got := sessionGuard(vm, relationMethod(t, "require_login", symbols, code)); got != "" {
		t.Fatal("reversed condition must stay in Rails")
	}
	// A modifier unless has a separate nil-return path. The failure branch
	// may use an arbitrary Rails responder, such as redirect_to.
	inline := []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpSSEND), 2, 0, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpGETIDX), 2,
		byte(pure.OpJMPNOT), 2, 0, 5,
		byte(pure.OpLOADNIL), 2,
		byte(pure.OpJMP), 0, 7,
		byte(pure.OpLOADSYM), 3, 2,
		byte(pure.OpSSEND), 2, 3, 1,
		byte(pure.OpRETURN), 2,
	}
	if got := sessionGuard(vm, relationMethod(t, "require_login", symbols, inline)); got != "member_id" {
		t.Fatalf("unexpected modifier guard: %q", got)
	}
}

func TestSessionQueryInput(t *testing.T) {
	method := relationMethod(t, "entries", []string{"Entry", "member_id", "session", "where", "id", "asc", "order", "@entries"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpSSEND), 4, 2, 0,
		byte(pure.OpLOADSYM), 5, 1,
		byte(pure.OpGETIDX), 4,
		byte(pure.OpSEND), 2, 3, 16,
		byte(pure.OpLOADSYM), 3, 4,
		byte(pure.OpLOADSYM), 4, 5,
		byte(pure.OpSEND), 2, 6, 16,
		byte(pure.OpSETIV), 2, 7,
		byte(pure.OpRETURN), 2,
	})
	snap := &snapshot.Snapshot{Models: []snapshot.Model{{Name: "Entry", NativeRead: true, NativeRelationMethods: []string{"where"}, Columns: []snapshot.Column{{Name: "member_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"}, {Name: "id", Type: "integer"}}}}}
	vm := pure.MrbOpen()
	defer vm.Close()
	plan := lowerQuery(vm, snap, method)
	if plan == nil || len(plan.inputs()) != 1 || plan.inputs()[0] != (queryInput{Name: "member_id", Type: "int64", Session: true}) {
		t.Fatalf("unexpected session query: %+v", plan)
	}
}
