package snapshot

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestGoType(t *testing.T) {
	cases := []struct {
		colType  string
		nullable bool
		want     string
	}{
		{"integer", false, "int64"},
		{"bigint", true, "sql.NullInt64"},
		{"string", false, "string"},
		{"text", true, "sql.NullString"},
		{"boolean", false, "bool"},
		{"boolean", true, "sql.NullBool"},
		{"datetime", false, "time.Time"},
		{"timestamptz", true, "sql.NullTime"},
		{"decimal", false, "float64"},
		{"numeric", true, "sql.NullFloat64"},
	}
	for _, tc := range cases {
		if got := GoType(tc.colType, tc.nullable); got != tc.want {
			t.Errorf("GoType(%q, %v) = %q, want %q", tc.colType, tc.nullable, got, tc.want)
		}
	}
}

func TestSnapshotRoundTrip(t *testing.T) {
	in := &Snapshot{
		Version: 1,
		App: AppConfig{
			Name:          "Blog",
			ModuleName:    "Blog",
			DefaultLocale: "sr",
		},
		Security: SecurityConfig{
			AllowedHosts:      []string{"example.test"},
			SessionCookieName: "_blog_session",
		},
		Models: []Model{
			{
				Name:       "User",
				TableName:  "users",
				Adapter:    "sqlite3",
				PrimaryKey: "id",
				Columns: []Column{
					{Name: "id", Type: "integer", SQLType: "bigint", Nullable: false},
					{Name: "email", Type: "string", SQLType: "character varying", Nullable: false},
				},
			},
		},
		Routes: []Route{
			{Name: "privacy", Verb: "GET", Pattern: "/:locale/privacy(.:format)", Controller: "public_pages", Action: "privacy", DynamicConstraint: true},
		},
		Controllers: []Controller{{Name: "PublicPagesController", Actions: []Method{{Name: "privacy", Owner: "PublicPagesController", Source: "app/controllers/public_pages_controller.rb", Line: 3, RITE: "AQID"}}, Callbacks: []Callback{{Kind: "before", Filter: "check_locale", Conditional: true}}}},
		I18n: I18nMap{
			"en": {"privacy_policy": "Privacy Policy"},
		},
		Views: []View{
			{Path: "public_pages/privacy.html.erb", Source: "<h1>Privacy</h1>"},
		},
	}

	p := filepath.Join(t.TempDir(), "snap.json")
	if err := WriteFile(p, in); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	out, err := ReadFile(p)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if out.App.Name != "Blog" || out.Security.SessionCookieName != "_blog_session" {
		t.Fatalf("unexpected round-trip app/security: %+v", out)
	}
	if len(out.Models) != 1 || out.Models[0].Name != "User" {
		t.Fatalf("unexpected models: %+v", out.Models)
	}
	if out.Models[0].Adapter != "sqlite3" || out.Routes[0].Pattern != "/:locale/privacy(.:format)" || !out.Routes[0].DynamicConstraint {
		t.Fatalf("unexpected database and routing metadata: %+v", out)
	}
	if len(out.Controllers) != 1 || out.Controllers[0].Actions[0].RITE != "AQID" || !out.Controllers[0].Callbacks[0].Conditional {
		t.Fatalf("unexpected controller metadata: %+v", out.Controllers)
	}
	if out.I18n["en"]["privacy_policy"] != "Privacy Policy" {
		t.Fatalf("unexpected i18n: %+v", out.I18n)
	}
	if !strings.Contains(ExtractScript, "Rails.application.eager_load!") {
		t.Fatalf("ExtractScript missing expected Ruby content")
	}
}
