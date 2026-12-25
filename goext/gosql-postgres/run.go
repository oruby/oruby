package gosqlpostgres

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/oruby/oruby/goext/gosql"
)

// Statements run on pgx's protocol connection, as libpq would run them: binds
// go as text the server gives a type (an Integer can be a text parameter), and
// values come as the server's text, with their type's OID and modifier.

const (
	oidBool   = 16
	oidBytea  = 17
	oidInt8   = 20
	oidInt2   = 21
	oidInt4   = 23
	oidOid    = 26
	oidFloat4 = 700
	oidFloat8 = 701
)

func withPg(conn *sql.Conn, fn func(pg *pgconn.PgConn) error) error {
	return conn.Raw(func(dc any) error {
		pg := dc.(*stdlib.Conn).Conn().PgConn()
		err := fn(pg)
		if err != nil && pg.IsClosed() {
			return errors.Join(err, gosql.ErrConnLost)
		}
		return err
	})
}

// Run runs query; without binds it may hold several statements, and the last
// one's result is given.
func (postgresDialect) Run(ctx context.Context, conn *sql.Conn, query string, binds []any, opts gosql.RunOptions) (res *gosql.Result, err error) {
	err = withPg(conn, func(pg *pgconn.PgConn) error {
		if len(binds) > 0 {
			values, formats, err := encodeBinds(binds)
			if err != nil {
				return err
			}
			res, err = readResult(pg.ExecParams(ctx, query, values, nil, formats, nil).Read(), opts)
			return err
		}
		last := &pgconn.Result{}
		all := pg.Exec(ctx, query)
		for all.NextResult() {
			last = all.ResultReader().Read()
		}
		if err := all.Close(); err != nil {
			return err
		}
		res, err = readResult(last, opts)
		return err
	})
	return res, err
}

func (postgresDialect) Prepare(ctx context.Context, conn *sql.Conn, name, query string) error {
	return withPg(conn, func(pg *pgconn.PgConn) error {
		_, err := pg.Prepare(ctx, name, query, nil)
		return err
	})
}

func (postgresDialect) RunPrepared(ctx context.Context, conn *sql.Conn, name string, binds []any, opts gosql.RunOptions) (res *gosql.Result, err error) {
	err = withPg(conn, func(pg *pgconn.PgConn) error {
		values, formats, err := encodeBinds(binds)
		if err != nil {
			return err
		}
		res, err = readResult(pg.ExecPrepared(ctx, name, values, formats, nil).Read(), opts)
		return err
	})
	return res, err
}

func (postgresDialect) TxStatus(conn *sql.Conn) (status byte) {
	_ = withPg(conn, func(pg *pgconn.PgConn) error {
		if !pg.IsClosed() {
			status = pg.TxStatus()
		}
		return nil
	})
	return status
}

func encodeBinds(binds []any) (values [][]byte, formats []int16, err error) {
	values, formats = make([][]byte, len(binds)), make([]int16, len(binds))
	for i, b := range binds {
		switch x := b.(type) {
		case nil:
		case []byte:
			values[i], formats[i] = x, pgtype.BinaryFormatCode
		default:
			text, err := bindText(x)
			if err != nil {
				return nil, nil, err
			}
			values[i] = []byte(text)
		}
	}
	return values, formats, nil
}

func bindText(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case []byte:
		return `\x` + hex.EncodeToString(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64), nil // NaN and +Inf are PostgreSQL's words too
	case bool:
		return strconv.FormatBool(x), nil
	case time.Time:
		return x.Format("2006-01-02 15:04:05.999999Z07:00"), nil
	case map[string]any:
		return gosql.JSONBind(x)
	case []any:
		return arrayText(x)
	}
	return "", fmt.Errorf("no PostgreSQL value for %T", v)
}

// arrayText is PostgreSQL's array literal: {1,NULL,"a b",{2}}
func arrayText(items []any) (string, error) {
	parts := make([]string, len(items))
	for i, item := range items {
		if item == nil {
			parts[i] = "NULL"
			continue
		}
		text, err := bindText(item)
		if err != nil {
			return "", err
		}
		if _, nested := item.([]any); !nested {
			text = `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(text) + `"`
		}
		parts[i] = text
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

var typeNames = pgtype.NewMap()

func readResult(r *pgconn.Result, opts gosql.RunOptions) (*gosql.Result, error) {
	if r.Err != nil {
		return nil, r.Err
	}
	n := len(r.FieldDescriptions)
	res := &gosql.Result{
		Columns:      make([]string, n),
		Types:        make([]string, n),
		TypeOIDs:     make([]uint32, n),
		TypeMods:     make([]int32, n),
		Rows:         make([][]any, len(r.Rows)),
		AffectedRows: r.CommandTag.RowsAffected(),
	}
	for i, f := range r.FieldDescriptions {
		res.Columns[i], res.TypeOIDs[i], res.TypeMods[i] = f.Name, f.DataTypeOID, f.TypeModifier
		if t, ok := typeNames.TypeForOID(f.DataTypeOID); ok {
			res.Types[i] = strings.ToUpper(t.Name)
		} else {
			res.Types[i] = strconv.FormatUint(uint64(f.DataTypeOID), 10)
		}
	}
	for i, values := range r.Rows {
		row := make([]any, n)
		for j, v := range values {
			if v != nil {
				row[j] = decodeText(string(v), res.TypeOIDs[j], opts)
			}
		}
		res.Rows[i] = row
	}
	return res, nil
}

func decodeText(s string, oid uint32, opts gosql.RunOptions) any {
	switch oid {
	case oidBool:
		return s == "t"
	case oidInt8, oidInt2, oidInt4, oidOid:
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return n
		}
	case oidFloat4, oidFloat8:
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	case oidBytea:
		if digits, ok := strings.CutPrefix(s, `\x`); ok && !opts.RawBytea {
			if b, err := hex.DecodeString(digits); err == nil {
				return b
			}
		}
	}
	return s
}
