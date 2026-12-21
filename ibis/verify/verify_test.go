package verify

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareParityAndMasking(t *testing.T) {
	ref := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "max-age=0, private, must-revalidate")
		w.Header().Set("Vary", "Accept, X-Requested-With")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		_, _ = w.Write([]byte(`<meta name="csrf-token" content="ref-tok-1"><h1>Hi</h1><input type="hidden" name="authenticity_token" value="form-ref">`))
	}))
	defer ref.Close()

	fast := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/__ibis_stats" {
			_, _ = w.Write([]byte(`{"handled":1,"not_modified":0}`))
			return
		}
		if r.URL.Path == "/mismatch" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "max-age=0, private, must-revalidate")
		w.Header().Set("Vary", "Accept, X-Requested-With")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-Ibis-Native", "1")
		_, _ = w.Write([]byte(`<meta name="csrf-token" content="fast-tok-2"><h1>Hi</h1><input type="hidden" name="authenticity_token" value="form-fast">`))
	}))
	defer fast.Close()

	sum, err := Compare(context.Background(), fast.URL, ref.URL, []Case{
		{Method: http.MethodGet, Path: "/", ExpectNative: true},
		{Method: http.MethodGet, Path: "/mismatch", ExpectNative: false},
	})
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if sum.Total != 2 || sum.Passed != 1 || sum.Failed != 1 || sum.NativeHits != 1 {
		t.Fatalf("unexpected summary: %+v", sum)
	}
	if !sum.Results[0].Passed || sum.Results[1].Passed || !strings.Contains(sum.Results[1].Diff, "status=404") {
		t.Fatalf("unexpected results: %+v", sum.Results)
	}
	if sum.Stats["handled"] != 1 {
		t.Fatalf("expected stats handled=1, got %+v", sum.Stats)
	}
}

func TestCasesFromReport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ibis-compilation.json")
	data := `{
  "native": 3,
  "routes": [
    {"verb": "GET", "pattern": "/", "native": true},
    {"verb": "GET", "pattern": "/articles.json", "native": true},
    {"verb": "GET", "pattern": "/articles/:id(.:format)", "native": true},
    {"verb": "POST", "pattern": "/articles(.:format)", "native": true},
    {"verb": "GET", "pattern": "/fallback", "native": false}
  ]
}`
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	cases, err := CasesFromReport(path)
	if err != nil {
		t.Fatalf("CasesFromReport: %v", err)
	}
	if len(cases) != 2 || cases[0].Path != "/" || cases[1].Path != "/articles.json" || cases[1].Headers["Accept"] != "application/json" {
		t.Fatalf("unexpected cases: %+v", cases)
	}
}

func TestAppendMasterKeyEnv(t *testing.T) {
	dir := t.TempDir()
	// Missing config/master.key leaves env unchanged.
	base := []string{"FOO=bar"}
	if got := appendMasterKeyEnv(dir, base); len(got) != 1 || got[0] != "FOO=bar" {
		t.Fatalf("unexpected env when master.key missing: %v", got)
	}

	// Present config/master.key appends trimmed RAILS_MASTER_KEY.
	if err := os.MkdirAll(filepath.Join(dir, "config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config", "master.key"), []byte("deadbeef01234567\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := appendMasterKeyEnv(dir, base)
	if len(got) != 2 || got[1] != "RAILS_MASTER_KEY=deadbeef01234567" {
		t.Fatalf("expected RAILS_MASTER_KEY from config/master.key, got %v", got)
	}

	// Existing RAILS_MASTER_KEY is preserved without override.
	preset := []string{"RAILS_MASTER_KEY=already-set"}
	if got2 := appendMasterKeyEnv(dir, preset); len(got2) != 1 || got2[0] != "RAILS_MASTER_KEY=already-set" {
		t.Fatalf("expected preset RAILS_MASTER_KEY to be preserved, got %v", got2)
	}
}

func TestRailsTestProxyScript(t *testing.T) {
	rubyBin, err := exec.LookPath("ruby")
	if err != nil {
		t.Skip("ruby not on PATH")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Add("Set-Cookie", "a=1; path=/")
		w.Header().Add("Set-Cookie", "b=2; path=/")
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(r.Method + " " + r.URL.RequestURI() + " host=" + r.Host))
	}))
	defer srv.Close()

	proxyPath := filepath.Join(t.TempDir(), "proxy.rb")
	if err := os.WriteFile(proxyPath, []byte(RailsTestProxyScript), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(rubyBin, "-r"+proxyPath, "-e", `
		require "stringio"
		proxy = IbisTestProxy.new(ENV.fetch("IBIS_TEST_URL"))
		status, headers, body = proxy.call({
			"REQUEST_METHOD" => "POST",
			"PATH_INFO" => "/articles",
			"QUERY_STRING" => "page=2",
			"HTTP_HOST" => "ducien.com",
			"rack.input" => StringIO.new("title=hi")
		})
		raise "bad status #{status}" unless status == 200
		raise "bad cookies #{headers['set-cookie'].inspect}" unless headers["set-cookie"] == ["a=1; path=/", "b=2; path=/"]
		raise "bad body #{body.inspect}" unless body == ["POST /articles?page=2 host=ducien.com"]
	`)
	cmd.Env = append(os.Environ(), "IBIS_TEST_URL="+srv.URL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("proxy test failed: %v\n%s", err, out)
	}
	if !strings.Contains(RailsTestProxyScript, "use_transactional_tests = false") {
		t.Fatal("expected RailsTestProxyScript to disable transactional tests for cross-process visibility")
	}
}
