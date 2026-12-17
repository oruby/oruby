package codegen

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
)

func TestGenerateValidGo(t *testing.T) {
	snap := &snapshot.Snapshot{
		Version: 1,
		App: snapshot.AppConfig{
			Name:              "Ducien.com",
			ModuleName:        "Tal",
			DefaultLocale:     "sr",
			BrandName:         "Ducien",
			BrandThemeDay:     "winter",
			BrandThemeNight:   "night",
			BrandSupportEmail: "features@ducien.com",
			BrandRoadmapURL:   "/ducien/ducien/folders/roadmap",
		},
		Security: snapshot.SecurityConfig{
			AllowedHosts:      []string{"ducien.com"},
			SessionCookieName: "_tal_session",
		},
		Models: []snapshot.Model{
			{
				Name:      "User",
				TableName: "users",
				Columns: []snapshot.Column{
					{Name: "id", Type: "integer", Nullable: false},
					{Name: "email", Type: "string", Nullable: false},
				},
			},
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

	fset := token.NewFileSet()
	for _, name := range []string{"ibis_models_gen.go", "ibis_i18n_gen.go", "ibis_views_gen.go", "ibis_routes_gen.go"} {
		p := filepath.Join(outDir, name)
		src, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if _, err := parser.ParseFile(fset, p, src, parser.AllErrors); err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
	}
}
