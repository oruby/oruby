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

func TestERBFragmentCacheExpiresIn(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	emptyAction := compiledTestMethod(t, vm, `
		class CacheTTLController
			def show
			end
		end
	`, "CacheTTLController", "show")

	makeSnap := func(erb string) *snapshot.Snapshot {
		return &snapshot.Snapshot{
			Version: 1,
			App: snapshot.AppConfig{
				Name:          "CacheTTLApp",
				ModuleName:    "CacheTTLApp",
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
				{Path: "pages/show.html.erb", Source: erb},
			},
		}
	}

	cases := []struct {
		erb  string
		want string
	}{
		{`<% cache "header", expires_in: 5.minutes do %><h1>Hi</h1><% end %>`, `view.RenderCached(body, view.CacheKey("pages", "header"), 5*time.Minute,`},
		{`<% cache ["v1", "box"], expires_in: 30.seconds do %><h1>Hi</h1><% end %>`, `view.RenderCached(body, view.CacheKey("pages", "v1", "box"), 30*time.Second,`},
		{`<% cache "daily", expires_in: 1.day do %><h1>Hi</h1><% end %>`, `view.RenderCached(body, view.CacheKey("pages", "daily"), 24*time.Hour,`},
		{`<% cache "raw", expires_in: 90 do %><h1>Hi</h1><% end %>`, `view.RenderCached(body, view.CacheKey("pages", "raw"), 90*time.Second,`},
	}

	for _, tc := range cases {
		report := &CompilationReport{}
		src, err := generateRoutes(makeSnap(tc.erb), "main", report)
		if err != nil {
			t.Fatalf("generateRoutes(%q): %v", tc.erb, err)
		}
		if report.Native != 1 {
			t.Fatalf("expected native for %q, got %+v", tc.erb, report)
		}
		if !strings.Contains(string(src), tc.want) {
			t.Fatalf("for %q missing %q in:\n%s", tc.erb, tc.want, src)
		}
	}

	// Unsupported cache option falls back to Rails.
	report := &CompilationReport{}
	if _, err := generateRoutes(makeSnap(`<% cache "x", if: true do %><h1>Hi</h1><% end %>`), "main", report); err != nil {
		t.Fatalf("generateRoutes(if:): %v", err)
	}
	if report.Native != 0 {
		t.Fatalf("expected fallback for unsupported cache option, got %+v", report)
	}
}
