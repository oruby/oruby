package gosqlmysql

import (
	"strings"
	"testing"

	gomysql "github.com/go-sql-driver/mysql"

	"github.com/oruby/oruby/goext/gosql"
	"github.com/oruby/oruby/goext/internal/gemtest"
)

func TestMySQLDialect(t *testing.T) {
	d, ok := gosql.LookupDialect("mysql")
	if !ok {
		t.Fatal("mysql dialect not registered")
	}
	for _, alias := range []string{"mysql2", "trilogy"} {
		if _, ok := gosql.LookupDialect(alias); !ok {
			t.Fatalf("%s alias not registered", alias)
		}
	}
	if got := d.EscapeString("a'b\"c\nd\\e\x00"); got != `a\'b\"c\nd\\e\0` {
		t.Fatalf("EscapeString = %q", got)
	}
	if got := d.QuoteColumnName("col`name"); got != "`col``name`" {
		t.Fatalf("QuoteColumnName = %q", got)
	}
	dsn, err := d.BuildDSN(map[string]any{
		"host":             "db.local",
		"port":             3307,
		"username":         "app",
		"password":         "pw",
		"database":         "mydb",
		"charset":          "utf8mb4",
		"collation":        "utf8mb4_unicode_ci",
		"connect_timeout":  5,
		"read_timeout":     10,
		"write_timeout":    15,
		"flags":            []any{"FOUND_ROWS", "MULTI_STATEMENTS"},
		"ssl_mode":         "required",
		"default_timezone": "utc",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"app:pw@tcp(db.local:3307)/mydb",
		"charset=utf8mb4",
		"collation=utf8mb4_unicode_ci",
		"timeout=5s",
		"readTimeout=10s",
		"writeTimeout=15s",
		"clientFoundRows=true",
		"multiStatements=true",
		"tls=skip-verify",
	} {
		if !strings.Contains(dsn, want) {
			t.Fatalf("DSN %q missing %q", dsn, want)
		}
	}

	sockDSN, err := d.BuildDSN(map[string]any{
		"host":       "ignored.example",
		"socket":     "/var/run/mysqld/mysqld.sock",
		"database":   "mydb",
		"found_rows": false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sockDSN, "unix(/var/run/mysqld/mysqld.sock)/mydb") || strings.Contains(sockDSN, "clientFoundRows=true") {
		t.Fatalf("unexpected socket DSN: %q", sockDSN)
	}

	defDSN, err := d.BuildDSN(map[string]any{"database": "mydb"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(defDSN, "clientFoundRows=true") {
		t.Fatalf("expected clientFoundRows=true by default, got %q", defDSN)
	}

	me := &gomysql.MySQLError{Number: 1062, SQLState: [5]byte{'2', '3', '0', '0', '0'}, Message: "dup"}
	num, state, ok := d.ErrorCode(me)
	if !ok || num != 1062 || state != "23000" {
		t.Fatalf("ErrorCode = %d, %q, %v", num, state, ok)
	}

	md := mysqlDialect{}
	if got := md.formatVarValue("STRICT_TRANS_TABLES"); got != "'STRICT_TRANS_TABLES'" {
		t.Fatalf("formatVarValue string = %q", got)
	}
	if got := md.formatVarValue("default"); got != "DEFAULT" {
		t.Fatalf("formatVarValue default = %q", got)
	}
	if got := md.formatVarValue(":default"); got != "DEFAULT" {
		t.Fatalf("formatVarValue :default = %q", got)
	}
	if got := md.formatVarValue(true); got != "1" {
		t.Fatalf("formatVarValue bool = %q", got)
	}
}

func TestGoSQLMySQLRuby(t *testing.T) {
	gemtest.Run(t, `
		require "gosql/mysql"
		raise "bad version" unless GoSQL::MySQL::VERSION == "0.1.0"
		raise "missing mysql driver" unless GoSQL.drivers.include?("mysql")
		raise "escape failed" unless GoSQL.escape("mysql", "it's") == "it\\'s"
		raise "quote failed" unless GoSQL.quote_column_name("mysql", "a`+"`"+`b") == "`+"`a``b`"+`"
		dsn = GoSQL.build_dsn("mysql", {
			host: "127.0.0.1",
			port: 3306,
			username: "u",
			database: "d",
			encoding: "utf8mb4",
			found_rows: true,
			ssl_mode: :verify_identity
		})
		raise "bad dsn: #{dsn}" unless dsn.include?("u@tcp(127.0.0.1:3306)/d")
		raise "missing clientFoundRows: #{dsn}" unless dsn.include?("clientFoundRows=true")
		raise "missing tls=true: #{dsn}" unless dsn.include?("tls=true")
	`)
}
