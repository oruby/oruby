package codegen

import (
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestContextLookupAndAuthorizationProof(t *testing.T) {
	integer := func(name string) snapshot.Column {
		return snapshot.Column{Name: name, Type: "integer", ValueType: "ActiveModel::Type::Integer"}
	}
	account := snapshot.Model{Name: "Account", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeFindBy: true, Columns: []snapshot.Column{integer("id")}}
	session := snapshot.Model{Name: "Session", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeFindBy: true, Columns: []snapshot.Column{integer("id"), integer("account_id")}, Associations: []snapshot.Association{
		{Name: "account", Macro: "belongs_to", ClassName: "Account", ForeignKey: "account_id"},
	}}
	org := snapshot.Model{Name: "Organization", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeFindBy: true, NativeRelationMethods: []string{"where", "find"}, Columns: []snapshot.Column{integer("id"), integer("account_id")}}
	project := snapshot.Model{Name: "Project", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeFindBy: true, Columns: []snapshot.Column{integer("id"), integer("organization_id")}, Associations: []snapshot.Association{
		{Name: "organization", Macro: "belongs_to", ClassName: "Organization", ForeignKey: "organization_id"},
	}}
	snap := &snapshot.Snapshot{App: snapshot.AppConfig{NativeQueryParams: true, NativeIntegerEquality: true}, Models: []snapshot.Model{session, account, org, project}, CurrentContexts: []snapshot.CurrentContext{
		{Name: "Viewer", Attribute: "session", Delegates: []string{"account"}},
		{Name: "Viewer", Attribute: "organization"},
		{Name: "Viewer", Attribute: "project"},
	}}
	makeAuth := func() *authPlan {
		return &authPlan{context: snap.CurrentContexts[0], query: &queryPlan{Model: &snap.Models[0], Param: "cookie", Columns: session.Columns[:1]}}
	}
	vm := pure.MrbOpen()
	defer vm.Close()
	orgMethod := relationMethod(t, "load_organization", []string{"Viewer", "Organization", "account_id", "account", "id", "where", "params", "organization_id", "expect", "find", "organization="}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpGETCONST), 4, 1,
		byte(pure.OpLOADSYM), 5, 2,
		byte(pure.OpGETCONST), 6, 0,
		byte(pure.OpSEND0), 6, 3,
		byte(pure.OpSEND0), 6, 4,
		byte(pure.OpSEND), 4, 5, 16,
		byte(pure.OpSSEND), 5, 6, 0,
		byte(pure.OpLOADSYM), 6, 7,
		byte(pure.OpSEND), 5, 8, 1,
		byte(pure.OpSEND), 4, 9, 1,
		byte(pure.OpMOVE), 2, 4,
		byte(pure.OpSEND), 3, 10, 1,
		byte(pure.OpRETURN), 2,
	})
	orgMethod.TopLevelConstants = true
	projectMethod := relationMethod(t, "load_project", []string{"Viewer", "Project", "params", "project_id", "expect", "find", "project="}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpGETCONST), 4, 1,
		byte(pure.OpSSEND), 5, 2, 0,
		byte(pure.OpLOADSYM), 6, 3,
		byte(pure.OpSEND), 5, 4, 1,
		byte(pure.OpSEND), 4, 5, 1,
		byte(pure.OpMOVE), 2, 4,
		byte(pure.OpSEND), 3, 6, 1,
		byte(pure.OpRETURN), 2,
	})
	projectMethod.TopLevelConstants = true
	guardCode := []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpSEND0), 2, 1,
		byte(pure.OpSEND0), 2, 2,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpSEND0), 3, 3,
		byte(pure.OpSEND0), 3, 4,
		byte(pure.OpEQ), 2,
		byte(pure.OpJMPNOT), 2, 0, 1,
		byte(pure.OpRETNIL),
		byte(pure.OpLOADSYM), 3, 5,
		byte(pure.OpSSEND), 2, 6, 1,
		byte(pure.OpRETURN), 2,
	}
	guard := relationMethod(t, "authorize_project", []string{"Viewer", "project", "organization_id", "organization", "id", "forbidden", "head"}, guardCode)
	guard.TopLevelConstants = true
	a := makeAuth()
	if a.lowerContextGuard(vm, snap, guard) {
		t.Fatal("uninitialized context cannot satisfy a native authorization guard")
	}
	if !a.lowerContextCallback(vm, snap, orgMethod) || !a.lowerContextCallback(vm, snap, projectMethod) ||
		!a.lowerContextGuard(vm, snap, guard) {
		t.Fatalf("expected scoped context chain and guard: %+v", a)
	}
	if a.guards[0].after != 2 || len(a.guards[0].terms) != 1 || a.guards[0].terms[0] != (contextPredicate{left: "context1.OrganizationID", right: "context0.ID"}) {
		t.Fatalf("incorrect guard: %+v", a.guards)
	}
	if a.lowerContextCallback(vm, snap, orgMethod) {
		t.Fatal("context reassignment must execute in Rails")
	}
	snap.App.NativeIntegerEquality = false
	if a.lowerContextGuard(vm, snap, guard) {
		t.Fatal("custom integer equality must execute in Rails")
	}
	snap.App.NativeIntegerEquality = true
	snap.Models[3].NativeFindBy = false
	if makeAuth().lowerContextCallback(vm, snap, projectMethod) {
		t.Fatal("custom primary-key finder must execute in Rails")
	}
	snap.Models[3].NativeFindBy = true
	alias := relationMethod(t, "load_parent", []string{"Viewer", "project", "organization", "organization="}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpGETCONST), 4, 0,
		byte(pure.OpSEND0), 4, 1,
		byte(pure.OpMOVE), 5, 4,
		byte(pure.OpJMPNIL), 5, 0, 3,
		byte(pure.OpSEND0), 4, 2,
		byte(pure.OpMOVE), 2, 4,
		byte(pure.OpSEND), 3, 3, 1,
		byte(pure.OpRETURN), 2,
	})
	alias.TopLevelConstants = true
	aliasAuth := makeAuth()
	if !aliasAuth.lowerContextCallback(vm, snap, projectMethod) ||
		!aliasAuth.lowerContextCallback(vm, snap, alias) ||
		aliasAuth.value(snap, "Viewer.organization.account_id") != "context0.Organization.AccountID" {
		t.Fatalf("verified belongs-to alias did not bind: %+v", aliasAuth)
	}
}

func TestMembershipPredicateProof(t *testing.T) {
	id := snapshot.Column{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"}
	accountID := snapshot.Column{Name: "account_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"}
	projectID := snapshot.Column{Name: "project_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"}
	active := snapshot.Column{Name: "active", Type: "boolean", ValueType: "ActiveModel::Type::Boolean"}
	account := snapshot.Model{Name: "Account", PrimaryKey: "id", Adapter: "postgresql", NativeRead: true, Columns: []snapshot.Column{id}}
	session := snapshot.Model{Name: "Session", PrimaryKey: "id", Adapter: "postgresql", NativeRead: true, Columns: []snapshot.Column{id, accountID},
		Associations: []snapshot.Association{{Name: "account", Macro: "belongs_to", ClassName: "Account", ForeignKey: "account_id"}}}
	project := snapshot.Model{Name: "Project", PrimaryKey: "id", Adapter: "postgresql", NativeRead: true, Columns: []snapshot.Column{id}}
	membership := snapshot.Model{Name: "Membership", PrimaryKey: "id", Adapter: "postgresql", NativeRead: true, NativeExists: true, Columns: []snapshot.Column{id, accountID, projectID, active}}
	snap := &snapshot.Snapshot{Models: []snapshot.Model{session, account, project, membership}}
	makeAuth := func() *authPlan {
		return &authPlan{context: snapshot.CurrentContext{Name: "Viewer", Attribute: "session", Delegates: []string{"account"}},
			query: &queryPlan{Model: &snap.Models[0], Param: "cookie"},
			lookups: []contextRecord{{context: snapshot.CurrentContext{Name: "Viewer", Attribute: "project"},
				query: &queryPlan{Model: &snap.Models[2], Param: "project_id"}, variable: "context0"}}}
	}
	method := relationMethod(t, "require_member", []string{"Membership", "project_id", "Viewer", "project", "id", "account_id", "account", "active", "exists?", "forbidden", "head"}, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 2, 0,
		byte(pure.OpLOADSYM), 3, 1,
		byte(pure.OpGETCONST), 4, 2,
		byte(pure.OpSEND0), 4, 3,
		byte(pure.OpSEND0), 4, 4,
		byte(pure.OpLOADSYM), 5, 5,
		byte(pure.OpGETCONST), 6, 2,
		byte(pure.OpSEND0), 6, 6,
		byte(pure.OpSEND0), 6, 4,
		byte(pure.OpLOADSYM), 7, 7,
		byte(pure.OpLOADTRUE), 8,
		byte(pure.OpSEND), 2, 8, 48,
		byte(pure.OpJMPNOT), 2, 0, 1,
		byte(pure.OpRETNIL),
		byte(pure.OpLOADSYM), 3, 9,
		byte(pure.OpSSEND), 2, 10, 1,
		byte(pure.OpRETURN), 2,
	})
	method.TopLevelConstants = true
	vm := pure.MrbOpen()
	defer vm.Close()
	auth := makeAuth()
	if !auth.lowerContextGuard(vm, snap, method) || len(auth.guards) != 1 || auth.guards[0].terms[0].query == nil {
		t.Fatal("expected verified membership policy")
	}
	plan := auth.guards[0].terms[0].query
	if !plan.Exists || len(plan.Filters) != 3 || len(plan.inputs()) != 2 || !querySpec(snap, plan).Exists {
		t.Fatalf("membership predicate lost its typed inputs: %+v", plan)
	}
	// Both boolean operators must jump to the final success test.
	snap.App.NativeIntegerEquality = true
	d := readMethod(vm, method)
	existsStart, existsEnd := d.ops[1].Addr, d.ops[len(d.ops)-5].Addr
	existsCode := d.irep.Iseq[existsStart:existsEnd]
	for _, op := range []pure.Opcode{pure.OpJMPIF, pure.OpJMPNOT} {
		code := []byte{
			byte(pure.OpENTER), 0, 0, 0,
			byte(pure.OpGETCONST), 2, 2,
			byte(pure.OpSEND0), 2, 3,
			byte(pure.OpSEND0), 2, 4,
			byte(pure.OpGETCONST), 3, 2,
			byte(pure.OpSEND0), 3, 6,
			byte(pure.OpSEND0), 3, 4,
			byte(pure.OpEQ), 2,
			byte(op), 2, 0, byte(len(existsCode)),
		}
		jumpOffset := len(code) - 1
		code = append(code, d.irep.Iseq[existsStart:]...)
		compound := relationMethod(t, "authorize", []string{"Membership", "project_id", "Viewer", "project", "id", "account_id", "account", "active", "exists?", "forbidden", "head"}, code)
		compound.TopLevelConstants = true
		a := makeAuth()
		if !a.lowerContextGuard(vm, snap, compound) || len(a.guards) != 1 || len(a.guards[0].terms) != 2 ||
			a.guards[0].any != (op == pure.OpJMPIF) || a.guards[0].terms[1].query == nil {
			t.Fatalf("verified compound policy rejected: %+v", a.guards)
		}
		code[jumpOffset]--
		invalid := relationMethod(t, "authorize", []string{"Membership", "project_id", "Viewer", "project", "id", "account_id", "account", "active", "exists?", "forbidden", "head"}, code)
		invalid.TopLevelConstants = true
		if makeAuth().lowerContextGuard(vm, snap, invalid) {
			t.Fatal("unexpected branch target admitted")
		}
	}
	snap.Models[3].NativeExists = false
	if makeAuth().lowerContextGuard(vm, snap, method) {
		t.Fatal("custom exists? must use Rails")
	}
	snap.Models[3].NativeExists = true
	noProject := makeAuth()
	noProject.lookups = nil
	if noProject.lowerContextGuard(vm, snap, method) {
		t.Fatal("membership query cannot consume a context that is not populated")
	}
}

func TestSlugRoutePrecedence(t *testing.T) {
	earlier := snapshot.Route{Verb: "GET", Pattern: "/teams/help/projects/docs"}
	candidate := snapshot.Route{Verb: "GET", Pattern: "/teams/:team/projects/:project"}
	if earlierRouteOverlap(earlier, candidate, nil) {
		t.Fatal("numeric route cannot match a nonnumeric literal")
	}
	if !earlierRouteOverlap(earlier, candidate, map[string]bool{"team": true, "project": true}) {
		t.Fatal("slug route must preserve earlier literal dispatch")
	}
	if earlierRouteOverlap(earlier, candidate, map[string]bool{"team": true}) {
		t.Fatal("numeric project route cannot match literal docs")
	}
	input := queryInput{Name: "team", JoinParam: "project", Separator: "/", Type: "string", Lowercase: true}
	if got := contextInputExpression(input); got != `strings.ToLower(params.Get("team") + "/" + params.Get("project"))` {
		t.Fatalf("incorrect slug binding: %s", got)
	}
}

func TestCurrentBooleanGuard(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	guard := compiledTestMethod(t, vm, `
		class AdminController
			def ensure_system_admin
				unless Current.user&.system?
					redirect_to "/"
				end
			end
		end
	`, "AdminController", "ensure_system_admin")
	guard.TopLevelConstants = true

	userModel := snapshot.Model{
		Name: "User", TableName: "users", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "system", Type: "boolean", ValueType: "ActiveModel::Type::Boolean"},
		},
	}
	sessionModel := snapshot.Model{
		Name: "Session", TableName: "sessions", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "user_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
		},
		Associations: []snapshot.Association{{Name: "user", Macro: "belongs_to", ClassName: "User", ForeignKey: "user_id"}},
	}
	snap := &snapshot.Snapshot{
		Models:          []snapshot.Model{userModel, sessionModel},
		CurrentContexts: []snapshot.CurrentContext{{Name: "Current", Attribute: "session", Delegates: []string{"user"}}},
	}
	a := &authPlan{
		context: snap.CurrentContexts[0],
		query:   &queryPlan{Model: &snap.Models[1], Param: "session_id", Columns: snap.Models[1].Columns[:1]},
	}
	if !a.lowerContextGuard(vm, snap, guard) || len(a.guards) != 1 || len(a.guards[0].terms) != 1 {
		t.Fatalf("expected boolean Current.user&.system? guard to lower, got %+v", a.guards)
	}
	if a.guards[0].terms[0].boolField != "identity.User.System" {
		t.Fatalf("unexpected boolField %q", a.guards[0].terms[0].boolField)
	}
}

func TestSlugOrIDContextCallback(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	setOrg := compiledTestMethod(t, vm, `
		class OrgsCtxController
			def set_organization
				org_param = (request.path_parameters[:shortcode] || params[:id]).to_s.downcase
				@organization = Organization.find_by("LOWER(shortcode) = :s", s: org_param) ||
					(Organization.find_by(id: org_param) if org_param =~ /\A\d+\z/)
				raise ActiveRecord::RecordNotFound unless @organization
				Current.organization ||= @organization
			end
		end
	`, "OrgsCtxController", "set_organization")
	setOrg.TopLevelConstants = true

	orgModel := snapshot.Model{
		Name: "Organization", TableName: "organizations", Adapter: "postgresql", PrimaryKey: "id",
		NativeRead: true, NativeFindBy: true, NativeLookup: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "shortcode", Type: "string", ValueType: "ActiveModel::Type::String"},
		},
	}
	snap := &snapshot.Snapshot{
		App:             snapshot.AppConfig{NativeQueryParams: true},
		Models:          []snapshot.Model{orgModel},
		CurrentContexts: []snapshot.CurrentContext{{Name: "Current", Attribute: "organization"}},
	}
	a := &authPlan{
		context: snapshot.CurrentContext{Name: "Current", Attribute: "session"},
		query:   &queryPlan{Model: &snapshot.Model{Name: "Session", Adapter: "postgresql"}},
	}
	attr, ok := a.lowerSlugOrIDContextCallback(vm, snap, setOrg, []string{"id"})
	if !ok || attr != "Current.organization" {
		t.Fatalf("expected Current.organization lookup, got ok=%v attr=%q", ok, attr)
	}
	if len(a.lookups) != 1 || a.lookups[0].ivar != "@organization" || !a.lookups[0].query.UniqueLookup {
		t.Fatalf("unexpected lookups: %+v", a.lookups)
	}
	paths, ok := pathParameters(a, &queryPlan{})
	if !ok || len(paths) != 1 || paths[0].name != "id" || paths[0].typ != "string" {
		t.Fatalf("expected string path parameter for slug/id, got ok=%v paths=%+v", ok, paths)
	}
}
