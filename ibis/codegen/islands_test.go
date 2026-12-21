package codegen

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestRubyIslandHelperLowering(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	emptyAction := compiledTestMethod(t, vm, `
		class IslandPagesController
			def home
			end
			def req_page
			end
		end
	`, "IslandPagesController", "home")
	reqAction := emptyAction
	reqAction.Name = "req_page"

	badgeHelper := compiledTestMethod(t, vm, `
		class IslandPagesHelper
			def status_badge(flag)
				if flag
					"ok"
				else
					"no"
				end
			end
			def active_nav(target)
				request.path == target ? "active" : ""
			end
		end
	`, "IslandPagesHelper", "status_badge")

	reqHelper := compiledTestMethod(t, vm, `
		class IslandPagesReqHelper
			def active_nav(target)
				request.path == target ? "active" : ""
			end
		end
	`, "IslandPagesReqHelper", "active_nav")

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name:          "IslandApp",
			ModuleName:    "IslandApp",
			Environment:   "production",
			DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts:          []string{"example.test"},
			SessionCookieName:     "_island_session",
			NativeSession:         true,
			TurboDefaultSigner:    true,
			DefaultSecurityHeader: true,
		},
		Middleware: []string{
			"Rack::ETag",
			"Rack::ConditionalGet",
			"ActionDispatch::Session::CookieStore",
			"ActionDispatch::RequestId",
		},
		Controllers: []snapshot.Controller{
			{
				Name:       "PagesController",
				Path:       "pages",
				Layout:     "application",
				NativeView: true,
				Actions:    []snapshot.Method{emptyAction, reqAction},
				Helpers:    []snapshot.Method{badgeHelper, reqHelper},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/home", Controller: "pages", Action: "home", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			{Verb: "GET", Pattern: "/req", Controller: "pages", Action: "req_page", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><body><%= yield %></body></html>"},
			{Path: "pages/home.html.erb", Source: `<div><%= status_badge(true) %></div>`},
			{Path: "pages/req_page.html.erb", Source: `<div><%= active_nav("/req") %></div>`},
		},
	}

	report := &CompilationReport{}
	src, err := generateRoutes(snap, "main", report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "ibis_routes_gen.go", src, parser.AllErrors); err != nil {
		t.Fatalf("generated Go does not parse: %v\n%s", err, src)
	}

	if report.Native != 1 || len(report.Routes) != 2 {
		t.Fatalf("unexpected report: %+v", report)
	}
	homeDecision, reqDecision := report.Routes[0], report.Routes[1]
	if !homeDecision.Native || len(homeDecision.RubyIslands) != 1 || homeDecision.RubyIslands[0] != "status_badge" {
		t.Fatalf("expected /home native with status_badge island, got %+v", homeDecision)
	}
	if reqDecision.Native || reqDecision.Reason == "" {
		t.Fatalf("expected /req to fall back to Rails, got %+v", reqDecision)
	}

	code := string(src)
	for _, want := range []string{
		`ibisruby "github.com/oruby/oruby/ibis/ruby"`,
		`bridge := ibisruby.NewBridgeFromFallback(fallback)`,
		`bridge.RenderHelperHTML(ctx, "PagesController", "status_badge", true)`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("generated code missing %q:\n%s", want, code)
		}
	}
}

func TestRubyIslandPartialAndPolicyCallbacks(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	emptyAction := compiledTestMethod(t, vm, `
		class Island2PagesController
			def show
			end
		end
	`, "Island2PagesController", "show")

	policyMethod := compiledTestMethod(t, vm, `
		class Island2Policy
			def feature_ready?
				true
			end
		end
	`, "Island2Policy", "feature_ready?")

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name:          "IslandApp2",
			ModuleName:    "IslandApp2",
			Environment:   "production",
			DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts:          []string{"example.test"},
			SessionCookieName:     "_island2_session",
			NativeSession:         true,
			TurboDefaultSigner:    true,
			DefaultSecurityHeader: true,
		},
		Middleware: []string{
			"Rack::ETag",
			"Rack::ConditionalGet",
			"ActionDispatch::Session::CookieStore",
			"ActionDispatch::RequestId",
		},
		Models: []snapshot.Model{
			{
				Name:        "Article",
				TableName:   "articles",
				PrimaryKey:  "id",
				NativeRead:  true,
				PartialPath: "articles/article",
				RouteKey:    "articles",
				SingularKey: "article",
				Columns: []snapshot.Column{
					{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
					{Name: "title", Type: "string", ValueType: "ActiveModel::Type::String"},
				},
			},
		},
		Controllers: []snapshot.Controller{
			{
				Name:       "PagesController",
				Path:       "pages",
				Layout:     "application",
				NativeView: true,
				Actions:    []snapshot.Method{emptyAction},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "feature_ready?", Method: &policyMethod},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/widget", Controller: "pages", Action: "show", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><body><%= yield %></body></html>"},
			{Path: "pages/show.html.erb", Source: `<div><%= render "shared/widget", label: "hi" %></div>`},
			{Path: "shared/_widget.html.erb", Source: `<%= custom_unsupported_widget(label) %>`},
		},
	}

	report := &CompilationReport{}
	src, err := generateRoutes(snap, "main", report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "ibis_routes_gen.go", src, parser.AllErrors); err != nil {
		t.Fatalf("generated Go does not parse: %v\n%s", err, src)
	}
	if report.Native != 1 || len(report.Routes) != 1 {
		s := AnalyzeMethod(vm, policyMethod)
		t.Fatalf("unexpected report: %+v (policy summary=%+v, ops=%+v)", report, s, s.CFG.Ops)
	}
	d := report.Routes[0]
	if !d.Native || len(d.RubyIslands) != 1 || d.RubyIslands[0] != "partial:shared/widget" {
		t.Fatalf("expected partial island, got %+v", d)
	}
	if len(d.PolicyIslands) != 1 || d.PolicyIslands[0] != "feature_ready?" {
		t.Fatalf("expected policy island, got %+v", d)
	}
	code := string(src)
	for _, want := range []string{
		`bridge.EvalPolicy(r.Context(), "PagesController", "feature_ready?")`,
		`bridge.RenderPartialHTML(ctx, "PagesController", "shared/widget"`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("generated code missing %q:\n%s", want, code)
		}
	}
}

func TestTier1UnsetCurrentAndTier2HostGuard(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	emptyAction := compiledTestMethod(t, vm, `class HostGuardPagesController; def index; end; end`, "HostGuardPagesController", "index")
	unsetGuard := compiledTestMethod(t, vm, `
		class HostGuardPagesController
			def enforce_subscription_expiration_access
				return unless Current.project && Current.organization
				respond_to { |f| f.html { head :forbidden } }
			end
		end
	`, "HostGuardPagesController", "enforce_subscription_expiration_access")
	unsetProc := compiledTestMethod(t, vm, `
		class HostGuardPagesController
			def api_token_present_proc
				Current.api_token.present?
			end
		end
	`, "HostGuardPagesController", "api_token_present_proc")
	hostGuard := compiledTestMethod(t, vm, `
		class HostGuardPagesController
			def enforce_custom_domain_subscription
				b = Branding.find_by_host(request.host)
				return unless b&.restricted?
				redirect_to "/hold"
			end
		end
	`, "HostGuardPagesController", "enforce_custom_domain_subscription")
	badHostGuard := compiledTestMethod(t, vm, `
		class HostGuardPagesController
			def bad_guard
				@x = request.host
				params[:id]
			end
		end
	`, "HostGuardPagesController", "bad_guard")

	if !isUnsetCurrentGuard(vm, unsetGuard, map[string]bool{}) {
		t.Fatal("expected unset Current.project guard to be proved no-op")
	}
	if isUnsetCurrentGuard(vm, unsetGuard, map[string]bool{"Current.project": true}) {
		t.Fatal("expected guard to NOT be skipped when Current.project is set")
	}
	if !procConditionFalseOnUnsetCurrent(vm, unsetProc, map[string]bool{}) {
		t.Fatal("expected Current.api_token.present? proc to be proved false when unset")
	}
	if !isHostOnlyGuardCallback(vm, hostGuard) {
		t.Fatal("expected host-only guard callback to qualify for EvalHostGuard")
	}
	if isHostOnlyGuardCallback(vm, badHostGuard) {
		t.Fatal("expected callback writing @ivar / reading params to be rejected")
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "HostApp", ModuleName: "HostApp", Environment: "production", DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"ducien.com"}, SessionCookieName: "_host_session",
			NativeSession: true, TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		Controllers: []snapshot.Controller{
			{
				Name: "HostGuardPagesController", Path: "pages", Layout: "application", NativeView: true,
				Actions: []snapshot.Method{emptyAction},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "enforce_custom_domain_subscription", Method: &hostGuard},
					{Kind: "before", Filter: "enforce_subscription_expiration_access", Method: &unsetGuard},
					{Kind: "before", Filter: "enforce_api", Conditional: true, DynamicCondition: true, IfProcs: []snapshot.Method{unsetProc}},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/home", Controller: "pages", Action: "index", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><%= yield %></html>"},
			{Path: "pages/index.html.erb", Source: "<h1>Home</h1>"},
		},
	}

	var report CompilationReport
	src, err := generateRoutes(snap, "main", &report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	if report.Native != 1 || len(report.Routes) != 1 {
		t.Fatalf("expected 1 native route, got %+v", report.Routes)
	}
	if !strings.Contains(string(src), `bridge.EvalHostGuard(r.Context(), "HostGuardPagesController", "enforce_custom_domain_subscription", r.Host, 10*time.Second)`) {
		t.Fatalf("expected EvalHostGuard call in generated code:\n%s", src)
	}
}

func TestHostContextIslandLowering(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	emptyAction := compiledTestMethod(t, vm, `
		class BrandingPagesController
			def about
			end
		end
	`, "BrandingPagesController", "about")

	ctxCallback := compiledTestMethod(t, vm, `
		class BrandingPagesController
			def set_branding_context
				@branding = current_branding
				@brand_title = @branding.name
			end
		end
	`, "BrandingPagesController", "set_branding_context")

	badCallback := compiledTestMethod(t, vm, `
		class BrandingPagesController
			def bad_ctx
				@x = params[:x]
			end
		end
	`, "BrandingPagesController", "bad_ctx")

	ivars, ok := extractHostContextCallback(vm, ctxCallback)
	if !ok || len(ivars) != 2 || ivars[0] != "@brand_title" || ivars[1] != "@branding" {
		t.Fatalf("extractHostContextCallback = (%v, %v)", ivars, ok)
	}
	if _, badOK := extractHostContextCallback(vm, badCallback); badOK {
		t.Fatal("expected callback reading params to be rejected")
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "BrandApp", ModuleName: "BrandApp", Environment: "production", DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"ducien.com"}, SessionCookieName: "_brand_session",
			NativeSession: true, TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		Controllers: []snapshot.Controller{
			{
				Name: "BrandingPagesController", Path: "public_pages", Layout: "application", NativeView: true,
				Actions: []snapshot.Method{emptyAction},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "set_branding_context", Method: &ctxCallback},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/about", Controller: "public_pages", Action: "about", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><title><%= @brand_title %></title><body><%= yield %></body></html>"},
			{Path: "public_pages/about.html.erb", Source: "<h1><%= @branding.name %></h1>"},
		},
	}

	var report CompilationReport
	src, err := generateRoutes(snap, "main", &report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "ibis_routes_gen.go", src, parser.AllErrors); err != nil {
		t.Fatalf("generated Go does not parse: %v\n%s", err, src)
	}
	if report.Native != 1 || len(report.Routes) != 1 || !containsString(report.Routes[0].RubyIslands, "host_context:set_branding_context") {
		t.Fatalf("unexpected report: %+v", report.Routes)
	}
	code := string(src)
	for _, want := range []string{
		`bridge.LoadHostContext(r.Context(), "BrandingPagesController", "set_branding_context", r.Host, []string{"@brand_title", "@branding.name"}, 10*time.Second)`,
		`hostCtx0["@branding.name"]`,
		`hostCtx0["@brand_title"]`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("expected %q in generated code:\n%s", want, code)
		}
	}
}

func TestStaticResponseHeadersLowering(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	emptyAction := compiledTestMethod(t, vm, `
		class NoCacheController
			def show
			end
		end
	`, "NoCacheController", "show")

	noCache := compiledTestMethod(t, vm, `
		class NoCacheController
			def set_no_cache_headers
				response.headers["Cache-Control"] = "no-cache, no-store, private, must-revalidate"
				response.headers["Pragma"] = "no-cache"
				response.headers["Expires"] = "0"
			end
		end
	`, "NoCacheController", "set_no_cache_headers")

	hdrs, ok := extractStaticResponseHeaders(vm, noCache)
	if !ok || len(hdrs) != 3 || hdrs["Pragma"] != "no-cache" || hdrs["Expires"] != "0" {
		t.Fatalf("extractStaticResponseHeaders = (%v, %v)", hdrs, ok)
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "NoCacheApp", ModuleName: "NoCacheApp", Environment: "production", DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"example.test"}, SessionCookieName: "_nc_session",
			NativeSession: true, TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		Controllers: []snapshot.Controller{
			{
				Name: "NoCacheController", Path: "sessions", Layout: "application", NativeView: true,
				Actions: []snapshot.Method{emptyAction},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "set_no_cache_headers", Method: &noCache},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/u/session", Controller: "sessions", Action: "show", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><body><%= yield %></body></html>"},
			{Path: "sessions/show.html.erb", Source: "<h1>Session</h1>"},
		},
	}

	var report CompilationReport
	src, err := generateRoutes(snap, "main", &report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "ibis_routes_gen.go", src, parser.AllErrors); err != nil {
		t.Fatalf("generated Go does not parse: %v\n%s", err, src)
	}
	if report.Native != 1 {
		t.Fatalf("expected 1 native route, got %+v", report.Routes)
	}
	code := string(src)
	for _, want := range []string{
		`w.Header().Set("Cache-Control", "no-cache, no-store, private, must-revalidate")`,
		`w.Header().Set("Expires", "0")`,
		`w.Header().Set("Pragma", "no-cache")`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("expected %q in generated code:\n%s", want, code)
		}
	}
}

func TestCanCanCanAbilityIslandAndSlugOrIDLookup(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	resumeAction := compiledTestMethod(t, vm, `
		class AbilityOrgsController
			def require_authentication
				resume_session || request_authentication
			end
		end
	`, "AbilityOrgsController", "require_authentication")
	resumeSession := compiledTestMethod(t, vm, `
		class AbilityOrgsController
			def resume_session
				Current.session ||= find_session_by_cookie
			end
		end
	`, "AbilityOrgsController", "resume_session")
	findSession := compiledTestMethod(t, vm, `
		class AbilityOrgsController
			def find_session_by_cookie
				Session.find_by(id: cookies.signed[:session_id])
			end
		end
	`, "AbilityOrgsController", "find_session_by_cookie")
	setOrg := compiledTestMethod(t, vm, `
		class AbilityOrgsController
			def set_organization
				org_param = (request.path_parameters[:shortcode] || params[:id]).to_s.downcase
				@organization = Organization.find_by("LOWER(shortcode) = :s", s: org_param) ||
					(Organization.find_by(id: org_param) if org_param =~ /\A\d+\z/)
				raise ActiveRecord::RecordNotFound unless @organization
				Current.organization ||= @organization
			end
		end
	`, "AbilityOrgsController", "set_organization")
	membersAction := compiledTestMethod(t, vm, `
		class AbilityOrgsController
			def members
				authorize! :manage, @organization
			end
		end
	`, "AbilityOrgsController", "members")

	for _, m := range []*snapshot.Method{&resumeAction, &resumeSession, &findSession, &setOrg, &membersAction} {
		m.TopLevelConstants = true
	}

	userModel := snapshot.Model{
		Name: "User", TableName: "users", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "name", Type: "string", ValueType: "ActiveModel::Type::String"},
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
		NativeRelationMethods: []string{"where", "limit"},
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "name", Type: "string", ValueType: "ActiveModel::Type::String"},
			{Name: "shortcode", Type: "string", ValueType: "ActiveModel::Type::String"},
		},
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "AbilityApp", ModuleName: "AbilityApp", Environment: "production", DefaultLocale: "en",
			NativeQueryParams: true, NativePathParams: true, NativeStringHelpers: true, NativeStringDowncase: true,
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"example.test"}, SessionCookieName: "_ab_session",
			NativeSession: true, NativeSignedCookies: true, SignedCookieSalt: "signed cookie",
			SignedCookieDigest: "SHA256", TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		CurrentContexts: []snapshot.CurrentContext{
			{Name: "Current", Attribute: "session", Delegates: []string{"user"}},
			{Name: "Current", Attribute: "organization"},
		},
		Models: []snapshot.Model{userModel, sessionModel, orgModel},
		Controllers: []snapshot.Controller{
			{
				Name: "OrganizationsController", Path: "organizations", Layout: "application", NativeView: true,
				NativeCookieAccess: true, NativeSessionAccess: true,
				Actions: []snapshot.Method{membersAction},
				Methods: []snapshot.Method{resumeSession, findSession},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "require_authentication", Method: &resumeAction},
					{Kind: "before", Filter: "set_organization", Method: &setOrg, Only: []string{"members"}},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/o/:id/members(.:format)", RequiredParts: []string{"id"}, Controller: "organizations", Action: "members", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><body><%= yield %></body></html>"},
			{Path: "organizations/members.html.erb", Source: "<h1><%= @organization.name %></h1>"},
		},
	}

	queries, _, _ := BuildSpecs(snap)
	snap.Queries = map[string]snapshot.CapturedQuery{}
	for _, q := range queries {
		switch q.Model {
		case "Session":
			idx := -1
			snap.Queries[q.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT "sessions"."id", "sessions"."user_id", "ibis_join0"."id" FROM "sessions" LEFT JOIN "users" AS "ibis_join0" ON "sessions"."user_id" = "ibis_join0"."id" WHERE "sessions"."id" = $1 LIMIT 1`,
				Binds: []snapshot.CapturedBind{{Input: &idx}},
			}
		case "Organization":
			i0, i1 := 0, 1
			snap.Queries[q.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT "organizations"."id", "organizations"."name" FROM "organizations" WHERE (LOWER("organizations"."shortcode") = $1 OR "organizations"."id" = $2) LIMIT $3`,
				Binds: []snapshot.CapturedBind{{Input: &i0}, {Input: &i1}, {Value: []byte("2")}},
			}
		}
	}

	var report CompilationReport
	src, err := generateRoutes(snap, "main", &report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "ibis_routes_gen.go", src, parser.AllErrors); err != nil {
		t.Fatalf("generated Go does not parse: %v\n%s", err, src)
	}
	if report.Native != 1 || len(report.Routes) != 1 {
		t.Fatalf("expected 1 native route, got %+v", report.Routes)
	}
	code := string(src)
	for _, want := range []string{
		`bridge.InvalidateAbilityCache()`,
		`bridge.EvalAbilityCached(r.Context(), "OrganizationsController", "manage", identity.User.ID, "Organization", context0.ID, 10*time.Second)`,
		`ibisPage0FusedLoad(r.Context(), db, identityID, context0Input0, context0Input1)`,
		`strings.ToLower(params.Get("id"))`,
		`strconv.ParseInt(params.Get("id"), 10, 64)`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("expected %q in generated code:\n%s", want, code)
		}
	}
}

func TestCurrentHelperAliasContextGuard(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	currentProjectMethod := compiledTestMethod(t, vm, `
		class AccGuardCtrl
			def current_project
				@project || Current.project
			end
		end
	`, "AccGuardCtrl", "current_project")
	currentProjectMethod.TopLevelConstants = true

	reqAccounting := compiledTestMethod(t, vm, `
		class AccGuardCtrl
			def require_accounting_active!
				return if current_project&.accounting_active?
				head :forbidden
			end
		end
	`, "AccGuardCtrl", "require_accounting_active!")
	reqAccounting.TopLevelConstants = true

	ctrl := &snapshot.Controller{
		Name:    "AccountingController",
		Methods: []snapshot.Method{currentProjectMethod},
	}
	if resolveCurrentHelperAlias(vm, ctrl, "current_project") != "Current.project" {
		t.Fatalf("expected Current.project alias, got %q", resolveCurrentHelperAlias(vm, ctrl, "current_project"))
	}
	if !isCurrentContextGuardCallback(vm, ctrl, reqAccounting, map[string]bool{"Current.project": true}) {
		t.Fatal("expected require_accounting_active! to qualify as Current context guard when Current.project is set")
	}
	if isCurrentContextGuardCallback(vm, ctrl, reqAccounting, map[string]bool{}) {
		t.Fatal("expected require_accounting_active! to be rejected when Current.project is not set")
	}
}
