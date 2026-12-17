package db

import (
	"database/sql"
	"strings"
	"testing"
)

func TestDSNFromEnvUnixSocket(t *testing.T) {
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DB_HOST", "/tmp/ducien-ibis/pgsock")
	t.Setenv("PGPORT", "55489")
	t.Setenv("PGUSER", "dmajkic")
	t.Setenv("PGDATABASE", "")

	dsn := DSNFromEnv("ducien_production")
	if !strings.Contains(dsn, "host=%2Ftmp%2Fducien-ibis%2Fpgsock") {
		t.Fatalf("expected unix socket host query param, got %q", dsn)
	}
	if !strings.Contains(dsn, "port=55489") {
		t.Fatalf("expected port=55489, got %q", dsn)
	}
	if !strings.Contains(dsn, "/ducien_production") {
		t.Fatalf("expected database name, got %q", dsn)
	}
}

func TestDSNFromEnvDatabaseURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://u:p@db.internal:5432/app")
	if got := DSNFromEnv("ignored"); got != "postgres://u:p@db.internal:5432/app" {
		t.Fatalf("got %q", got)
	}
}

func TestNullableHelpers(t *testing.T) {
	if got := StringOr(sql.NullString{Valid: true, String: "hi"}, "def"); got != "hi" {
		t.Fatalf("StringOr valid = %q", got)
	}
	if got := StringOr(sql.NullString{}, "def"); got != "def" {
		t.Fatalf("StringOr invalid = %q", got)
	}
	if got := Int64Or(sql.NullInt64{Valid: true, Int64: 9}, 1); got != 9 {
		t.Fatalf("Int64Or valid = %d", got)
	}
	if got := Int64Or(sql.NullInt64{}, 1); got != 1 {
		t.Fatalf("Int64Or invalid = %d", got)
	}
}
