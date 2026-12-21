package codegen

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestLowerAuthenticatedPollAndFusion(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	resume := compiledTestMethod(t, vm, `
		class PollAuthController
			def require_authentication
				return if resume_session
				redirect_to "/login"
			end
			def resume_session
				Current.session ||= find_session_by_cookie
			end
			def find_session_by_cookie
				Session.find_by(id: cookies.signed[:session_id])
			end
			def poll
				stats = Current.user.notifications.pluck(Arel.sql("COUNT(*), COALESCE(MAX(id), 0)")).first
				count = stats ? stats[0].to_i : 0
				max_id = stats ? stats[1].to_i : 0
				etag = %(W/"#{count}-#{max_id}")
				response.headers["Cache-Control"] = "private, no-cache"
				if stale?(etag: etag, public: false)
					render json: { unread: count > 0, count: count, last_id: max_id }
				end
			end
		end
	`, "PollAuthController", "resume_session")
	reqAuth := compiledTestMethod(t, vm, "", "PollAuthController", "require_authentication")
	findCookie := compiledTestMethod(t, vm, "", "PollAuthController", "find_session_by_cookie")
	pollAction := compiledTestMethod(t, vm, "", "PollAuthController", "poll")
	reqAuth.TopLevelConstants = true
	resume.TopLevelConstants = true
	findCookie.TopLevelConstants = true
	pollAction.TopLevelConstants = true

	userModel := snapshot.Model{
		Name: "User", TableName: "users", SingularKey: "user", Adapter: "postgresql", PrimaryKey: "id", NativeRead: true,
		Columns: []snapshot.Column{{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"}},
		Associations: []snapshot.Association{
			{Name: "notifications", Macro: "has_many", ClassName: "Notification", ForeignKey: "recipent_id", NativeCollection: true},
		},
	}
	sessionModel := snapshot.Model{
		Name: "Session", TableName: "sessions", SingularKey: "session", Adapter: "postgresql", PrimaryKey: "id",
		NativeRead: true, NativeFindBy: true,
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "user_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
		},
		Associations: []snapshot.Association{
			{Name: "user", Macro: "belongs_to", ClassName: "User", ForeignKey: "user_id"},
		},
	}
	notifModel := snapshot.Model{
		Name: "Notification", TableName: "notifications", SingularKey: "notification", Adapter: "postgresql", PrimaryKey: "id",
		Columns: []snapshot.Column{
			{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
			{Name: "recipent_id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
		},
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "PollApp", ModuleName: "PollApp", Environment: "production", DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"ducien.com"}, SessionCookieName: "_poll_session",
			NativeSession: true, NativeSignedCookies: true, TurboDefaultSigner: true, DefaultSecurityHeader: true,
		},
		Middleware:      []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		CurrentContexts: []snapshot.CurrentContext{{Name: "Current", Attribute: "session", Delegates: []string{"user"}}},
		Models:          []snapshot.Model{userModel, sessionModel, notifModel},
		Controllers: []snapshot.Controller{
			{
				Name: "PollAuthController", Path: "notifications", Layout: "application",
				NativeView: true, NativeSessionAccess: true, NativeCookieAccess: true,
				Actions: []snapshot.Method{pollAction},
				Methods: []snapshot.Method{reqAuth, resume, findCookie},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "require_authentication", Method: &reqAuth},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/n/poll(.:format)", Controller: "notifications", Action: "poll", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
	}

	queries, _, _ := BuildSpecs(snap)
	if len(queries) != 2 {
		var rep CompilationReport
		_, _ = generateRoutes(snap, "main", &rep)
		t.Fatalf("expected 2 QuerySpecs (Session + Notification aggregate), got %d: %+v (report=%+v)", len(queries), queries, rep.Routes)
	}
	snap.Queries = map[string]snapshot.CapturedQuery{}
	for _, spec := range queries {
		switch spec.Model {
		case "Session":
			snap.Queries[spec.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT "sessions"."id", "users"."id" FROM "sessions" LEFT JOIN "users" AS "ibis_join0" ON "sessions"."user_id" = "ibis_join0"."id" WHERE "sessions"."id" = $1`,
				Binds: []snapshot.CapturedBind{{Input: intPtr(-1)}},
			}
		case "Notification":
			if spec.Aggregate != pollAggregateExpr {
				t.Fatalf("expected Aggregate=%q, got %q", pollAggregateExpr, spec.Aggregate)
			}
			snap.Queries[spec.Key] = snapshot.CapturedQuery{
				SQL:   `SELECT COUNT(*), COALESCE(MAX(id), 0) FROM "notifications" WHERE "notifications"."read_at" IS NULL AND "notifications"."recipent_id" = $1`,
				Binds: []snapshot.CapturedBind{{Input: intPtr(0)}},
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
	if report.Native != 1 || !report.Routes[0].FusedContext || report.Routes[0].DatabaseRoundTrips != 1 {
		t.Fatalf("expected 1 fused native poll route, got %+v", report.Routes)
	}
	code := string(src)
	for _, want := range []string{
		`PollRequest(r)`,
		`PollLoad(r.Context(), db, identityID)`,
		`WritePollJSON(w, r, etag, "no-cache", count, maxID, started)`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("expected %q in generated code:\n%s", want, code)
		}
	}
}
