package gosql

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// Result is what one statement gave. A row's values are nil, int64, uint64,
// float64, bool, string (text) or []byte (binary data); a type Ruby has no
// direct value for (a decimal, a date, a time) is the server's text of it.
type Result struct {
	Columns      []string
	Types        []string // the database's type names, "" for none
	TypeOIDs     []uint32 // PostgreSQL: type OIDs, nil elsewhere
	TypeMods     []int32  // PostgreSQL: type modifiers, nil elsewhere
	Rows         [][]any
	AffectedRows int64
	LastInsertID int64
}

// GCLeaf tells pure's collector there is no Ruby Value inside.
func (*Result) GCLeaf() {}

// RunOptions are a connection's settings a Runner follows.
type RunOptions struct {
	NoRows   bool // the caller wants no rows; query may hold several statements
	RawBytea bool // leave bytea values as the server's text (ActiveRecord decodes them)
}

// Runner is implemented by Dialects whose driver tells itself whether a
// statement returns rows; other drivers' statements are classified by text.
type Runner interface {
	Run(ctx context.Context, conn *sql.Conn, query string, binds []any, opts RunOptions) (*Result, error)
}

// Preparer is implemented by Dialects with named server-side statements.
type Preparer interface {
	Prepare(ctx context.Context, conn *sql.Conn, name, query string) error
	RunPrepared(ctx context.Context, conn *sql.Conn, name string, binds []any, opts RunOptions) (*Result, error)
}

// TxStater is implemented by Dialects that know a session's transaction
// state: 'I' idle, 'T' in a transaction, 'E' in a failed one, 0 unknown.
type TxStater interface {
	TxStatus(conn *sql.Conn) byte
}

// ErrorDescriber is implemented by Dialects whose errors have more to tell
// than Error(): the message to raise with, and named fields.
type ErrorDescriber interface {
	DescribeError(err error) (message string, fields map[string]string, ok bool)
}

// ErrConnLost marks (errors.Is) an error that ended the connection.
var ErrConnLost = errors.New("connection lost")

func connLost(d Dialect, err error) bool {
	if l, ok := d.(interface{ ConnLost(error) bool }); ok && l.ConnLost(err) {
		return true
	}
	var op *net.OpError
	return errors.Is(err, ErrConnLost) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) || errors.As(err, &op)
}

// backslashEscapes reports whether \ escapes in d's string literals.
func backslashEscapes(d Dialect) bool {
	b, ok := d.(interface{ BackslashEscapes() bool })
	return ok && b.BackslashEscapes()
}

// runStatement runs one statement, which returns rows or does not.
func runStatement(ctx context.Context, d Dialect, conn *sql.Conn, query string, binds []any, opts RunOptions) (*Result, error) {
	if r, ok := d.(Runner); ok {
		return r.Run(ctx, conn, query, binds, opts)
	}
	if opts.NoRows {
		return ExecSQL(ctx, conn, query, binds)
	}
	args, err := plainBinds(binds)
	if err != nil {
		return nil, err
	}
	if ReturnsRows(query, backslashEscapes(d)) {
		return queryRows(ctx, conn, query, args)
	}
	return ExecSQL(ctx, conn, query, args)
}

// ExecSQL runs query, all its statements where the driver allows several,
// without its rows.
func ExecSQL(ctx context.Context, conn *sql.Conn, query string, binds []any) (*Result, error) {
	args, err := plainBinds(binds)
	if err != nil {
		return nil, err
	}
	res, err := conn.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	out := &Result{}
	if n, err := res.RowsAffected(); err == nil {
		out.AffectedRows = n
	}
	if id, err := res.LastInsertId(); err == nil {
		out.LastInsertID = id
	}
	return out, nil
}

func queryRows(ctx context.Context, conn *sql.Conn, query string, args []any) (*Result, error) {
	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &Result{}
	if out.Columns, err = rows.Columns(); err != nil {
		return nil, err
	}
	out.Types = make([]string, len(out.Columns))
	if meta, err := rows.ColumnTypes(); err == nil {
		for i, m := range meta {
			out.Types[i] = m.DatabaseTypeName()
		}
	}
	dest := make([]any, len(out.Columns))
	for rows.Next() {
		row := make([]any, len(out.Columns))
		for i := range row {
			dest[i] = &row[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		for i, v := range row {
			row[i] = plainValue(v, out.Types[i])
		}
		out.Rows = append(out.Rows, row)
	}
	// an error in a later result (CALL, several statements) counts too
	for rows.NextResultSet() {
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out.AffectedRows = int64(len(out.Rows))
	return out, nil
}

// plainValue makes a driver's value one of Result's, by the column's type.
func plainValue(v any, typ string) any {
	switch x := v.(type) {
	case []byte:
		return textValue(x, typ)
	case string:
		return textValue([]byte(x), typ)
	case float32:
		return float64(x)
	case time.Time:
		if typ == "DATE" {
			return x.Format(time.DateOnly)
		}
		return x.Format("2006-01-02 15:04:05.999999999")
	}
	return v
}

func textValue(b []byte, typ string) any {
	if strings.HasPrefix(typ, "UNSIGNED ") {
		if n, err := strconv.ParseUint(string(b), 10, 64); err == nil {
			return n
		}
	}
	switch {
	case strings.HasSuffix(typ, "BLOB"), strings.HasSuffix(typ, "BINARY"), typ == "BIT", typ == "GEOMETRY", typ == "BYTEA":
		return b // Scan into an any made the copy
	}
	return string(b)
}

// plainBinds turns the binds database/sql has no value for (a Hash, an
// Array) into JSON text.
func plainBinds(binds []any) ([]any, error) {
	out := binds
	for i, b := range binds {
		switch b.(type) {
		case map[string]any, []any:
			text, err := JSONBind(b)
			if err != nil {
				return nil, err
			}
			if &out[0] == &binds[0] {
				out = append([]any(nil), binds...)
			}
			out[i] = text
		}
	}
	return out, nil
}

// JSONBind is the JSON text of a Hash or Array bind.
func JSONBind(v any) (string, error) {
	text, err := json.Marshal(v)
	return string(text), err
}
