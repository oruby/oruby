//go:build oruby_pure && !cgo

package sqlite3

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"

	sqlite "github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"
	"github.com/ncruces/go-sqlite3/ext/fts5"
)

// FTS5 on every connection, as the sqlite3 gem's bundled SQLite has it
// (Campfire's message search)
func init() { sqlite.AutoExtension(fts5.Register) }

func openSQLite(dsn string) (*sql.DB, error) {
	filename, query, hasQuery := strings.Cut(dsn, "?")
	if !hasQuery {
		return sql.Open("sqlite3", dsn)
	}
	params, err := url.ParseQuery(query)
	if err != nil {
		return nil, err
	}
	if value := params.Get("_busy_timeout"); value != "" {
		ms, err := strconv.Atoi(value)
		if err != nil {
			return nil, fmt.Errorf("invalid SQLite busy timeout: %w", err)
		}
		params.Add("_pragma", "busy_timeout="+strconv.Itoa(ms))
		params.Del("_busy_timeout")
	}
	if value := params.Get("_journal_mode"); value != "" {
		mode := strings.ToUpper(value)
		switch mode {
		case "DELETE", "TRUNCATE", "PERSIST", "MEMORY", "WAL", "OFF":
			params.Add("_pragma", "journal_mode="+mode)
		default:
			return nil, fmt.Errorf("invalid SQLite journal mode %q", value)
		}
		params.Del("_journal_mode")
	}
	if !strings.HasPrefix(filename, "file:") {
		filename = "file:" + filename
	}
	return sql.Open("sqlite3", filename+"?"+params.Encode())
}

var sqliteVersion = sync.OnceValues(func() (string, int) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		panic(err)
	}
	defer db.Close()
	var version string
	if err := db.QueryRow("SELECT sqlite_version()").Scan(&version); err != nil {
		panic(err)
	}
	var major, minor, patch int
	if _, err := fmt.Sscanf(version, "%d.%d.%d", &major, &minor, &patch); err != nil {
		panic(err)
	}
	return version, major*1000000 + minor*1000 + patch
})

func sqliteErrorCode(err error) int {
	var code sqlite.ErrorCode
	if errors.As(err, &code) {
		return int(code)
	}
	return 0
}

func sqliteAutocommit(conn *sql.Conn) (bool, error) {
	var autocommit bool
	err := conn.Raw(func(raw any) error {
		autocommit = raw.(driver.Conn).Raw().GetAutocommit()
		return nil
	})
	return autocommit, err
}

func sqliteFilename(conn *sql.Conn, schema string) string {
	var filename string
	_ = conn.Raw(func(raw any) error {
		if name := raw.(driver.Conn).Raw().Filename(schema); name != nil {
			filename = name.Database()
		}
		return nil
	})
	return filename
}

func requireReadOnlySQLite(ctx context.Context, conn *sql.Conn, query string) error {
	return conn.Raw(func(raw any) error {
		handle := raw.(driver.Conn).Raw()
		previous := handle.SetInterrupt(ctx)
		defer handle.SetInterrupt(previous)
		stmt, _, err := handle.Prepare(query)
		if err != nil {
			return err
		}
		if stmt == nil {
			return errProjectionWrite
		}
		defer stmt.Close()
		if !stmt.ReadOnly() {
			return errProjectionWrite
		}
		return nil
	})
}

func registerSQLiteFunction(conn *sql.Conn, name string, arity int, deterministic bool, call func(...any) (any, error)) error {
	var flag sqlite.FunctionFlag
	if deterministic {
		flag = sqlite.DETERMINISTIC
	}
	return conn.Raw(func(raw any) error {
		return raw.(driver.Conn).Raw().CreateFunction(name, arity, flag, func(ctx sqlite.Context, input ...sqlite.Value) {
			args := make([]any, len(input))
			for i, val := range input {
				switch val.Type() {
				case sqlite.INTEGER:
					args[i] = val.Int64()
				case sqlite.FLOAT:
					args[i] = val.Float()
				case sqlite.TEXT:
					args[i] = val.Text()
				case sqlite.BLOB:
					args[i] = val.Blob(nil)
				}
			}
			result, err := call(args...)
			if err != nil {
				ctx.ResultError(err)
				return
			}
			switch value := result.(type) {
			case nil:
				ctx.ResultNull()
			case int64:
				ctx.ResultInt64(value)
			case float64:
				ctx.ResultFloat(value)
			case bool:
				ctx.ResultBool(value)
			case string:
				ctx.ResultText(value)
			case []byte:
				ctx.ResultBlob(value)
			default:
				ctx.ResultError(fmt.Errorf("unsupported SQLite function result %T", result))
			}
		})
	})
}

func sqliteCounterValue(conn *sql.Conn, counter sqliteCounter) (int64, error) {
	var value int64
	err := conn.Raw(func(raw any) error {
		handle := raw.(driver.Conn).Raw()
		switch counter {
		case changesCounter:
			value = handle.Changes()
		case totalChangesCounter:
			value = handle.TotalChanges()
		case lastInsertIDCounter:
			value = handle.LastInsertRowID()
		}
		return nil
	})
	return value, err
}
