package codegen

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestERBFragmentCacheLowering(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	emptyAction := compiledTestMethod(t, vm, `
		class CachePagesController
			def show
			end
		end
	`, "CachePagesController", "show")

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name:          "CacheApp",
			ModuleName:    "CacheApp",
			Environment:   "production",
			DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts:          []string{"example.test"},
			SessionCookieName:     "_cache_session",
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
				Actions:    []snapshot.Method{emptyAction},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/cached", Controller: "pages", Action: "show", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><body><%= yield %></body></html>"},
			{Path: "pages/show.html.erb", Source: `<% cache ["v1", "header"] do %><h1>Hi</h1><% end %>`},
		},
	}

	report := &CompilationReport{}
	src, err := generateRoutes(snap, "main", report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	if report.Native != 1 || len(report.Routes) != 1 || !report.Routes[0].Native {
		t.Fatalf("unexpected report: %+v", report)
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, "ibis_routes_gen.go", src, parser.AllErrors); err != nil {
		t.Fatalf("generated Go does not parse: %v\n%s", err, src)
	}
	code := string(src)
	if !strings.Contains(code, `view.RenderCached(body, view.CacheKey("pages", "v1", "header"), 0, func(body *bytes.Buffer)`) {
		t.Fatalf("expected view.RenderCached in generated code:\n%s", code)
	}
}
