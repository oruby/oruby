package gosqlsqlite

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/oruby/oruby/goext/internal/gemtest"
)

func TestActiveRecord(t *testing.T) {
	db := strconv.Quote(filepath.Join(t.TempDir(), "ar.db"))
	gemtest.ActiveRecord(t, "gosql/sqlite", "sqlite", `{ adapter: "gosql_sqlite", timeout: 1000, database: `+db+` }`)
}

func TestConnection(t *testing.T) {
	gemtest.Connection(t, "gosql/sqlite", "sqlite", `{ database: ":memory:" }`)
}

// values are what the file holds: no driver makes a Time or true of them
func TestStoredValues(t *testing.T) {
	gemtest.Run(t, `
		require "gosql/sqlite"
		c = GoSQL.connect("sqlite", ":memory:")
		c.exec("CREATE TABLE t (at DATETIME, ok BOOLEAN); INSERT INTO t VALUES ('soon', 1), ('2026-01-02 03:04:05.100', 0), (7, 2)")
		rows = c.query("SELECT at, ok FROM t").rows
		raise rows.inspect unless rows == [["soon", 1], ["2026-01-02 03:04:05.100", 0], [7, 2]]
	`)
}

// ActiveRecord knows the adapter whichever of the two is loaded first, but
// not when gosql is loaded before ActiveSupport too
func TestAdapterLoadOrder(t *testing.T) {
	const use = `
		ActiveRecord::Base.establish_connection(adapter: "gosql_sqlite", database: ":memory:")
		raise "no" unless ActiveRecord::Base.connection.select_value("SELECT 1") == 1
	`
	prelude := gemtest.RailsPrelude(t)
	paths, _, _ := strings.Cut(prelude, "require 'active_record'")
	paths, _, _ = strings.Cut(paths, `require "active_record"`)
	for name, load := range map[string]string{
		"after":                "require 'active_record'\nrequire 'gosql/sqlite'",
		"before":               "require 'active_support'\nrequire 'gosql/sqlite'\nrequire 'active_record'",
		"before ActiveSupport": "require 'gosql/sqlite'\nrequire 'active_record'\nGoSQL.register_adapters",
	} {
		t.Run(name, func(t *testing.T) { gemtest.Run(t, paths+load+use) })
	}
}
