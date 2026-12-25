package gosqlpostgres

import (
	"net/url"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/oruby/oruby/goext/gosql"
	"github.com/oruby/oruby/goext/internal/gemtest"
)

func TestPostgresDialect(t *testing.T) {
	d, ok := gosql.LookupDialect("postgres")
	if !ok {
		t.Fatal("postgres dialect not registered")
	}
	for _, alias := range []string{"postgresql", "pg"} {
		if _, ok := gosql.LookupDialect(alias); !ok {
			t.Fatalf("%s alias not registered", alias)
		}
	}
	if got := d.EscapeString("O'Reilly"); got != "O''Reilly" {
		t.Fatalf("EscapeString = %q", got)
	}
	if got := d.QuoteColumnName(`col"name`); got != `"col""name"` {
		t.Fatalf("QuoteColumnName = %q", got)
	}
	dsn, err := d.BuildDSN(map[string]any{
		"host":                "pg.local",
		"port":                5433,
		"username":            "app",
		"password":            "p@ss",
		"database":            "mydb",
		"sslmode":             "verify-full",
		"sslrootcert":         "/etc/ssl/ca.pem",
		"connect_timeout":     5,
		"application_name":    "myapp",
		"encoding":            "UTF8",
		"min_messages":        "warning",
		"schema_search_path":  "public,extra",
		"prepared_statements": false,
		"keepalives_idle":     30,
	})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("parse DSN %q: %v", dsn, err)
	}
	if u.Host != "pg.local:5433" || u.Path != "/mydb" || u.User.Username() != "app" {
		t.Fatalf("unexpected URL parts in %q", dsn)
	}
	q := u.Query()
	checks := map[string]string{
		"sslmode":                 "verify-full",
		"sslrootcert":             "/etc/ssl/ca.pem",
		"connect_timeout":         "5",
		"application_name":        "myapp",
		"client_encoding":         "UTF8",
		"client_min_messages":     "warning",
		"search_path":             "public,extra",
		"default_query_exec_mode": "simple_protocol",
	}
	for k, want := range checks {
		if got := q.Get(k); got != want {
			t.Fatalf("query[%s] = %q, want %q (dsn=%s)", k, got, want, dsn)
		}
	}

	// Unix socket host directory
	sockDSN, err := d.BuildDSN(map[string]any{
		"host":     "/var/run/postgresql",
		"port":     5432,
		"database": "mydb",
	})
	if err != nil {
		t.Fatal(err)
	}
	su, err := url.Parse(sockDSN)
	if err != nil {
		t.Fatal(err)
	}
	if su.Host != "" || su.Query().Get("host") != "/var/run/postgresql" || su.Query().Get("port") != "5432" {
		t.Fatalf("unexpected socket DSN: %q", sockDSN)
	}
	if got := su.Query().Get("client_min_messages"); got != "warning" {
		t.Fatalf("default client_min_messages = %q, want warning", got)
	}

	pe := &pgconn.PgError{Code: "23505", Message: "duplicate key"}
	_, state, ok := d.ErrorCode(pe)
	if !ok || state != "23505" {
		t.Fatalf("ErrorCode = %q, %v", state, ok)
	}
}

func TestGoSQLPostgresRuby(t *testing.T) {
	gemtest.Run(t, `
		require "gosql/postgres"
		raise "bad version" unless GoSQL::Postgres::VERSION == "0.1.0"
		raise "missing postgres driver" unless GoSQL.drivers.include?("postgres")
		raise "escape failed" unless GoSQL.escape("postgres", "it's") == "it''s"
		raise "quote failed" unless GoSQL.quote_column_name("postgres", 'a"b') == '"a""b"'
		dsn = GoSQL.build_dsn("postgres", {
			host: "127.0.0.1",
			port: 5432,
			username: "u",
			database: "d",
			sslmode: "disable",
			schema_search_path: "app,public",
			prepared_statements: false
		})
		raise "missing sslmode: #{dsn}" unless dsn.include?("sslmode=disable")
		raise "missing search_path: #{dsn}" unless dsn.include?("search_path=app%2Cpublic")
		raise "missing simple_protocol: #{dsn}" unless dsn.include?("default_query_exec_mode=simple_protocol")
	`)
}
