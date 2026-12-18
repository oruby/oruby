package codegen

import (
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
)

func TestParseAndCompileERB(t *testing.T) {
	src := `<%# header comment %>
<title><%= t(:privacy_policy, default: "Privacy Policy") %> - <%= app_name %></title>
<%= csrf_meta_tags %>
<% if show_banner %>
  <p><%= banner_text -%></p>
<% else %>
  <a href="<%= privacy_path %>">Privacy</a>
<% end %>`

	nodes, err := ParseERB(src)
	if err != nil {
		t.Fatalf("ParseERB: %v", err)
	}

	snap := &snapshot.Snapshot{
		App:  snapshot.AppConfig{Name: "Example Blog", DefaultLocale: "en"},
		I18n: snapshot.I18nMap{"en": {"privacy_policy": "Privacy Policy"}},
	}
	code, err := CompileERB(nodes, &ERBCompileCtx{
		Snap:        snap,
		Locale:      "en",
		NamedRoutes: map[string]string{"privacy_path": "/en/privacy"},
		Vars:        map[string]string{"banner_text": "t.Banner"},
		Conds:       map[string]string{"show_banner": "t.ShowBanner"},
	})
	if err != nil {
		t.Fatalf("CompileERB: %v", err)
	}

	for _, want := range []string{
		`Privacy Policy - Example Blog`,
		`view.WriteCSRFMetaTags(w, t.CSRFToken)`,
		`if t.ShowBanner {`,
		`view.WriteEscaped(w, t.Banner)`,
		`} else {`,
		`href=\"/en/privacy\"`,
	} {
		if !strings.Contains(code, want) {
			t.Fatalf("compiled Go missing %q:\n%s", want, code)
		}
	}
}
