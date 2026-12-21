package codegen

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestRansackUnfilteredIndexAndRespondFor(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	requireAuth := compiledTestMethod(t, vm, `
		class RansackNotificationsController
			def require_authentication
				resume_session || request_authentication
			end
		end
	`, "RansackNotificationsController", "require_authentication")
	resumeSession := compiledTestMethod(t, vm, `
		class RansackNotificationsController
			def resume_session
				Current.session ||= find_session_by_cookie
			end
		end
	`, "RansackNotificationsController", "resume_session")
	findSession := compiledTestMethod(t, vm, `
		class RansackNotificationsController
			def find_session_by_cookie
				Session.find_by(id: cookies.signed[:session_id])
			end
		end
	`, "RansackNotificationsController", "find_session_by_cookie")
	indexAction := compiledTestMethod(t, vm, `
		class RansackNotificationsController
			def index
				base = Current.user.notifications.full
				@q = params[:q].present? ? base.ransack(params[:q]) : base.ransack
				@notifications = @q.result.includes(:user)
				@notifications = @notifications.where(read_at: nil) if params[:read] == "unread"
				@notifications = @notifications.where.not(read_at: nil) if params[:read] == "read"
				@notifications = @notifications
					.order(date: :desc, id: :desc)
					.page(params_page)
					.per(params[:per_page] || 12)
				respond_for @notifications
			end
		end
	`, "RansackNotificationsController", "index")
	fullScope := compiledTestMethod(t, vm, `
		class Notification
			def full
				unscope(where: :read_at)
			end
		end
	`, "Notification", "full")
	defaultScope := compiledTestMethod(t, vm, `
		class Notification
			def default_scope
				where(read_at: nil)
			end
		end
	`, "Notification", "default_scope")

	for _, m := range []*snapshot.Method{&requireAuth, &resumeSession, &findSession, &indexAction} {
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
		Name: "Notification", TableName: "notifications", Adapter: "postgresql", PrimaryKey: "id",
		NativeScopedRead: true, DefaultScopes: []snapshot.Method{defaultScope},
		NativeScopes:          []snapshot.Method{fullScope},
		NativeRelationMethods: []string{"all", "unscope", "where", "order", "limit", "offset", "where_not"},
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "recipent_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "user_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "description", Type: "string", ValueType: "ActiveModel::Type::String"},
			{Name: "date", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "read_at", Type: "integer", Nullable: true, ValueType: "ActiveModel::Type::Integer"},
		},
		Associations: []snapshot.Association{
			{Name: "user", Macro: "belongs_to", ClassName: "User", ForeignKey: "user_id"},
		},
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "RansackApp", ModuleName: "RansackApp", Environment: "production", DefaultLocale: "en",
			NativeQueryParams: true, NativeQueryPresence: true, NativeStringHelpers: true,
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"example.test"}, SessionCookieName: "_rs_session",
			NativeSession: true, NativeSignedCookies: true, SignedCookieSalt: "signed cookie",
			SignedCookieDigest: "SHA256", TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		CurrentContexts: []snapshot.CurrentContext{
			{Name: "Current", Attribute: "session", Delegates: []string{"user"}},
		},
		Models: []snapshot.Model{userModel, sessionModel, notifModel},
		Controllers: []snapshot.Controller{
			{
				Name: "NotificationsController", Path: "notifications", Layout: "application", NativeView: true,
				NativeCookieAccess: true, NativeSessionAccess: true,
				Actions: []snapshot.Method{indexAction},
				Methods: []snapshot.Method{resumeSession, findSession},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "require_authentication", Method: &requireAuth},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/u/notifications(.:format)", Controller: "notifications", Action: "index", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><body><%= yield %></body></html>"},
			{Path: "notifications/index.html.erb", Source: "<% @notifications.each do |n| %><div><%= n.description %></div><% end %>"},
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
		case "Notification":
			i0, i1 := 0, 1
			snap.Queries[q.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT "notifications"."id", "notifications"."description", "notifications"."date", "ibis_join0"."id" FROM "notifications" LEFT JOIN "users" AS "ibis_join0" ON "notifications"."user_id" = "ibis_join0"."id" WHERE "notifications"."recipent_id" = $1 ORDER BY "notifications"."date" DESC, "notifications"."id" DESC LIMIT $2 OFFSET $3`,
				Binds: []snapshot.CapturedBind{{Input: &i0}, {Value: []byte("12")}, {Input: &i1}},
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
	if !report.Routes[0].FusedContext || report.Routes[0].DatabaseRoundTrips != 1 {
		t.Fatalf("expected 1-RTT fused context, got %+v", report.Routes[0])
	}
	code := string(src)
	for _, want := range []string{
		`ibishttp.QueryValuesWithOptional(r, []string(nil), []string{"page"})`,
		`ibisPage0FusedLoad(r.Context(), db, identityID, input1)`,
		`QueryInteger(rawPage, true)`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("expected %q in generated code:\n%s", want, code)
		}
	}
}

func TestRansackRespondToHTML(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	indexAction := compiledTestMethod(t, vm, `
		class RansackPostsController
			def index
				@q = Post.ransack(params[:q])
				@posts = @q.result.order(created_at: :desc, id: :desc).page(params[:page]).per(10)
				respond_to do |format|
					format.html
				end
			end
		end
	`, "RansackPostsController", "index")
	indexAction.TopLevelConstants = true

	postModel := snapshot.Model{
		Name: "Post", TableName: "posts", Adapter: "sqlite3", PrimaryKey: "id", NativeRead: true,
		NativeRelationMethods: []string{"all", "order", "limit", "offset"},
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "title", Type: "string", ValueType: "ActiveModel::Type::String"},
			{Name: "created_at", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
		},
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "PostsApp", ModuleName: "PostsApp", Environment: "production", DefaultLocale: "en",
			NativeQueryParams: true,
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"example.test"}, SessionCookieName: "_p_session",
			NativeSession: true, TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		Models:     []snapshot.Model{postModel},
		Controllers: []snapshot.Controller{
			{
				Name: "PostsController", Path: "posts", Layout: "application", NativeView: true,
				Actions: []snapshot.Method{indexAction},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/posts(.:format)", Controller: "posts", Action: "index", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><body><%= yield %></body></html>"},
			{Path: "posts/index.html.erb", Source: "<% @posts.each do |p| %><div><%= p.title %></div><% end %>"},
		},
	}

	queries, _, _ := BuildSpecs(snap)
	snap.Queries = map[string]snapshot.CapturedQuery{}
	for _, q := range queries {
		if q.Model == "Post" {
			i0 := 0
			snap.Queries[q.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT "posts"."id", "posts"."title", "posts"."created_at" FROM "posts" ORDER BY "posts"."created_at" DESC, "posts"."id" DESC LIMIT ? OFFSET ?`,
				Binds: []snapshot.CapturedBind{{Value: []byte("10")}, {Input: &i0}},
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
	if report.Native != 1 {
		t.Fatalf("expected 1 native route, got %+v", report.Routes)
	}
}
