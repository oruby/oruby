package main

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	yamllib "go.yaml.in/yaml/v3"
)

func TestFastPathConfigYAML(t *testing.T) {
	src := `
name: blog
target: native
fastpath:
  enabled: true
  health: /up
  public_routes:
    - /en/privacy
    - /en/about
    - /u/session/new
  auth:
    enabled: true
    session_cookie: session_id
    auth_cookie: _blog_session
    ttl: 30s
    routes:
      - /u/
      - /u/devices
`
	var cfg OrubyConfig
	if err := yamllib.Unmarshal([]byte(src), &cfg); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}
	if !cfg.FastPath.Enabled || cfg.FastPath.Health != "/up" {
		t.Fatalf("unexpected FastPath header: %+v", cfg.FastPath)
	}
	if len(cfg.FastPath.PublicRoutes) != 3 || cfg.FastPath.PublicRoutes[0] != "/en/privacy" {
		t.Fatalf("unexpected PublicRoutes: %v", cfg.FastPath.PublicRoutes)
	}
	if !cfg.FastPath.Auth.Enabled || cfg.FastPath.Auth.SessionCookie != "session_id" ||
		cfg.FastPath.Auth.AuthCookie != "_blog_session" || cfg.FastPath.Auth.TTL != "30s" ||
		len(cfg.FastPath.Auth.Routes) != 2 {
		t.Fatalf("unexpected Auth config: %+v", cfg.FastPath.Auth)
	}
}

func TestWriteFastPathFile(t *testing.T) {
	dir := t.TempDir()
	fp := FastPathConfig{
		Enabled:      true,
		Health:       "/up",
		PublicRoutes: []string{"/en/about", "/u/session/new"},
		Auth: AuthFastPathConfig{
			Enabled:       true,
			SessionCookie: "session_id",
			AuthCookie:    "_blog_session",
			TTL:           "30s",
			Routes:        []string{"/u/", "/u/devices"},
		},
	}
	if err := writeFastPathFile(dir, fp); err != nil {
		t.Fatalf("writeFastPathFile failed: %v", err)
	}
	outPath := filepath.Join(dir, "zz_oruby_fastpath.go")
	data, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read generated file: %v", err)
	}
	src := string(data)
	for _, want := range []string{
		`rack.SetDefaultFastPath`,
		`os.Getenv("SECRET_KEY_BASE")`,
		`HealthPath:    "/up"`,
		`"/en/about"`,
		`SessionCookie: "session_id"`,
		`AuthCookie:    "_blog_session"`,
		`time.Duration(30000000000)`,
		`"/u/devices"`,
	} {
		if !strings.Contains(src, want) {
			t.Fatalf("generated fastpath file missing %q:\n%s", want, src)
		}
	}
	fset := token.NewFileSet()
	if _, err := parser.ParseFile(fset, outPath, data, 0); err != nil {
		t.Fatalf("generated fastpath file failed go/parser: %v\n%s", err, src)
	}
}
