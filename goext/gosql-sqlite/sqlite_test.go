package gosqlsqlite

import (
	"testing"

	"github.com/oruby/oruby/goext/gosql"
	"github.com/oruby/oruby/goext/internal/gemtest"
)

func TestSQLiteDialect(t *testing.T) {
	d, ok := gosql.LookupDialect("sqlite")
	if !ok {
		t.Fatal("sqlite dialect not registered")
	}
	if _, ok := gosql.LookupDialect("sqlite3"); !ok {
		t.Fatal("sqlite3 alias not registered")
	}
	if got := d.EscapeString("O'Reilly"); got != "O''Reilly" {
		t.Fatalf("EscapeString = %q", got)
	}
	if got := d.QuoteColumnName(`col"name`); got != `"col""name"` {
		t.Fatalf("QuoteColumnName = %q", got)
	}
	dsn, err := d.BuildDSN(map[string]any{"database": "app.db", "readonly": true})
	if err != nil || dsn != "file:app.db?mode=ro" {
		t.Fatalf("BuildDSN readonly = %q, %v", dsn, err)
	}
	mem, err := d.BuildDSN(map[string]any{"timeout": 5000})
	if err != nil || mem != ":memory:" {
		t.Fatalf("BuildDSN default = %q, %v", mem, err)
	}
}

func TestGoSQLSQLiteEndToEnd(t *testing.T) {
	gemtest.Run(t, `
		require "gosql/sqlite"
		raise "bad version" unless GoSQL::SQLite::VERSION == "0.1.0"
		raise "missing sqlite driver" unless GoSQL.drivers.include?("sqlite")

		# Verify Rails 8.1 DEFAULT_PRAGMAS apply automatically even for plain DSN
		def_conn = GoSQL.connect("sqlite", ":memory:")
		def_fk = def_conn.query("PRAGMA foreign_keys").rows[0][0]
		raise "expected default foreign_keys 1, got #{def_fk.inspect}" unless def_fk == 1
		def_cs = def_conn.query("PRAGMA cache_size").rows[0][0]
		raise "expected default cache_size 2000, got #{def_cs.inspect}" unless def_cs == 2000
		def_conn.close

		conn = GoSQL.connect("sqlite", {
			database: ":memory:",
			timeout: 2500,
			foreign_keys: false,
			pragmas: {
				cache_size: -2000,
				temp_store: "memory"
			}
		})
		raise "not active" unless conn.active?
		raise "ping failed" unless conn.ping
		raise "wrong driver" unless conn.driver == "sqlite"
		raise "escape failed" unless conn.escape("it's") == "it''s"
		raise "quote failed" unless conn.quote_column_name('a"b') == '"a""b"'

		bt = conn.query("PRAGMA busy_timeout").rows[0][0]
		raise "expected busy_timeout 2500, got #{bt.inspect}" unless bt == 2500
		fk = conn.query("PRAGMA foreign_keys").rows[0][0]
		raise "expected overridden foreign_keys 0, got #{fk.inspect}" unless fk == 0
		cs = conn.query("PRAGMA cache_size").rows[0][0]
		raise "expected cache_size -2000, got #{cs.inspect}" unless cs == -2000

		conn.exec("CREATE TABLE items (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT UNIQUE NOT NULL)")
		ins = conn.exec("INSERT INTO items (name) VALUES (?)", ["alpha"])
		raise "affected_rows expected 1, got #{ins.affected_rows}" unless ins.affected_rows == 1
		raise "last_insert_id expected 1, got #{ins.last_insert_id}" unless ins.last_insert_id == 1

		res = conn.query("SELECT id, name FROM items WHERE name = ?", ["alpha"])
		raise "columns mismatch: #{res.columns.inspect}" unless res.columns == ["id", "name"]
		raise "column_types mismatch" unless res.column_types.length == 2
		raise "rows mismatch: #{res.rows.inspect}" unless res.rows == [[1, "alpha"]]
		raise "to_h mismatch: #{res.to_h.inspect}" unless res.to_h == [{ "id" => 1, "name" => "alpha" }]

		seen = []
		res.each { |r| seen << r[1] }
		raise "each mismatch: #{seen.inspect}" unless seen == ["alpha"]

		conn.begin_transaction
		conn.exec("INSERT INTO items (name) VALUES (?)", ["beta"])
		conn.rollback
		after_rb = conn.query("SELECT name FROM items ORDER BY id")
		raise "rollback failed: #{after_rb.rows.inspect}" unless after_rb.rows == [["alpha"]]

		conn.begin_transaction
		conn.exec("INSERT INTO items (name) VALUES (?)", ["gamma"])
		conn.commit
		after_cm = conn.query("SELECT name FROM items ORDER BY id")
		raise "commit failed: #{after_cm.rows.inspect}" unless after_cm.rows == [["alpha"], ["gamma"]]

		got_err = nil
		begin
			conn.exec("INSERT INTO items (name) VALUES (?)", ["alpha"])
		rescue GoSQL::Error => e
			got_err = e
		end
		raise "expected GoSQL::Error on UNIQUE violation" unless got_err
		raise "expected non-zero error_number, got #{got_err.error_number.inspect}" unless got_err.error_number != 0

		conn.close
		raise "expected closed?" unless conn.closed?
		raise "expected not active?" if conn.active?
	`)
}
