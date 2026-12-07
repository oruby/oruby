package main

import (
	"testing"

	yamllib "go.yaml.in/yaml/v3"
)

func TestFastPathConfigYAML(t *testing.T) {
	src := `
name: ducien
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
    auth_cookie: _tal_session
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
		cfg.FastPath.Auth.AuthCookie != "_tal_session" || cfg.FastPath.Auth.TTL != "30s" ||
		len(cfg.FastPath.Auth.Routes) != 2 {
		t.Fatalf("unexpected Auth config: %+v", cfg.FastPath.Auth)
	}
}
