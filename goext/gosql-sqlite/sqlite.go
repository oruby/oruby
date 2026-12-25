// Package gosqlsqlite registers the SQLite database/sql driver and Dialect for
// package gosql (ncruces/go-sqlite3 WASM + FTS5 on pure, mattn/go-sqlite3 on cgo).
package gosqlsqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/goext/gosql"
	_ "github.com/oruby/oruby/goext/sqlite3" // Rails' SQLite adapter requires it
)

const Version = "0.1.0"

type sqliteDialect struct{}

func (sqliteDialect) Name() string      { return "sqlite" }
func (sqliteDialect) SQLDriver() string { return "sqlite3" }

func (sqliteDialect) BuildDSN(cfg map[string]any) (string, error) {
	dsn := strOpt(cfg, "dsn", "database")
	if dsn == "" {
		dsn = ":memory:"
	}
	if dsn == ":memory:" {
		return dsn, nil
	}

	mode := strOpt(cfg, "mode")
	if mode == "" && boolOpt(cfg, "readonly") {
		mode = "ro"
	}
	if mode == "" {
		return dsn, nil
	}

	filename, query, hasQuery := strings.Cut(dsn, "?")
	params := url.Values{}
	if hasQuery {
		if parsed, err := url.ParseQuery(query); err == nil {
			params = parsed
		}
	}
	params.Set("mode", mode)
	if !strings.HasPrefix(filename, "file:") {
		filename = "file:" + filename
	}
	return filename + "?" + params.Encode(), nil
}

// defaultPragmas matches Rails 8.1 SQLite3Adapter::DEFAULT_PRAGMAS.
var defaultPragmas = map[string]any{
	"foreign_keys":       true,
	"journal_mode":       "wal",
	"synchronous":        "normal",
	"mmap_size":          134217728, // 128 MB
	"journal_size_limit": 67108864,  // 64 MB
	"cache_size":         2000,
}

func (d sqliteDialect) ConfigureConn(ctx context.Context, conn gosql.Execer, cfg map[string]any) error {
	if t := strOpt(cfg, "timeout", "busy_timeout"); t != "" {
		if ms, err := strconv.Atoi(t); err == nil && ms >= 0 {
			if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA busy_timeout = %d", ms)); err != nil {
				return err
			}
		}
	}

	merged := make(map[string]any, len(defaultPragmas))
	for k, v := range defaultPragmas {
		merged[k] = v
	}
	if boolOpt(cfg, "readonly") || strings.EqualFold(strOpt(cfg, "mode"), "ro") {
		delete(merged, "journal_mode")
		delete(merged, "journal_size_limit")
	}
	if jm := strOpt(cfg, "journal_mode"); jm != "" {
		merged["journal_mode"] = strings.ToUpper(jm)
	}
	if fk, ok := cfg["foreign_keys"].(bool); ok {
		merged["foreign_keys"] = fk
	}
	if pragmas, ok := cfg["pragmas"].(map[string]any); ok {
		for k, v := range pragmas {
			merged[k] = v
		}
	}

	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := merged[k]
		if v == nil || !gosql.IsSafeIdent(k) {
			continue
		}
		stmt := fmt.Sprintf("PRAGMA %s = %s", k, d.formatPragmaValue(v))
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (d sqliteDialect) formatPragmaValue(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "ON"
		}
		return "OFF"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	default:
		s := fmt.Sprint(x)
		if gosql.IsSafeIdent(s) {
			return s
		}
		return "'" + d.EscapeString(s) + "'"
	}
}

func (sqliteDialect) EscapeString(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func (sqliteDialect) QuoteColumnName(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (sqliteDialect) ErrorCode(err error) (int, string, bool) {
	return sqliteErrorCode(err)
}

func boolOpt(cfg map[string]any, keys ...string) bool {
	for _, k := range keys {
		if v, ok := cfg[k]; ok && v != nil {
			switch x := v.(type) {
			case bool:
				return x
			case string:
				return strings.EqualFold(x, "true") || x == "1"
			case int:
				return x != 0
			case int64:
				return x != 0
			}
		}
	}
	return false
}

func strOpt(cfg map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := cfg[k]; ok && v != nil {
			if s := fmt.Sprint(v); s != "" {
				return s
			}
		}
	}
	return ""
}

// OneConnection: each connection to :memory: is a database of its own, so a
// pool has only one, which it keeps.
func (sqliteDialect) OneConnection(dsn string) bool {
	return dsn == "" || strings.Contains(dsn, ":memory:") || strings.Contains(dsn, "mode=memory")
}

// BeginSQL takes the write lock at once, as Rails' adapter does: waiting for
// it later, after a read, would fail (SQLITE_BUSY) however long the timeout.
func (sqliteDialect) BeginSQL() string { return "BEGIN IMMEDIATE" }

func (sqliteDialect) TxStatus(conn *sql.Conn) (status byte) {
	_ = conn.Raw(func(dc any) error {
		status = 'T'
		if autocommit(dc) {
			status = 'I'
		}
		return nil
	})
	return status
}

// Run runs query on SQLite's own statement: whether it has columns decides if
// it gives rows, and values stay what the database holds (database/sql's
// drivers turn those of a DATETIME or BOOLEAN column into other types).
func (sqliteDialect) Run(ctx context.Context, conn *sql.Conn, query string, binds []any, opts gosql.RunOptions) (*gosql.Result, error) {
	binds, err := sqliteBinds(binds)
	if err != nil {
		return nil, err
	}
	var res *gosql.Result
	if !opts.NoRows {
		if err := conn.Raw(func(dc any) (err error) {
			res, err = queryStatement(ctx, dc, query, binds)
			return err
		}); err != nil {
			return nil, err
		}
	}
	verb, _ := gosql.Classify(query, false)
	if res == nil { // no columns
		if res, err = gosql.ExecSQL(ctx, conn, query, binds); err != nil {
			return nil, err
		}
		if !gosql.WritesRows(verb) {
			// SQLite's counters are still the last INSERT's or UPDATE's
			res.AffectedRows, res.LastInsertID = 0, 0
		}
		return res, nil
	}
	if gosql.WritesRows(verb) { // RETURNING
		if err := conn.QueryRowContext(ctx, "SELECT last_insert_rowid()").Scan(&res.LastInsertID); err != nil {
			return nil, err
		}
	}
	return res, nil
}

func sqliteBinds(binds []any) ([]any, error) {
	out := make([]any, len(binds))
	for i, b := range binds {
		switch x := b.(type) {
		case time.Time:
			out[i] = x.UTC().Format("2006-01-02 15:04:05.999999")
		case bool: // SQLite has no booleans
			out[i] = int64(0)
			if x {
				out[i] = int64(1)
			}
		case map[string]any, []any:
			text, err := gosql.JSONBind(x)
			if err != nil {
				return nil, err
			}
			out[i] = text
		default:
			out[i] = b
		}
	}
	return out, nil
}

//go:embed adapter.rb
var adapterRb []byte

//go:generate ../../mruby/build/host/bin/mrbc -o adapter.mrb adapter.rb

//go:embed adapter.mrb
var adapterMrb []byte

func init() {
	gosql.RegisterDialect(sqliteDialect{}, "sqlite3")
	gosql.RegisterAdapter(adapterRb, adapterMrb, "gosql_sqlite", "gosql_sqlite3")
	oruby.LazyGem("gosql/sqlite", initGoSQLSQLite)
	for _, alias := range []string{"gosql-sqlite", "gosql/sqlite3"} {
		oruby.GemAlias(alias, "gosql/sqlite")
	}
}

func initGoSQLSQLite(mrb *oruby.MrbState) any {
	mod := gosql.Ensure(mrb)
	sub := mrb.DefineModuleUnder(mod, "SQLite")
	mrb.ConstSet(sub, mrb.Intern("VERSION"), mrb.StrNew(Version))
	return nil
}
