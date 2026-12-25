//go:build !oruby_pure || cgo

package gosqlsqlite

import (
	"context"
	"database/sql/driver"
	"errors"
	"io"

	sqlite "github.com/mattn/go-sqlite3"

	"github.com/oruby/oruby/goext/gosql"
)

func sqliteErrorCode(err error) (int, string, bool) {
	var failure sqlite.Error
	if !errors.As(err, &failure) {
		return 0, "", false
	}
	if failure.ExtendedCode != 0 {
		return int(failure.ExtendedCode), "", true
	}
	return int(failure.Code), "", true
}

func autocommit(dc any) bool { return dc.(*sqlite.SQLiteConn).AutoCommit() }

// queryStatement runs query's first statement if it has columns, else gives nil.
func queryStatement(ctx context.Context, dc any, query string, binds []any) (*gosql.Result, error) {
	prepared, err := dc.(*sqlite.SQLiteConn).PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer prepared.Close()
	stmt := prepared.(*sqlite.SQLiteStmt)
	args := make([]driver.NamedValue, len(binds))
	for i, b := range binds {
		args[i] = driver.NamedValue{Ordinal: i + 1, Value: b}
	}
	opened, err := stmt.QueryContext(ctx, args)
	if err != nil {
		return nil, err
	}
	defer opened.Close()
	rows := opened.(*sqlite.SQLiteRows)
	res := &gosql.Result{Columns: rows.Columns()}
	if len(res.Columns) == 0 {
		return nil, nil // not stepped yet: it has not run
	}
	// the slice Next looks at to convert values; without types it does not
	decl := rows.DeclTypes()
	res.Types = append([]string(nil), decl...)
	clear(decl)
	for {
		row := make([]driver.Value, len(res.Columns))
		if err := rows.Next(row); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		vals := make([]any, len(row))
		for i, v := range row {
			vals[i] = v
		}
		res.Rows = append(res.Rows, vals)
	}
	res.AffectedRows = int64(len(res.Rows))
	return res, nil
}
