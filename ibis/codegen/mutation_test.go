package codegen

import (
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestNativeMutationLowering(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	createAction := compiledTestMethod(t, vm, `
		class MutArticlesController
			def create
				article_params
			end
			def update
				article_params
			end
			def destroy
			end
			def article_params
				params.require(:article).permit(:title, :body)
			end
		end
	`, "MutArticlesController", "create")
	updateAction := createAction
	updateAction.Name = "update"
	destroyAction := compiledTestMethod(t, vm, `
		class MutDestroyController
			def destroy
			end
		end
	`, "MutDestroyController", "destroy")
	paramsMethod := compiledTestMethod(t, vm, `
		class MutParamsController
			def article_params
				params.require(:article).permit(:title, :body)
			end
		end
	`, "MutParamsController", "article_params")

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name:          "MutApp",
			ModuleName:    "MutApp",
			Environment:   "production",
			DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts:          []string{"example.test"},
			SessionCookieName:     "_mut_session",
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
				Adapter:     "sqlite3",
				PrimaryKey:  "id",
				NativeForm:  true,
				NativeWrite: true,
				RouteKey:    "articles",
				SingularKey: "article",
				Columns: []snapshot.Column{
					{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
					{Name: "title", Type: "string", ValueType: "ActiveModel::Type::String"},
					{Name: "body", Type: "text", ValueType: "ActiveRecord::Type::Text"},
					{Name: "created_at", Type: "datetime"},
					{Name: "updated_at", Type: "datetime"},
				},
				Validations: []snapshot.Validation{
					{Column: "title", Kind: "presence"},
					{Column: "title", Kind: "length", Min: 3, Max: 120},
				},
			},
			{
				Name:        "Comment",
				TableName:   "comments",
				Adapter:     "sqlite3",
				PrimaryKey:  "id",
				NativeForm:  true,
				NativeWrite: false,
				RouteKey:    "comments",
				SingularKey: "comment",
				Columns: []snapshot.Column{
					{Name: "id", Type: "integer", ValueType: "ActiveModel::Type::Integer"},
					{Name: "body", Type: "text", ValueType: "ActiveRecord::Type::Text"},
				},
			},
		},
		Controllers: []snapshot.Controller{
			{
				Name:       "ArticlesController",
				Path:       "articles",
				Layout:     "application",
				NativeView: true,
				Actions:    []snapshot.Method{createAction, updateAction, destroyAction},
				Methods:    []snapshot.Method{paramsMethod},
			},
			{
				Name:       "CommentsController",
				Path:       "comments",
				Layout:     "application",
				NativeView: true,
				Actions:    []snapshot.Method{destroyAction},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "POST", Pattern: "/articles(.:format)", Controller: "articles", Action: "create", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			{Verb: "PATCH", Pattern: "/articles/:id(.:format)", RequiredParts: []string{"id"}, Controller: "articles", Action: "update", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			{Verb: "DELETE", Pattern: "/articles/:id(.:format)", RequiredParts: []string{"id"}, Controller: "articles", Action: "destroy", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
			{Verb: "DELETE", Pattern: "/comments/:id(.:format)", RequiredParts: []string{"id"}, Controller: "comments", Action: "destroy", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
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
	if report.Native != 3 || len(report.Routes) != 4 {
		t.Fatalf("expected 3/4 native mutations, got %+v", report)
	}
	if report.Routes[0].FastPathKind != "mutation:create" || report.Routes[1].FastPathKind != "mutation:update" || report.Routes[2].FastPathKind != "mutation:destroy" || report.Routes[3].Native {
		t.Fatalf("unexpected mutation decisions: %+v", report.Routes)
	}

	code := string(src)
	for _, want := range []string{
		`ibisdb.OpenSQLiteReadWrite`,
		`rt.Handle("POST", "/articles"`,
		`rt.Handle("PATCH", "/articles/:id"`,
		`rt.Handle("DELETE", "/articles/:id"`,
		`ibishttp.ParseMutationForm(r, hosts)`,
		`tokens.VerifyCSRF(csrfToken, r.URL.Path, r.Method)`,
		`ibishttp.ValidateString(valTitle, true, 3, 120, []string(nil))`,
		`INSERT INTO articles (title, body, created_at, updated_at) VALUES (?, ?, ?, ?)`,
		`UPDATE articles SET title = ?, body = ?, updated_at = ? WHERE id = ?`,
		`DELETE FROM articles WHERE id = ?`,
		`view.DefaultFragmentCache.Clear()`,
		`ibishttp.WriteMutationRedirect(w, r,`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("generated code missing %q:\n%s", want, code)
		}
	}
}

func TestNativeMutationSetModelCallback(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	setArticle := relationMethod(t, "set_article",
		[]string{"Article", "params", "id", "find", "@article"},
		[]byte{
			byte(pure.OpENTER), 0, 0, 0,
			byte(pure.OpGETCONST), 1, 0,
			byte(pure.OpSSEND), 2, 1, 0,
			byte(pure.OpLOADSYM), 3, 2,
			byte(pure.OpGETIDX), 2,
			byte(pure.OpSEND), 1, 3, 1,
			byte(pure.OpSETIV), 1, 4,
			byte(pure.OpRETURN), 1,
		})
	setArticle.TopLevelConstants = true

	destroyAction := compiledTestMethod(t, vm, `
		class MutSetDestroyController
			def destroy
			end
		end
	`, "MutSetDestroyController", "destroy")

	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name:          "MutSetApp",
			ModuleName:    "MutSetApp",
			Environment:   "production",
			DefaultLocale: "en",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts:          []string{"example.test"},
			SessionCookieName:     "_mut_session",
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
				Adapter:     "sqlite3",
				PrimaryKey:  "id",
				NativeRead:  true,
				NativeForm:  true,
				NativeWrite: true,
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
				Name:       "ArticlesController",
				Path:       "articles",
				Layout:     "application",
				NativeView: true,
				Actions:    []snapshot.Method{destroyAction},
				Callbacks: []snapshot.Callback{
					{Kind: "before", Filter: "set_article", Method: &setArticle, Only: []string{"destroy"}},
				},
			},
		},
		Routes: []snapshot.Route{
			{Verb: "DELETE", Pattern: "/articles/:id(.:format)", RequiredParts: []string{"id"}, Controller: "articles", Action: "destroy", Endpoint: "ActionDispatch::Routing::RouteSet::Dispatcher"},
		},
	}

	report := &CompilationReport{}
	src, err := generateRoutes(snap, "main", report)
	if err != nil {
		t.Fatalf("generateRoutes: %v", err)
	}
	if report.Native != 1 || report.Routes[0].FastPathKind != "mutation:destroy" {
		t.Fatalf("expected native destroy with set_article callback, got %+v", report)
	}
	if !strings.Contains(string(src), "view.DefaultFragmentCache.Clear()") {
		t.Fatalf("expected cache clear in mutation handler:\n%s", src)
	}
	if !strings.Contains(string(src), "bridge.InvalidateAbilityCache()") {
		t.Fatalf("expected ability cache invalidation in mutation handler:\n%s", src)
	}
}
