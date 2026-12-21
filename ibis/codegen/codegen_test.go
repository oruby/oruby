package codegen

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestGenerateValidGo(t *testing.T) {
	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "Blog", ModuleName: "Blog", DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"example.test"}, SessionCookieName: "_blog_session",
		},
		Models: []snapshot.Model{
			{
				Name:      "Article",
				TableName: "articles",
				Columns: []snapshot.Column{
					{Name: "id", Type: "integer", Nullable: false},
					{Name: "title", Type: "string", Nullable: false},
				},
			},
		},
		Routes: []snapshot.Route{{Verb: "GET", Pattern: "/articles", Controller: "articles", Action: "index"}},
		Views: []snapshot.View{
			{Path: "articles/static.html.erb", Source: "<h1>Articles</h1>"},
			{Path: "articles/index.html.erb", Source: "<%= render @articles %>"},
		},
		I18n: snapshot.I18nMap{
			"en": {"privacy_policy": "Privacy Policy"},
			"sr": {"notifications": "Notifikacije"},
		},
	}

	outDir := t.TempDir()
	if err := Generate(snap, outDir, "main"); err != nil {
		t.Fatalf("Generate: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(outDir, "ibis-compilation.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report CompilationReport
	if err := json.Unmarshal(data, &report); err != nil || report.Native != 0 || len(report.Routes) != 1 || report.Routes[0].Reason == "" {
		t.Fatalf("unexpected compilation report: %+v, %v", report, err)
	}
	fset := token.NewFileSet()
	for _, name := range []string{"ibis_models_gen.go", "ibis_i18n_gen.go", "ibis_views_gen.go", "ibis_routes_gen.go"} {
		p := filepath.Join(outDir, name)
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if name == "ibis_models_gen.go" && !strings.Contains(string(src), "type IbisArticle struct") {
			t.Fatalf("article model missing from generated code")
		}
		if name == "ibis_views_gen.go" {
			if !strings.Contains(string(src), "IbisViewArticlesStaticHtmlErb") || strings.Contains(string(src), "IbisViewArticlesIndexHtmlErb") {
				t.Fatalf("unexpected generated templates:\n%s", src)
			}
		}
		if _, err := parser.ParseFile(fset, p, src, parser.AllErrors); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
	}
}

func TestHostPolicyAndCSPCodegen(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()
	emptyAction := compiledTestMethod(t, vm, `class HostCSPPagesController; def about; end; end`, "HostCSPPagesController", "about")

	baseSnap := func() *snapshot.Snapshot {
		return &snapshot.Snapshot{
			Version: 1,
			App: snapshot.AppConfig{
				Name: "App", ModuleName: "App", DefaultLocale: "en",
				Environment: "production", RailsVersion: "8.1.4.1",
			},
			Security: snapshot.SecurityConfig{
				AllowedHosts:          []string{"ducien.com"},
				AllowedHostPatterns:   []string{`.*\.trycloudflare\.com`},
				AllowedHostCIDRs:      []string{"10.0.0.0/8"},
				HostPatterns:          true, // mixed with Proc
				SessionCookieName:     "_app_session",
				EncryptedCookieSalt:   "authenticated encrypted cookie",
				KeyIterations:         1000,
				DefaultSecurityHeader: true,
				NativeSession:         true,
				TurboDefaultSigner:    true,
				CSPHeaderName:         "Content-Security-Policy",
				CSPHeaderValue:        "default-src 'self'; script-src 'self' 'nonce-__IBIS_CSP_NONCE__'",
				CSPNonce:              true,
			},
			Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
			Routes: []snapshot.Route{
				{Verb: "GET", Pattern: "/about", Controller: "pages", Action: "about", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			},
			Controllers: []snapshot.Controller{
				{
					Name: "PagesController", Path: "pages", Layout: "application", NativeView: true,
					Actions: []snapshot.Method{emptyAction},
				},
			},
			Views: []snapshot.View{
				{Path: "layouts/application.html.erb", Source: "<%= csp_meta_tag %><%= yield %>"},
				{Path: "pages/about.html.erb", Source: "<h1>About</h1>"},
			},
		}
	}

	snap := baseSnap()
	code, err := GenerateRoutes(snap, "main")
	if err != nil {
		t.Fatalf("GenerateRoutes: %v", err)
	}
	src := string(code)
	for _, want := range []string{
		`hostPolicy := ibishttp.NewHostPolicy(hosts,`,
		`!hostPolicy.Allows(r)`,
		`ibishttp.WriteCSPHeader(w, "Content-Security-Policy", "default-src 'self'; script-src 'self' 'nonce-__IBIS_CSP_NONCE__'", tokens)`,
		`view.WriteCSPMetaTag(w, tokens.CSPNonce())`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("generated code missing %q\n%s", want, src)
		}
	}

	// Dynamic-only host patterns (no static hosts/patterns/CIDRs) must fall back globally.
	dynHosts := baseSnap()
	dynHosts.Security.AllowedHosts = nil
	dynHosts.Security.AllowedHostPatterns = nil
	dynHosts.Security.AllowedHostCIDRs = nil
	if reason := unsupportedApplication(dynHosts); reason != "dynamic host authorization patterns" {
		t.Fatalf("expected dynamic host fallback, got %q", reason)
	}

	// Dynamic CSP (e.g. nonce_auto or Proc) must fall back globally.
	dynCSP := baseSnap()
	dynCSP.Security.CSPDynamic = true
	if reason := unsupportedApplication(dynCSP); reason != "custom content security policy" {
		t.Fatalf("expected dynamic CSP fallback, got %q", reason)
	}
}

func TestNegativeLookaheadFormatAndCustomDefaultURLOptions(t *testing.T) {
	rawShortcode := `(?-mix:(?!(?i)(privacy|terms|about|api)\z)[A-Za-z][A-Za-z0-9\-]{1,54}[A-Za-z0-9])`
	allow, exclude, ok := parseConstraintRegex(rawShortcode)
	if !ok || allow == "" || exclude == "" {
		t.Fatalf("parseConstraintRegex failed: ok=%v allow=%q exclude=%q", ok, allow, exclude)
	}
	if !strings.Contains(exclude, "(?i)") {
		t.Fatalf("expected case-insensitive exclude regex, got %q", exclude)
	}

	vm := pure.MrbOpen()
	defer vm.Close()
	emptyAction := compiledTestMethod(t, vm, `class LandingPagesController; def about; end; def plans; end; end`, "LandingPagesController", "about")
	plansAction := compiledTestMethod(t, vm, `class LandingPagesController; def about; end; def plans; end; end`, "LandingPagesController", "plans")

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "App", ModuleName: "App", DefaultLocale: "en",
			Environment: "production", RailsVersion: "8.1.4.1",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts:          []string{"ducien.com"},
			SessionCookieName:     "_app_session",
			EncryptedCookieSalt:   "authenticated encrypted cookie",
			KeyIterations:         1000,
			DefaultSecurityHeader: true,
			NativeSession:         true,
			TurboDefaultSigner:    true,
		},
		Middleware: []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		Controllers: []snapshot.Controller{
			{
				Name: "LandingPagesController", Path: "landing_pages", Layout: "application",
				NativeView: true, CustomDefaultURLOptions: true,
				Actions: []snapshot.Method{emptyAction, plansAction},
			},
		},
		Routes: []snapshot.Route{
			{
				Verb: "GET", Pattern: "/:shortcode/about(.:format)",
				RequiredParts:  []string{"shortcode"},
				Requirements:   map[string]string{"shortcode": rawShortcode},
				RedirectTarget: "/orgs/%{shortcode}", RedirectStatus: 301,
			},
			{
				Verb: "GET", Pattern: "/about(.:format)", Controller: "landing_pages", Action: "about",
				Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher",
			},
			{
				Verb: "GET", Pattern: "/plans(.:format)", Controller: "landing_pages", Action: "plans",
				Defaults:     map[string]string{"format": "json"},
				Requirements: map[string]string{"format": "json"},
				Endpoint:     "ActionDispatch::Routing::RouteSet::Dispatcher",
			},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<%= yield %>"},
			{Path: "landing_pages/about.html.erb", Source: "<h1>About</h1>"},
		},
	}

	var report CompilationReport
	code, err := generateRoutes(snap, "main", &report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	src := string(code)
	if !strings.Contains(src, "Exclude: regexp.MustCompile(") {
		t.Fatalf("expected Exclude constraint in generated code:\n%s", src)
	}
	// /plans requires format: json; HTML variant must be rejected with "route requires non-HTML format: json",
	// not "unsupported route requirement: format".
	for _, row := range report.Routes {
		if row.Pattern == "/plans(.:format)" && row.Reason != "route requires non-HTML format: json" {
			t.Fatalf("unexpected /plans reason: %q", row.Reason)
		}
	}
}

func TestLayoutsOptionalResumeAndCachedJSON(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	// 1. Proc layout + Method layout + GET-false Proc callback + Optional resume_session + Cached JSON
	aboutAction := compiledTestMethod(t, vm, `class LayoutTestController; def about; end; def plans; response.headers["Cache-Control"] = "public, max-age=3600"; render json: []; end; end`, "LayoutTestController", "about")
	plansAction := compiledTestMethod(t, vm, `class LayoutTestController; def about; end; def plans; response.headers["Cache-Control"] = "public, max-age=3600"; render json: []; end; end`, "LayoutTestController", "plans")

	chooseLayout := compiledTestMethod(t, vm, `class LayoutTestController; def action_name; ""; end; def choose_layout; if action_name == "contact"; "landing"; else; "public_page"; end; end; end`, "LayoutTestController", "choose_layout")
	resumeSession := compiledTestMethod(t, vm, `class LayoutTestController; def resume_session; find_session_by_cookie; end; end`, "LayoutTestController", "resume_session")
	findByCookie := compiledTestMethod(t, vm, `class LayoutTestController; def cookies; self; end; def signed; self; end; def [](k); nil; end; def find_session_by_cookie; cookies.signed[:session_id]; end; end`, "LayoutTestController", "find_session_by_cookie")
	findByCookie.TopLevelConstants = true
	resumeSession.TopLevelConstants = true

	// Compile layout & callback procs via compiledTestMethod for clean RITE capture
	layoutProcMethod := compiledTestMethod(t, vm, `class LayoutProcHolder; def layout; request.format.jsonapi? ? false : nil; end; def post_only; is_api? && request.post?; end; end`, "LayoutProcHolder", "layout")
	postOnlyMethod := compiledTestMethod(t, vm, `class LayoutProcHolder; def layout; request.format.jsonapi? ? false : nil; end; def post_only; is_api? && request.post?; end; end`, "LayoutProcHolder", "post_only")

	ctrlProc := &snapshot.Controller{
		Name: "ProcCtrl", Path: "proc_ctrl", DefaultLayout: "application", LayoutProc: &layoutProcMethod,
		NativeView: true, NativeCookieAccess: true,
		Methods: []snapshot.Method{resumeSession, findByCookie},
		Actions: []snapshot.Method{aboutAction, plansAction},
		Callbacks: []snapshot.Callback{
			{Kind: "before", Filter: "resume_session", Method: &resumeSession},
			{Kind: "around", Filter: "handle_idempotency_key", Conditional: true, DynamicCondition: true, IfProcs: []snapshot.Method{postOnlyMethod}},
		},
	}
	if layout, browserOnly := resolveControllerLayout(vm, ctrlProc, "about", false); layout != "application" || !browserOnly {
		t.Fatalf("Proc layout = (%q, %v), want (\"application\", true)", layout, browserOnly)
	}
	if !procConditionAlwaysFalseOnGET(vm, postOnlyMethod) {
		t.Fatal("expected post_only proc to be always false on GET")
	}

	ctrlMethod := &snapshot.Controller{
		Name: "MethodCtrl", Path: "method_ctrl", DefaultLayout: "application", LayoutMethod: "choose_layout",
		NativeView: true, Methods: []snapshot.Method{chooseLayout},
	}
	if layout, _ := resolveControllerLayout(vm, ctrlMethod, "about", false); layout != "public_page" {
		t.Fatalf("Method layout(about) = %q, want public_page", layout)
	}
	if layout, _ := resolveControllerLayout(vm, ctrlMethod, "contact", false); layout != "landing" {
		t.Fatalf("Method layout(contact) = %q, want landing", layout)
	}

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "App", ModuleName: "App", DefaultLocale: "en",
			Environment: "production", RailsVersion: "8.1.4.1",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts:          []string{"ducien.com"},
			SessionCookieName:     "_app_session",
			EncryptedCookieSalt:   "authenticated encrypted cookie",
			KeyIterations:         1000,
			DefaultSecurityHeader: true,
			NativeSession:         true,
			NativeSignedCookies:   true,
			TurboDefaultSigner:    true,
		},
		Middleware:  []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		Controllers: []snapshot.Controller{*ctrlProc},
		Routes: []snapshot.Route{
			{Verb: "GET", Pattern: "/about(.:format)", Controller: "proc_ctrl", Action: "about", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			{Verb: "GET", Pattern: "/plans(.:format)", Controller: "proc_ctrl", Action: "plans", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
		Views: []snapshot.View{
			{Path: "layouts/application.html.erb", Source: "<%= yield %>"},
			{Path: "proc_ctrl/about.html.erb", Source: "<h1>About</h1>"},
		},
	}

	var report CompilationReport
	code, err := generateRoutes(snap, "main", &report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	src := string(code)
	for _, want := range []string{
		`ibishttp.HasCookie(r, "session_id")`,
		`ibishttp.NewPublicResponseCache(256)`,
		`3600*time.Second`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("generated code missing %q\n%s", want, src)
		}
	}
	if report.Native != 2 {
		t.Fatalf("expected 2 native routes, got %d (%+v)", report.Native, report.Routes)
	}
}

func TestCachedHTMLRouteCodegen(t *testing.T) {
	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name: "App", ModuleName: "App", DefaultLocale: "en",
			Environment: "production", RailsVersion: "8.1.4.1",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts: []string{"ducien.com"}, SessionCookieName: "_app_session",
			EncryptedCookieSalt: "authenticated encrypted cookie", KeyIterations: 1000,
			DefaultSecurityHeader: true, NativeSession: true, TurboDefaultSigner: true,
		},
		Middleware:  []string{"Rack::ETag", "Rack::ConditionalGet", "ActionDispatch::Session::CookieStore", "ActionDispatch::RequestId"},
		CacheRoutes: []string{"/:locale/privacy=120"},
		Routes: []snapshot.Route{
			{
				Verb: "GET", Pattern: "/:locale/privacy(.:format)", Controller: "public_pages", Action: "privacy",
				RequiredParts: []string{"locale"},
				Endpoint:      "ActionDispatch::Routing::RouteSet::Dispatcher",
			},
		},
	}

	var report CompilationReport
	code, err := generateRoutes(snap, "main", &report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	src := string(code)
	for _, want := range []string{
		`ibishttp.NewAnonymousHTMLCache(256)`,
		`120*time.Second`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("generated code missing %q:\n%s", want, src)
		}
	}
	if report.Native != 1 || report.Routes[0].FastPathKind != "cached_html" {
		t.Fatalf("expected 1 cached_html native route, got %+v", report.Routes)
	}
	if !strings.Contains(src, `ibishttp.SetBuildInfo(ibishttp.BuildInfo{IbisVersion:`) {
		t.Fatalf("expected SetBuildInfo in generated code:\n%s", src)
	}
	if !strings.Contains(src, `ibishttp.ApplyCustomRoutes(ibishttp.CustomContext{`) {
		t.Fatalf("expected ApplyCustomRoutes in generated code:\n%s", src)
	}

	// Unsupported snapshot schema version must fail cleanly.
	bad := *snap
	bad.Version = 99
	if reason := unsupportedApplication(&bad); !strings.Contains(reason, "unsupported snapshot schema version: 99") {
		t.Fatalf("expected schema version error, got %q", reason)
	}
}

func TestCollectionSizeInERB(t *testing.T) {
	c := &pageCompiler{
		snap: &snapshot.Snapshot{},
		vars: map[string]binding{
			"@posts": {goExpr: "records", collection: true},
		},
	}
	for _, expr := range []string{"@posts.size", "@posts.length", "@posts.count"} {
		got, ok := c.value(expr)
		if !ok || got != "strconv.Itoa(len(records))" {
			t.Fatalf("%s = (%q, %v), want strconv.Itoa(len(records))", expr, got, ok)
		}
	}
}
