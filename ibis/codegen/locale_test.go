package codegen

import (
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestLowerLocaleCallback(t *testing.T) {
	snap := &snapshot.Snapshot{
		App: snapshot.AppConfig{
			NativeLocale: true, NativeQueryParams: true, NativeStringHelpers: true,
			DefaultLocale: "en", AvailableLocales: []string{"fr", "en"},
		},
		ResolvedTranslations: map[string]map[string]snapshot.CapturedTranslation{
			"en": {"catalog.title": {Value: "Catalog"}},
		},
	}
	symbols := []string{"I18n", "params", "locale", "presence", "default_locale", "locale="}
	code := []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpSSEND), 4, 1, 0,
		byte(pure.OpLOADSYM), 5, 2,
		byte(pure.OpGETIDX), 4,
		byte(pure.OpSEND0), 4, 3,
		byte(pure.OpJMPIF), 4, 0, 6,
		byte(pure.OpGETCONST), 4, 0,
		byte(pure.OpSEND0), 4, 4,
		byte(pure.OpMOVE), 2, 4,
		byte(pure.OpSEND), 3, 5, 1,
		byte(pure.OpRETURN), 2,
	}
	vm := pure.MrbOpen()
	defer vm.Close()
	method := relationMethod(t, "set_locale", symbols, code)
	method.TopLevelConstants = true
	plan := lowerLocaleCallback(vm, snap, nil, method, nil)
	if plan == nil || plan.param != "locale" || plan.staticDefault {
		t.Fatalf("incorrect locale plan: %#v", plan)
	}
	plan.translation(snap, "catalog.title", false)
	if locales := plan.supportedLocales(); len(locales) != 1 || locales[0] != "en" {
		t.Fatalf("missing translation should exclude locale: %v", locales)
	}
	code[22] = 5
	method = relationMethod(t, "set_locale", symbols, code)
	method.TopLevelConstants = true
	if lowerLocaleCallback(vm, snap, nil, method, nil) != nil {
		t.Fatal("accepted unexpected branch target")
	}
	method = relationMethod(t, "reset_locale", symbols, []byte{
		byte(pure.OpENTER), 0, 0, 0,
		byte(pure.OpGETCONST), 3, 0,
		byte(pure.OpGETCONST), 4, 0,
		byte(pure.OpSEND0), 4, 4,
		byte(pure.OpMOVE), 2, 4,
		byte(pure.OpSEND), 3, 5, 1,
		byte(pure.OpRETURN), 2,
	})
	method.TopLevelConstants = true
	if plan := lowerLocaleCallback(vm, snap, nil, method, nil); plan == nil || !plan.staticDefault {
		t.Fatalf("incorrect default locale plan: %#v", plan)
	}

	// Composite callback: sets I18n.locale = ... with Current.user.try(:lang) fallback (auth == nil)
	// followed by trailing context lookup on :shortcode.
	comp := compiledTestMethod(t, vm, `
		class CompositeLocaleCtrl
			def set_locale_and_current_project
				requested = params[:locale].to_s.presence
				I18n.locale = if requested && %w[en sr].include?(requested)
					requested
				else
					Current.user.try(:lang).presence || I18n.default_locale
				end
				request.path_parameters[:shortcode]
			end
		end
	`, "CompositeLocaleCtrl", "set_locale_and_current_project")
	comp.TopLevelConstants = true
	if plan := lowerLocaleCallback(vm, snap, nil, comp, []string{"locale"}); plan == nil || plan.param != "locale" {
		t.Fatalf("expected composite locale callback to lower on [locale], got %#v", plan)
	}
	if plan := lowerLocaleCallback(vm, snap, nil, comp, []string{"shortcode"}); plan != nil {
		t.Fatalf("expected composite locale callback to reject when shortcode is required, got %#v", plan)
	}

	// Reject composite callback when trailing code writes @ivar or calls redirect_to.
	badComp := compiledTestMethod(t, vm, `
		class BadCompositeLocaleCtrl
			def set_locale_bad
				I18n.locale = params[:locale].presence || I18n.default_locale
				@branding = nil
			end
		end
	`, "BadCompositeLocaleCtrl", "set_locale_bad")
	badComp.TopLevelConstants = true
	if plan := lowerLocaleCallback(vm, snap, nil, badComp, []string{"locale"}); plan != nil {
		t.Fatalf("expected composite locale callback writing @ivar to be rejected, got %#v", plan)
	}
}

func TestSymbolI18nWithDefaultOption(t *testing.T) {
	c := &pageCompiler{
		snap: &snapshot.Snapshot{
			App: snapshot.AppConfig{NativeI18n: true, DefaultLocale: "en"},
			I18n: map[string]map[string]string{
				"en": {"known_key": "Known Translation"},
			},
		},
	}
	got, ok := c.value(`t(:user_approvals, default: "User Approvals")`)
	if !ok || got != `"User Approvals"` {
		t.Fatalf("t(:user_approvals, default: ...) = (%q, %v)", got, ok)
	}
	got2, ok2 := c.value(`t(:known_key, default: "Fallback")`)
	if !ok2 || got2 != `"Known Translation"` {
		t.Fatalf("t(:known_key, default: ...) = (%q, %v)", got2, ok2)
	}
}

func TestLocaleTenantContextLookup(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	requireAuth := compiledTestMethod(t, vm, `
		class TenantLocaleCtrl
			def require_authentication
				resume_session || request_authentication
			end
		end
	`, "TenantLocaleCtrl", "require_authentication")
	resumeSession := compiledTestMethod(t, vm, `
		class TenantLocaleCtrl
			def resume_session
				Current.session ||= find_session_by_cookie
			end
		end
	`, "TenantLocaleCtrl", "resume_session")
	findSession := compiledTestMethod(t, vm, `
		class TenantLocaleCtrl
			def find_session_by_cookie
				Session.find_by(id: cookies.signed[:session_id])
			end
		end
	`, "TenantLocaleCtrl", "find_session_by_cookie")
	setLocale := compiledTestMethod(t, vm, `
		class TenantLocaleCtrl
			def set_locale_and_current_project
				requested_locale = params[:locale].to_s.presence
				I18n.locale = if requested_locale && %w[en sr].include?(requested_locale)
					requested_locale
				else
					Current.user.try(:lang).presence || I18n.default_locale
				end
				nickname = request.path_parameters[:nickname] || request.path_parameters[:project_nickname]
				if nickname.present?
					slug = "#{request.path_parameters[:shortcode]}/#{nickname}".downcase
					Current.project = Project.eager_load(:organization).find_by(slug: slug)
					Current.organization = Current.project&.organization
				elsif request.path_parameters[:shortcode].present?
					Current.organization = Organization.find_by("LOWER(shortcode) = :s", s: request.path_parameters[:shortcode].to_s.downcase)
				end
			end
		end
	`, "TenantLocaleCtrl", "set_locale_and_current_project")
	emptyAction := compiledTestMethod(t, vm, `
		class TenantLocaleCtrl
			def dashboard
			end
		end
	`, "TenantLocaleCtrl", "dashboard")

	for _, m := range []*snapshot.Method{&requireAuth, &resumeSession, &findSession, &setLocale, &emptyAction} {
		m.TopLevelConstants = true
	}

	userModel := snapshot.Model{
		Name: "User", TableName: "users", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeTry: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "lang", Type: "string", Nullable: true, ValueType: "ActiveModel::Type::String"},
		},
	}
	sessionModel := snapshot.Model{
		Name: "Session", TableName: "sessions", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeFindBy: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "user_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
		},
		Associations: []snapshot.Association{{Name: "user", Macro: "belongs_to", ClassName: "User", ForeignKey: "user_id"}},
	}
	orgModel := snapshot.Model{
		Name: "Organization", TableName: "organizations", Adapter: "postgresql", PrimaryKey: "id",
		NativeRead: true, NativeFindBy: true, NativeLookup: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "name", Type: "string", ValueType: "ActiveModel::Type::String"},
			{Name: "shortcode", Type: "string", ValueType: "ActiveModel::Type::String"},
		},
	}
	projModel := snapshot.Model{
		Name: "Project", TableName: "projects", Adapter: "postgresql", PrimaryKey: "id",
		NativeRead: true, NativeFindBy: true, NativeLookup: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "organization_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "name", Type: "string", ValueType: "ActiveModel::Type::String"},
			{Name: "slug", Type: "string", ValueType: "ActiveModel::Type::String"},
		},
		Associations: []snapshot.Association{{Name: "organization", Macro: "belongs_to", ClassName: "Organization", ForeignKey: "organization_id"}},
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "TenantApp", ModuleName: "TenantApp", Environment: "production",
			DefaultLocale: "en", AvailableLocales: []string{"en", "sr"},
			NativeLocale: true, NativeQueryParams: true, NativePathParams: true,
			NativeStringHelpers: true, NativeStringDowncase: true,
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"example.test"}, SessionCookieName: "_t_session",
			NativeSession: true, NativeSignedCookies: true, SignedCookieSalt: "signed cookie",
			SignedCookieDigest: "SHA256", TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		CurrentContexts: []snapshot.CurrentContext{
			{Name: "Current", Attribute: "session", Delegates: []string{"user"}},
			{Name: "Current", Attribute: "project"},
			{Name: "Current", Attribute: "organization"},
		},
		Models: []snapshot.Model{userModel, sessionModel, orgModel, projModel},
		Controllers: []snapshot.Controller{
			{
				Name: "DashboardController", Path: "dashboard", Layout: "application", NativeView: true,
				NativeCookieAccess: true, NativeSessionAccess: true,
				Actions: []snapshot.Method{emptyAction},
				Methods: []snapshot.Method{resumeSession, findSession},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "require_authentication", Method: &requireAuth},
					{Kind: "before", Filter: "set_locale_and_current_project", Method: &setLocale},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/:shortcode/:project_nickname/dashboard(.:format)", RequiredParts: []string{"shortcode", "project_nickname"}, Controller: "dashboard", Action: "dashboard", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			{Verb: "GET", Pattern: "/:shortcode(.:format)", RequiredParts: []string{"shortcode"}, Controller: "dashboard", Action: "dashboard", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><body><%= yield %></body></html>"},
			{Path: "dashboard/dashboard.html.erb", Source: "<h1><%= Current.organization.name %></h1>"},
		},
	}

	queries, _, _ := BuildSpecs(snap)
	snap.Queries = map[string]snapshot.CapturedQuery{}
	for _, q := range queries {
		switch q.Model {
		case "Session":
			idx := -1
			snap.Queries[q.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT "sessions"."id", "sessions"."user_id", "ibis_join0"."id", "ibis_join0"."lang" FROM "sessions" LEFT JOIN "users" AS "ibis_join0" ON "sessions"."user_id" = "ibis_join0"."id" WHERE "sessions"."id" = $1 LIMIT 1`,
				Binds: []snapshot.CapturedBind{{Input: &idx}},
			}
		case "Project":
			i0 := 0
			snap.Queries[q.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT "projects"."id", "ibis_join0"."id", "ibis_join0"."name" FROM "projects" LEFT JOIN "organizations" AS "ibis_join0" ON "projects"."organization_id" = "ibis_join0"."id" WHERE "projects"."slug" = $1 LIMIT $2`,
				Binds: []snapshot.CapturedBind{{Input: &i0}, {Value: []byte("2")}},
			}
		case "Organization":
			i0 := 0
			snap.Queries[q.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT "organizations"."id", "organizations"."name" FROM "organizations" WHERE (LOWER("organizations"."shortcode") = $1) LIMIT $2`,
				Binds: []snapshot.CapturedBind{{Input: &i0}, {Value: []byte("2")}},
			}
		}
	}

	var report CompilationReport
	src, err := generateRoutes(snap, "main", &report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	if report.Native != 2 || len(report.Routes) != 2 {
		t.Fatalf("expected 2 native tenant routes, got %+v", report.Routes)
	}
	for i, r := range report.Routes {
		if !r.FusedContext || r.DatabaseRoundTrips != 1 {
			t.Fatalf("route %d expected 1-RTT fused context, got %+v", i, r)
		}
	}
	code := string(src)
	for _, want := range []string{
		`strings.ToLower(params.Get("shortcode") + "/" + params.Get("project_nickname"))`,
		`strings.ToLower(params.Get("shortcode"))`,
		`SegmentConstraint{Param: "shortcode"`,
		`SegmentConstraint{Param: "project_nickname"`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("expected %q in generated code:\n%s", want, code)
		}
	}
}
