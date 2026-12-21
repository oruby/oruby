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
