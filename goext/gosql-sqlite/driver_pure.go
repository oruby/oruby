//go:build oruby_pure && !cgo

package gosqlsqlite

import (
	"context"
	"errors"
	"fmt"
	"strings"

	sqlite "github.com/ncruces/go-sqlite3"
	"github.com/ncruces/go-sqlite3/driver"

	"github.com/oruby/oruby/goext/gosql"
)

func sqliteErrorCode(err error) (int, string, bool) {
	var ext sqlite.ExtendedErrorCode
	if errors.As(err, &ext) {
		return int(ext), "", true
	}
	var code sqlite.ErrorCode
	if errors.As(err, &code) {
		return int(code), "", true
	}
	return 0, "", false
}

func autocommit(dc any) bool { return dc.(driver.Conn).Raw().GetAutocommit() }

// queryStatement runs query's first statement if it has columns, else gives nil.
func queryStatement(ctx context.Context, dc any, query string, binds []any) (*gosql.Result, error) {
	c := dc.(driver.Conn).Raw()
	defer c.SetInterrupt(c.SetInterrupt(ctx))
	stmt, _, err := c.Prepare(query)
	if err != nil {
		return nil, err
	}
	if stmt == nil {
		return nil, nil
	}
	defer stmt.Close()
	n := stmt.ColumnCount()
	if n == 0 {
		return nil, nil
	}
	if want := stmt.BindCount(); want != len(binds) {
		return nil, fmt.Errorf("the statement takes %d binds, got %d", want, len(binds))
	}
	for i, b := range binds {
		switch x := b.(type) {
		case nil:
			err = stmt.BindNull(i + 1)
		case int64:
			err = stmt.BindInt64(i+1, x)
		case float64:
			err = stmt.BindFloat(i+1, x)
		case string:
			err = stmt.BindText(i+1, x)
		case []byte:
			err = stmt.BindBlob(i+1, x)
		default:
			err = fmt.Errorf("no SQLite value for %T", b)
		}
		if err != nil {
			return nil, err
		}
	}
	res := &gosql.Result{Columns: make([]string, n), Types: make([]string, n)}
	for i := range n {
		res.Columns[i] = stmt.ColumnName(i)
		res.Types[i] = strings.ToLower(stmt.ColumnDeclType(i))
	}
	for stmt.Step() {
		row := make([]any, n)
		for i := range row {
			switch stmt.ColumnType(i) {
			case sqlite.INTEGER:
				row[i] = stmt.ColumnInt64(i)
			case sqlite.FLOAT:
				row[i] = stmt.ColumnFloat(i)
			case sqlite.TEXT:
				row[i] = stmt.ColumnText(i)
			case sqlite.BLOB:
				row[i] = stmt.ColumnBlob(i, []byte{})
			}
		}
		res.Rows = append(res.Rows, row)
	}
	if err := stmt.Err(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	res.AffectedRows = int64(len(res.Rows))
	return res, nil
}
