//go:build !oruby_pure || cgo

package sqlite3

import (
	"context"
	"database/sql"
	"errors"

	sqlite "github.com/mattn/go-sqlite3"
)

func openSQLite(dsn string) (*sql.DB, error) { return sql.Open("sqlite3", dsn) }

func sqliteVersion() (string, int) {
	version, number, _ := sqlite.Version()
	return version, number
}

func sqliteErrorCode(err error) int {
	var failure sqlite.Error
	if errors.As(err, &failure) {
		return int(failure.Code)
	}
	return 0
}

func sqliteAutocommit(conn *sql.Conn) (bool, error) {
	var autocommit bool
	err := conn.Raw(func(raw any) error {
		autocommit = raw.(*sqlite.SQLiteConn).AutoCommit()
		return nil
	})
	return autocommit, err
}

func sqliteFilename(conn *sql.Conn, schema string) string {
	var filename string
	_ = conn.Raw(func(raw any) error {
		filename = raw.(*sqlite.SQLiteConn).GetFilename(schema)
		return nil
	})
	return filename
}

func requireReadOnlySQLite(ctx context.Context, conn *sql.Conn, query string) error {
	return conn.Raw(func(raw any) error {
		stmt, err := raw.(*sqlite.SQLiteConn).PrepareContext(ctx, query)
		if err != nil {
			return err
		}
		defer stmt.Close()
		if !stmt.(*sqlite.SQLiteStmt).Readonly() {
			return errProjectionWrite
		}
		return nil
	})
}

func registerSQLiteFunction(conn *sql.Conn, name string, arity int, deterministic bool, call func(...any) (any, error)) error {
	var fn any
	switch arity {
	case 0:
		fn = func() (any, error) { return call() }
	case 1:
		fn = func(a any) (any, error) { return call(a) }
	case 2:
		fn = func(a, b any) (any, error) { return call(a, b) }
	case 3:
		fn = func(a, b, c any) (any, error) { return call(a, b, c) }
	case 4:
		fn = func(a, b, c, d any) (any, error) { return call(a, b, c, d) }
	default:
		fn = call
	}
	return conn.Raw(func(raw any) error {
		return raw.(*sqlite.SQLiteConn).RegisterFunc(name, fn, deterministic)
	})
}

func sqliteCounterValue(conn *sql.Conn, counter sqliteCounter) (int64, error) {
	queries := [...]string{
		changesCounter:      "SELECT changes()",
		totalChangesCounter: "SELECT total_changes()",
		lastInsertIDCounter: "SELECT last_insert_rowid()",
	}
	var value int64
	err := conn.QueryRowContext(context.Background(), queries[counter]).Scan(&value)
	return value, err
}
