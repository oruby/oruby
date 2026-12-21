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
