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
