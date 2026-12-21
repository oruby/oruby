package codegen

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestPhaseARoutingFastPaths(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	emptyAction := compiledTestMethod(t, vm, `
		class RoutingPagesController
			def about
			end
		end
	`, "RoutingPagesController", "about")

	localeMethod := relationMethod(t, "set_locale",
		[]string{"I18n", "params", "locale", "presence", "default_locale", "locale="},
		[]byte{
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
		})
	localeMethod.TopLevelConstants = true

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name:                "RouteApp",
			ModuleName:          "RouteApp",
			Environment:         "production",
			DefaultLocale:       "en",
			AvailableLocales:    []string{"en", "de"},
			NativeLocale:        true,
			NativeI18n:          true,
			NativeQueryParams:   true,
			NativeStringHelpers: true,
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts:          []string{"example.test"},
			SessionCookieName:     "_route_session",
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
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "set_locale", Method: &localeMethod},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/jobs", Controller: "", Action: "", Endpoint: "Sidekiq::Web"},
			{Verb: "GET", Pattern: "/up", Controller: "rails/health", Action: "show", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			{Verb: "GET", Pattern: "/old", RedirectStatus: 301, RedirectTarget: "/new", Endpoint: "ActionDispatch::Routing::Redirect"},
			{Verb: "GET", Pattern: "(/:locale)/about(.:format)", Controller: "pages", Action: "about", Defaults: map[string]string{"locale": "en"}, Constraints: map[string]string{"locale": "(?-mix:en|de)"}, Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			{Verb: "GET", Pattern: "/p/:id", RequiredParts: []string{"id"}, RedirectStatus: 302, RedirectTarget: "/posts/%{id}", Endpoint: "ActionDispatch::Routing::Redirect"},
			{Verb: "GET", Pattern: "/pcre/:slug", RequiredParts: []string{"slug"}, Controller: "pages", Action: "about", Constraints: map[string]string{"slug": "(?=foo)bar"}, Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<html><body><%= yield %></body></html>"},
			{Path: "pages/about.html.erb", Source: `<p><%= t("hello") %></p>`},
		},
		I18n: snapshot.I18nMap{
			"en": {"hello": "Hello"},
			"de": {"hello": "Hallo"},
		},
		ResolvedTranslations: map[string]map[string]snapshot.CapturedTranslation{
			"en": {"hello": {Value: "Hello"}},
			"de": {"hello": {Value: "Hallo"}},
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
	if report.Native != 4 || len(report.Routes) != 6 {
		t.Fatalf("expected 4/6 native routes, got %+v", report)
	}
	if report.Routes[0].Native || report.Routes[1].FastPathKind != "health" || report.Routes[2].FastPathKind != "redirect" || report.Routes[4].FastPathKind != "redirect" {
		t.Fatalf("unexpected fast path kinds: %+v", report.Routes[:5])
	}
	if !report.Routes[3].Native || report.Routes[5].Native {
		t.Fatalf("unexpected locale/pcre decisions: %+v %+v", report.Routes[3], report.Routes[5])
	}

	code := string(src)
	for _, want := range []string{
		`rt.HandleExact("/up"`,
		`http.Redirect(w, r, target, 301)`,
		`strings.ReplaceAll(target, "%{id}", params.Get("id"))`,
		`rt.HandlePattern("/:locale/about"`,
		`ibishttp.WithDefaultParams(`,
		`^(?:en|de)$`,
		`strings.HasPrefix(r.URL.Path, "/jobs/")`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("generated code missing %q:\n%s", want, code)
		}
	}
}

func TestRailsVersionGate(t *testing.T) {
	if !supportedRailsVersion("") || !supportedRailsVersion("7.2.2") || !supportedRailsVersion("8.1.4") {
		t.Fatal("expected Rails 7/8/empty to be supported")
	}
	if supportedRailsVersion("6.1.7") || supportedRailsVersion("9.0.0") {
		t.Fatal("expected Rails 6 and 9 to be rejected")
	}
	snap := &snapshot.Snapshot{
		App:    snapshot.AppConfig{RailsVersion: "6.1.7", Environment: "production"},
		Routes: []snapshot.Route{{Verb: "GET", Pattern: "/up", Controller: "rails/health", Action: "show"}},
	}
	report := &CompilationReport{}
	if _, err := generateRoutes(snap, "main", report); err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	if report.Native != 0 || len(report.Routes) != 1 || !strings.Contains(report.Routes[0].Reason, "unsupported Rails version") {
		t.Fatalf("expected Rails version rejection, got %+v", report)
	}
}

func TestMiddlewareProbeAndTestEnv(t *testing.T) {
	baseSnap := func() *snapshot.Snapshot {
		return &snapshot.Snapshot{
			Version: 1,
			App: snapshot.AppConfig{
				Name:        "MwApp",
				Environment: "test",
			},
			Security: snapshot.SecurityConfig{
				AllowedHosts:          []string{"example.test"},
				SessionCookieName:     "_mw_session",
				NativeSession:         true,
				TurboDefaultSigner:    true,
				DefaultSecurityHeader: true,
			},
			Middleware: []string{
				"Rack::ETag",
				"Rack::ConditionalGet",
				"ActionDispatch::Session::CookieStore",
				"ActionDispatch::RequestId",
				"ActionDispatch::Reloader",
				"OmniAuth::Builder",
			},
			MiddlewareProbes: map[string]snapshot.MiddlewareProbe{
				"OmniAuth::Builder": {PassThrough: true, ExcludePrefix: "/auth"},
			},
			Routes: []snapshot.Route{
				{Verb: "GET", Pattern: "/up", Controller: "rails/health", Action: "show", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
				{Verb: "GET", Pattern: "/auth/google", Controller: "omni_auth/sessions", Action: "create", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			},
		}
	}

	report := &CompilationReport{}
	if _, err := generateRoutes(baseSnap(), "main", report); err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	if report.Native != 1 || len(report.Routes) != 2 {
		t.Fatalf("expected 1/2 native routes, got %+v", report)
	}
	if !report.Routes[0].Native || report.Routes[1].Native || !strings.Contains(report.Routes[1].Reason, "excluded by middleware prefix: /auth") {
		t.Fatalf("unexpected probe route decisions: %+v", report.Routes)
	}

	// Mutating unknown middleware blocks lowering unless listed in MiddlewareIgnore.
	mutSnap := baseSnap()
	mutSnap.Middleware = append(mutSnap.Middleware, "Rack::Attack")
	mutSnap.MiddlewareProbes["Rack::Attack"] = snapshot.MiddlewareProbe{PassThrough: false, MutatesHeaders: true}
	repBlocked := &CompilationReport{}
	if _, err := generateRoutes(mutSnap, "main", repBlocked); err != nil {
		t.Fatalf("generateRoutes(mut): %v", err)
	}
	if repBlocked.Native != 0 || !strings.Contains(repBlocked.Routes[0].Reason, "unsupported middleware stack") {
		t.Fatalf("expected mutating middleware to block, got %+v", repBlocked)
	}

	mutSnap.MiddlewareIgnore = []string{"Rack::Attack"}
	repIgnored := &CompilationReport{}
	if _, err := generateRoutes(mutSnap, "main", repIgnored); err != nil {
		t.Fatalf("generateRoutes(ignore): %v", err)
	}
	if repIgnored.Native != 1 {
		t.Fatalf("expected ignored middleware to allow native lowering, got %+v", repIgnored)
	}
}

func TestEarlierRouteOverlapConstraintAware(t *testing.T) {
	earlier := snapshot.Route{Verb: "GET", Pattern: "/u/avatar(/:id)(.:format)", Controller: "users"}
	candidate := snapshot.Route{
		Verb:    "GET",
		Pattern: "/:shortcode/:project_nickname/tickets(.:format)",
		Constraints: map[string]string{
			"shortcode": "(?-mix:(?!(?i)(privacy|auth)\\z)[A-Za-z][A-Za-z0-9\\-]{1,54}[A-Za-z0-9])",
		},
	}
	if earlierRouteOverlap(earlier, candidate, map[string]bool{"shortcode": true, "project_nickname": true}) {
		t.Fatal("expected /u/avatar(/:id) not to overlap 3-char :shortcode constraint")
	}
	reserved := snapshot.Route{Verb: "GET", Pattern: "/auth/callback", Controller: "omni_auth/sessions"}
	if earlierRouteOverlap(reserved, candidate, map[string]bool{"shortcode": true, "project_nickname": true}) {
		t.Fatal("expected excluded /auth/callback not to overlap :shortcode constraint")
	}

	// Optional segment /u/avatar(/:id) must NOT block /u/home, /u/notifications, /u/n/poll, or /u,
	// while still overlapping /u/avatar and /u/avatar/42.
	for _, nonOverlap := range []string{"/u/home(.:format)", "/u/notifications(.:format)", "/u/n/poll(.:format)", "/u(.:format)"} {
		if earlierRouteOverlap(earlier, snapshot.Route{Verb: "GET", Pattern: nonOverlap}, nil) {
			t.Fatalf("expected %s not to overlap %s", earlier.Pattern, nonOverlap)
		}
	}
	for _, overlap := range []string{"/u/avatar(.:format)", "/u/avatar/42(.:format)"} {
		if !earlierRouteOverlap(earlier, snapshot.Route{Verb: "GET", Pattern: overlap}, nil) {
			t.Fatalf("expected %s to overlap %s", earlier.Pattern, overlap)
		}
	}
}
