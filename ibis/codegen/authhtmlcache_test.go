package codegen

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestAuthCachedHTMLLoweringNotificationsAndOrgs(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	requireAuth := compiledTestMethod(t, vm, `
		class AuthCacheCtrl
			def require_authentication
				resume_session || request_authentication
			end
		end
	`, "AuthCacheCtrl", "require_authentication")
	resumeSession := compiledTestMethod(t, vm, `
		class AuthCacheCtrl
			def resume_session
				Current.session ||= find_session_by_cookie
			end
		end
	`, "AuthCacheCtrl", "resume_session")
	findSession := compiledTestMethod(t, vm, `
		class AuthCacheCtrl
			def find_session_by_cookie
				Session.find_by(id: cookies.signed[:session_id])
			end
		end
	`, "AuthCacheCtrl", "find_session_by_cookie")
	setOrg := compiledTestMethod(t, vm, `
		class AuthCacheCtrl
			def set_organization
				org_param = (request.path_parameters[:shortcode] || params[:id]).to_s.downcase
				@organization = Organization.find_by("LOWER(shortcode) = :s", s: org_param) ||
					(Organization.find_by(id: org_param) if org_param =~ /\A\d+\z/)
				raise ActiveRecord::RecordNotFound unless @organization
				Current.organization ||= @organization
			end
		end
	`, "AuthCacheCtrl", "set_organization")
	notifIndex := compiledTestMethod(t, vm, `
		class AuthCacheCtrl
			def index
				base = Current.user.notifications.full
				@q = params[:q].present? ? base.ransack(params[:q]) : base.ransack
				@notifications = @q.result.includes(:user, :project).order(date: :desc, id: :desc).page(params_page).per(12)
				respond_for @notifications
			end
		end
	`, "AuthCacheCtrl", "index")
	orgProjects := compiledTestMethod(t, vm, `
		class AuthCacheCtrl
			def projects
				authorize! :manage, @organization
				load_org_details(@organization)
			end
		end
	`, "AuthCacheCtrl", "projects")

	for _, m := range []*snapshot.Method{&requireAuth, &resumeSession, &findSession, &setOrg, &notifIndex, &orgProjects} {
		m.TopLevelConstants = true
	}

	userModel := snapshot.Model{
		Name: "User", TableName: "users", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "name", Type: "string", ValueType: "ActiveModel::Type::String"},
		},
		Associations: []snapshot.Association{
			{Name: "notifications", Macro: "has_many", ClassName: "Notification", ForeignKey: "recipent_id", NativeCollection: true},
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
	notifModel := snapshot.Model{
		Name: "Notification", TableName: "notifications", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "recipent_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "updated_at", Type: "datetime"},
		},
	}
	orgModel := snapshot.Model{
		Name: "Organization", TableName: "organizations", Adapter: "postgresql", PrimaryKey: "id",
		NativeRead: true, NativeFindBy: true, NativeLookup: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "shortcode", Type: "string", ValueType: "ActiveModel::Type::String"},
			{Name: "updated_at", Type: "datetime"},
		},
	}
	projModel := snapshot.Model{
		Name: "Project", TableName: "projects", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "organization_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "updated_at", Type: "datetime"},
		},
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "AuthCacheApp", ModuleName: "AuthCacheApp", Environment: "production", DefaultLocale: "en",
			NativeQueryParams: true, NativePathParams: true, NativeStringHelpers: true, NativeStringDowncase: true,
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"example.test"}, SessionCookieName: "_ac_session",
			NativeSession: true, NativeSignedCookies: true, SignedCookieSalt: "signed cookie",
			SignedCookieDigest: "SHA256", TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		CurrentContexts: []snapshot.CurrentContext{
			{Name: "Current", Attribute: "session", Delegates: []string{"user"}},
			{Name: "Current", Attribute: "organization"},
		},
		Models: []snapshot.Model{userModel, sessionModel, notifModel, orgModel, projModel},
		Controllers: []snapshot.Controller{
			{
				Name: "NotificationsController", Path: "notifications", Layout: "application", NativeView: true,
				NativeCookieAccess: true, NativeSessionAccess: true,
				Actions: []snapshot.Method{notifIndex},
				Methods: []snapshot.Method{resumeSession, findSession},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "require_authentication", Method: &requireAuth},
				},
			},
			{
				Name: "OrganizationsController", Path: "organizations", Layout: "application", NativeView: true,
				NativeCookieAccess: true, NativeSessionAccess: true,
				Actions: []snapshot.Method{orgProjects},
				Methods: []snapshot.Method{resumeSession, findSession},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "require_authentication", Method: &requireAuth},
					{Kind: "before", Filter: "set_organization", Method: &setOrg, Only: []string{"projects"}},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/u/notifications(.:format)", Controller: "notifications", Action: "index", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			{Verb: "GET", Pattern: "/o/:id/projects(.:format)", RequiredParts: []string{"id"}, Controller: "organizations", Action: "projects", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><%= vite_client_tag %><%= yield %></html>"},
			{Path: "notifications/index.html.erb", Source: "<ul></ul>"},
			{Path: "organizations/projects.html.erb", Source: "<% content_for :title_extra do %>x<% end %>"},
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
				SQL:   `SELECT "organizations"."id" FROM "organizations" WHERE (LOWER("organizations"."shortcode") = $1 OR "organizations"."id" = $2) LIMIT $3`,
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
	if report.Native != 2 || len(report.Routes) != 2 {
		t.Fatalf("expected 2 native auth_cached_html routes, got %+v", report.Routes)
	}
	for i, r := range report.Routes {
		if r.FastPathKind != "auth_cached_html" || !r.FusedContext || r.DatabaseRoundTrips != 1 {
			t.Fatalf("route %d unexpected report: %+v", i, r)
		}
	}
	code := string(src)
	for _, want := range []string{
		`ibishttp.NewAuthenticatedHTMLCache(512)`,
		`ibishttp.InvalidateAllAuthHTMLCaches()`,
		`\"notifications\" WHERE \"recipent_id\"`,
		`\"projects\" WHERE \"organization_id\"`,
		`\"organizations\" WHERE \"id\"`,
		`bridge.EvalAbilityCached(r.Context(), "OrganizationsController", "manage", identity.User.ID, "Organization", context0.ID, 10*time.Second)`,
		`AuthCache.Serve(w, r, cookie, tokens, fallback, cacheKey, 60*time.Second, started)`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("expected %q in generated code:\n%s", want, code)
		}
	}
}

func TestTenantRouteAuthCachedHTMLWithContextGuard(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	requireAuth := compiledTestMethod(t, vm, `
		class TenantGuardCtrl
			def require_authentication
				resume_session || request_authentication
			end
		end
	`, "TenantGuardCtrl", "require_authentication")
	resumeSession := compiledTestMethod(t, vm, `
		class TenantGuardCtrl
			def resume_session
				Current.session ||= find_session_by_cookie
			end
		end
	`, "TenantGuardCtrl", "resume_session")
	findSession := compiledTestMethod(t, vm, `
		class TenantGuardCtrl
			def find_session_by_cookie
				Session.find_by(id: cookies.signed[:session_id])
			end
		end
	`, "TenantGuardCtrl", "find_session_by_cookie")
	setLocale := compiledTestMethod(t, vm, `
		class TenantGuardCtrl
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
				end
			end
		end
	`, "TenantGuardCtrl", "set_locale_and_current_project")
	expGuard := compiledTestMethod(t, vm, `
		class TenantGuardCtrl
			def enforce_subscription_expiration_access
				return unless Current.project && Current.organization
				return if Current.organization.active?
				head :forbidden
			end
		end
	`, "TenantGuardCtrl", "enforce_subscription_expiration_access")
	ticketsIndex := compiledTestMethod(t, vm, `
		class TenantGuardCtrl
			def index
				@tickets = Current.project.tickets.order(id: :desc)
				respond_for @tickets
			end
		end
	`, "TenantGuardCtrl", "index")

	for _, m := range []*snapshot.Method{&requireAuth, &resumeSession, &findSession, &setLocale, &expGuard, &ticketsIndex} {
		m.TopLevelConstants = true
	}

	userModel := snapshot.Model{
		Name: "User", TableName: "users", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeTry: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "lang", Type: "string", Nullable: true, ValueType: "ActiveModel::Type::String"},
			{Name: "updated_at", Type: "datetime"},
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
		Name: "Organization", TableName: "organizations", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "updated_at", Type: "datetime"},
		},
	}
	projModel := snapshot.Model{
		Name: "Project", TableName: "projects", Adapter: "postgresql", PrimaryKey: "id",
		NativeRead: true, NativeFindBy: true, NativeLookup: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "organization_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "slug", Type: "string", ValueType: "ActiveModel::Type::String"},
			{Name: "updated_at", Type: "datetime"},
		},
		Associations: []snapshot.Association{
			{Name: "organization", Macro: "belongs_to", ClassName: "Organization", ForeignKey: "organization_id"},
			{Name: "tickets", Macro: "has_many", ClassName: "Ticket", ForeignKey: "project_id", NativeCollection: true},
		},
	}
	ticketModel := snapshot.Model{
		Name: "Ticket", TableName: "tickets", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "project_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "updated_at", Type: "datetime"},
		},
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "TenantGuardApp", ModuleName: "TenantGuardApp", Environment: "production",
			DefaultLocale: "en", AvailableLocales: []string{"en", "sr"},
			NativeLocale: true, NativeQueryParams: true, NativePathParams: true,
			NativeStringHelpers: true, NativeStringDowncase: true,
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"example.test"}, SessionCookieName: "_tg_session",
			NativeSession: true, NativeSignedCookies: true, SignedCookieSalt: "signed cookie",
			SignedCookieDigest: "SHA256", TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		CurrentContexts: []snapshot.CurrentContext{
			{Name: "Current", Attribute: "session", Delegates: []string{"user"}},
			{Name: "Current", Attribute: "project"},
			{Name: "Current", Attribute: "organization"},
		},
		Models: []snapshot.Model{userModel, sessionModel, orgModel, projModel, ticketModel},
		Controllers: []snapshot.Controller{
			{
				Name: "TicketsController", Path: "tickets", Layout: "application", NativeView: true,
				NativeCookieAccess: true, NativeSessionAccess: true,
				Actions: []snapshot.Method{ticketsIndex},
				Methods: []snapshot.Method{resumeSession, findSession},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "require_authentication", Method: &requireAuth},
					{Kind: "before", Filter: "set_locale_and_current_project", Method: &setLocale},
					{Kind: "before", Filter: "enforce_subscription_expiration_access", Method: &expGuard},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/:shortcode/:project_nickname/tickets(.:format)", RequiredParts: []string{"shortcode", "project_nickname"}, Controller: "tickets", Action: "index", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><%= yield %></html>"},
			{Path: "tickets/index.html.erb", Source: "<ul></ul>"},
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
				SQL:   `SELECT "projects"."id", "ibis_join0"."id" FROM "projects" LEFT JOIN "organizations" AS "ibis_join0" ON "projects"."organization_id" = "ibis_join0"."id" WHERE "projects"."slug" = $1 LIMIT $2`,
				Binds: []snapshot.CapturedBind{{Input: &i0}, {Value: []byte("2")}},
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
	if report.Native != 1 || report.Routes[0].FastPathKind != "auth_cached_html" {
		t.Fatalf("expected 1 native auth_cached_html route, got %+v", report.Routes)
	}
	code := string(src)
	for _, want := range []string{
		`\"tickets\" WHERE \"project_id\"`,
		`\"users\" WHERE \"id\"`,
		`\"projects\" WHERE \"id\"`,
		`\"organizations\" WHERE \"id\"`,
		`bridge.EvalContextGuardCached(r.Context(), "TicketsController", "enforce_subscription_expiration_access", identity.User.ID, context0.ID, context0.Organization.ID, 10*time.Second)`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("expected %q in generated code:\n%s", want, code)
		}
	}
}

func TestResourceSetterAuthCachedHTML(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	setTicket := compiledTestMethod(t, vm, `
		class ResSetterCtrl
			def set_ticket
				@project = current_project
				@ticket = @project.tickets.find(params[:id])
			end
		end
	`, "ResSetterCtrl", "set_ticket")
	setTicket.TopLevelConstants = true

	snap := &snapshot.Snapshot{
		Models: []snapshot.Model{
			{
				Name: "Project", TableName: "projects", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
				Columns: []snapshot.Column{{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"}},
				Associations: []snapshot.Association{
					{Name: "tickets", Macro: "has_many", ClassName: "Ticket", ForeignKey: "project_id", NativeCollection: true},
				},
			},
			{
				Name: "Ticket", TableName: "tickets", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
				Columns: []snapshot.Column{
					{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
					{Name: "project_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
					{Name: "updated_at", Type: "datetime"},
				},
			},
		},
		CurrentContexts: []snapshot.CurrentContext{{Name: "Current", Attribute: "project"}},
	}
	auth := &authPlan{
		query: &queryPlan{Model: &snap.Models[0]},
		lookups: []contextRecord{{
			context:  snapshot.CurrentContext{Name: "Current", Attribute: "project"},
			query:    &queryPlan{Model: &snap.Models[0]},
			variable: "context0",
		}},
	}
	spec, ok := extractReadOnlyResourceSetter(vm, snap, &snapshot.Controller{Path: "tickets"}, auth, setTicket, []string{"shortcode", "project_nickname", "id"})
	if !ok || spec.tableName != "tickets" || spec.fkColumn != "project_id" || spec.paramName != "id" || spec.isSlug {
		t.Fatalf("unexpected resource setter spec: ok=%v spec=%+v", ok, spec)
	}
}

func TestIsCurrentContextIvarAlias(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	curHelper := compiledTestMethod(t, vm, `
		class SetProjectCtrl
			def current_project
				@project || Current.project
			end
		end
	`, "SetProjectCtrl", "current_project")
	curHelper.TopLevelConstants = true
	setProj := compiledTestMethod(t, vm, `
		class SetProjectCtrl
			def set_project
				@project = current_project
			end
		end
	`, "SetProjectCtrl", "set_project")
	setProj.TopLevelConstants = true
	setProjHead := compiledTestMethod(t, vm, `
		class SetProjectCtrl
			def set_project_with_head
				@project = current_project
				head :not_found unless @project
			end
		end
	`, "SetProjectCtrl", "set_project_with_head")
	setProjHead.TopLevelConstants = true

	ctrl := &snapshot.Controller{Path: "costs", Methods: []snapshot.Method{curHelper}}
	if !isCurrentContextIvarAlias(vm, ctrl, setProj, map[string]bool{"Current.project": true}) {
		t.Fatal("expected @project = current_project to be recognized")
	}
	if !isCurrentContextIvarAlias(vm, ctrl, setProjHead, map[string]bool{"Current.project": true}) {
		t.Fatal("expected @project = current_project; head :not_found unless @project to be recognized")
	}
	if isCurrentContextIvarAlias(vm, ctrl, setProj, map[string]bool{}) {
		t.Fatal("expected false when Current.project is not set")
	}

	setOrg := compiledTestMethod(t, vm, `
		class SetOrgCtrl
			def set_organization
				@organization = Current.user.owned_organizations.find_by(shortcode: request.path_parameters[:shortcode]&.downcase)
			end
		end
	`, "SetOrgCtrl", "set_organization")
	setOrg.TopLevelConstants = true
	if !isOptionalPathParamNoopSetter(vm, setOrg, nil) {
		t.Fatal("expected set_organization without :shortcode in requiredParts to be recognized as noop")
	}
	if isOptionalPathParamNoopSetter(vm, setOrg, []string{"shortcode"}) {
		t.Fatal("expected set_organization with :shortcode in requiredParts NOT to be noop")
	}
}

func TestCanCanAndAuthCachedJSONCodegen(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	requireAuth := compiledTestMethod(t, vm, `
		class MobileCtrl
			def require_authentication
				resume_session || request_authentication
			end
		end
	`, "MobileCtrl", "require_authentication")
	resumeMethod := compiledTestMethod(t, vm, `
		class MobileCtrl
			def resume_session
				Current.session ||= find_session_by_cookie
			end
		end
	`, "MobileCtrl", "resume_session")
	findSession := compiledTestMethod(t, vm, `
		class MobileCtrl
			def find_session_by_cookie
				Session.find_by(id: cookies.signed[:session_id])
			end
		end
	`, "MobileCtrl", "find_session_by_cookie")
	indexAction := compiledTestMethod(t, vm, `
		class MobileCtrl
			def index
				render json: { items: [] }
			end
		end
	`, "MobileCtrl", "index")
	pairAction := compiledTestMethod(t, vm, `
		class MobileCtrl
			def pair
				render json: { token: Current.user.generate_token_for(:mobile_pairing) }
			end
		end
	`, "MobileCtrl", "pair")
	for _, m := range []*snapshot.Method{&requireAuth, &resumeMethod, &findSession, &indexAction, &pairAction} {
		m.TopLevelConstants = true
	}

	userModel := snapshot.Model{
		Name: "User", TableName: "users", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeFindBy: true, NativeLookup: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "updated_at", Type: "datetime"},
		},
	}
	sessionModel := snapshot.Model{
		Name: "Session", TableName: "sessions", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeFindBy: true, NativeLookup: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "user_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
		},
		Associations: []snapshot.Association{
			{Name: "user", Macro: "belongs_to", ClassName: "User", ForeignKey: "user_id"},
		},
	}
	projectModel := snapshot.Model{
		Name: "Project", TableName: "projects", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true, NativeFindBy: true, NativeLookup: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
		},
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "MobileApp", ModuleName: "MobileApp", Environment: "production",
			DefaultLocale: "en", AvailableLocales: []string{"en"},
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"example.test"}, SessionCookieName: "_app_session",
			NativeSession: true, NativeSignedCookies: true, SignedCookieSalt: "signed cookie",
			SignedCookieDigest: "SHA256", TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		Models:     []snapshot.Model{userModel, sessionModel, projectModel},
		CurrentContexts: []snapshot.CurrentContext{
			{Name: "Current", Attribute: "session", Delegates: []string{"user"}},
		},
		Controllers: []snapshot.Controller{
			{
				Name: "MobileCtrl", Path: "mobile", Layout: "application", NativeView: true, NativeCookieAccess: true, NativeSessionAccess: true,
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "require_authentication", Method: &requireAuth},
					{Kind: "before", Filter: "Proc", CanCan: &snapshot.CanCanSpec{Method: "load_and_authorize_resource", Resource: "project"}},
				},
				Actions: []snapshot.Method{indexAction, pairAction},
				Methods: []snapshot.Method{resumeMethod, findSession},
			},
		},
		Routes: []snapshot.Route{
			{
				Verb: "GET", Pattern: "/w/mobile/home(.:format)",
				Controller: "mobile", Action: "index",
				Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher",
			},
			{
				Verb: "GET", Pattern: "/w/mobile/pair(.:format)",
				Controller: "mobile", Action: "pair",
				Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher",
			},
		},
	}

	queries, _, _ := BuildSpecs(snap)
	snap.Queries = map[string]snapshot.CapturedQuery{}
	for _, q := range queries {
		if q.Model == "Session" {
			idx := -1
			snap.Queries[q.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT "sessions"."id", "sessions"."user_id", "ibis_join0"."id" FROM "sessions" LEFT JOIN "users" AS "ibis_join0" ON "sessions"."user_id" = "ibis_join0"."id" WHERE "sessions"."id" = $1 LIMIT 1`,
				Binds: []snapshot.CapturedBind{{Input: &idx}},
			}
		}
	}

	rep := &CompilationReport{}
	src, err := generateRoutes(snap, "main", rep)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "ibis_routes_gen.go", src, parser.AllErrors); err != nil {
		t.Fatalf("generated Go does not parse: %v\n%s", err, src)
	}
	if rep.Native != 1 || rep.Routes[0].FastPathKind != "auth_cached_json" {
		t.Fatalf("expected 1 native auth_cached_json route, got %+v", rep.Routes)
	}
	// A per-request token must never be replayed from the cache.
	if rep.Routes[1].Native {
		t.Fatalf("expected generate_token_for action to stay on Rails, got %+v", rep.Routes[1])
	}
	code := string(src)
	for _, want := range []string{
		"NewAuthenticatedJSONCache(512)",
		`bridge.EvalAbilityCached(r.Context(), "MobileCtrl", "index", identity.User.ID, "Project", int64(0), 10*time.Second)`,
		"AuthCache.Serve(w, r, fallback, cacheKey, 60*time.Second, started)",
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("expected generated code to contain %q\n%s", want, code)
		}
	}
}
