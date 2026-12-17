package load

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExtensionsConfigGoChosen(t *testing.T) {
	cases := []struct {
		yml  string
		gem  string
		want bool
	}{
		{"", "openssl", false},
		{"extensions:\n  mode: c\n", "openssl", false},
		{"extensions:\n  go: [openssl, psych]\n", "openssl", true},
		{"extensions:\n  go:\n    - psych\n", "openssl", false},
		{"extensions:\n  go:\n    - psych\n", "psych", true},
		{"extensions:\n  mode: go\n", "date", true},
		{"extensions:\n  mode: go\n  c: [date]\n", "date", false},
		{"extensions:\n  mode: GO\n  c: [date]\n", "json", true},
		{"name: app\ncompiler:\n  debug_info: true\n", "openssl", false},
		{"extensions: [not, a, map]\n", "openssl", false},
	}
	for _, c := range cases {
		if got := parseExtensionsConfig([]byte(c.yml)).goChosen(c.gem); got != c.want {
			t.Errorf("%q gem %s: goChosen = %v, want %v", c.yml, c.gem, got, c.want)
		}
	}
}

func TestGemHasBuiltExtension(t *testing.T) {
	gems := filepath.Join(t.TempDir(), "gems")
	write := func(rel string) string {
		p := filepath.Join(gems, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	built := write("openssl-4.0.2/lib/openssl.rb")
	write("openssl-4.0.2/lib/openssl" + dlexts[0])
	nested := write("date-3.6.0/lib/date.rb")
	write("date-3.6.0/lib/date/x/date_core" + dlexts[0])
	pure := write("net-protocol-0.4.0/lib/net/protocol.rb")
	prebuilt := write("nokogiri-1.19.7-arm64-darwin/lib/nokogiri.rb")
	write("nokogiri-1.19.7-arm64-darwin/lib/nokogiri/nokogiri" + dlexts[0])
	for path, want := range map[string]bool{built: true, nested: true, pure: false, prebuilt: false, "/no/gem/dir/x.rb": false} {
		if got := gemHasBuiltExtension(path); got != want {
			t.Errorf("gemHasBuiltExtension(%s) = %v, want %v", path, got, want)
		}
	}
}
