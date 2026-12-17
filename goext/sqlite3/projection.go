package sqlite3

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode"

	rt "github.com/oruby/oruby/rt"
)

// The connection owns its prepared statements. Uncached shapes are closed
// after use, so inputs with many distinct SQL strings cannot grow the cache.
const projectionCacheLimit = 16

var errProjectionWrite = errors.New("JSON projection requires a read-only statement")

type jsonProjection struct {
	query  string
	encode func(*sql.Rows) ([]byte, error)
}

var jsonProjections sync.Map

// RegisterJSONProjection makes a generated encoder available to
// SQLite3::Database#oruby_query_typed_json. Each call uses the receiver's
// connection and the same read-only checks as the generic projection.
func RegisterJSONProjection(name, query string, encode func(*sql.Rows) ([]byte, error)) {
	if _, exists := jsonProjections.LoadOrStore(name, jsonProjection{query, encode}); exists {
		panic("duplicate SQLite JSON projection: " + name)
	}
}

func (d *sqliteDB) prepareProjection(ctx context.Context, query string) (*sql.Stmt, bool, error) {
	if stmt := d.projections[query]; stmt != nil {
		return stmt, true, nil
	}
	trimmed := strings.TrimSpace(query)
	end := strings.IndexFunc(trimmed, func(r rune) bool { return !unicode.IsLetter(r) })
	if end < 0 {
		end = len(trimmed)
	}
	keyword := trimmed[:end]
	if !strings.EqualFold(keyword, "SELECT") && !strings.EqualFold(keyword, "WITH") {
		return nil, false, errors.New("JSON projection requires SELECT or WITH")
	}
	if err := requireReadOnlySQLite(ctx, d.conn, query); err != nil {
		return nil, false, err
	}
	stmt, err := d.conn.PrepareContext(ctx, query)
	if err != nil {
		return nil, false, err
	}
	if len(d.projections) >= projectionCacheLimit {
		return stmt, false, nil
	}
	if d.projections == nil {
		d.projections = make(map[string]*sql.Stmt)
	}
	d.projections[query] = stmt
	return stmt, true, nil
}

func dbQueryJSON(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return dbProjectionJSON(mrb, self, false)
}

func dbQueryFirstJSON(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return dbProjectionJSON(mrb, self, true)
}

func dbProjectionJSON(mrb *rt.MrbState, self rt.Value, first bool) rt.MrbValue {
	return runProjectionJSON(mrb, self, "SQL", func(query string) (jsonProjection, error) {
		return jsonProjection{query, func(rows *sql.Rows) ([]byte, error) {
			return projectionJSON(rows, first)
		}}, nil
	})
}

func dbQueryTypedJSON(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return runProjectionJSON(mrb, self, "projection name", func(name string) (jsonProjection, error) {
		value, ok := jsonProjections.Load(name)
		if !ok {
			return jsonProjection{}, fmt.Errorf("unknown SQLite JSON projection %q", name)
		}
		return value.(jsonProjection), nil
	})
}

func runProjectionJSON(mrb *rt.MrbState, self rt.Value, argument string, resolve func(string) (jsonProjection, error)) rt.MrbValue {
	d := requireOpenDB(mrb, self)
	if d == nil {
		return mrb.NilValue()
	}
	args := mrb.GetArgs()
	if !args.Item(0).IsString() {
		return mrb.Raisef(mrb.ETypeError(), "expected a %s String", argument)
	}
	projection, err := resolve(mrb.String(args.Item(0)))
	if err != nil {
		return mrb.Raise(mrb.EArgumentError(), err.Error())
	}
	binds, err := extractBindArgs(mrb, args, 1)
	if err != nil {
		return mrb.Raise(mrb.ETypeError(), err.Error())
	}

	ctx := mrb.GoContext()
	stmt, cached, err := d.prepareProjection(ctx, projection.query)
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	if !cached {
		defer stmt.Close()
	}
	rows, err := stmt.QueryContext(ctx, binds...)
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	defer rows.Close()
	body, err := projection.encode(rows)
	if err != nil {
		return raiseSQLiteError(mrb, d, err)
	}
	if body == nil {
		return mrb.NilValue()
	}
	return mrb.StrNew(string(body))
}

func projectionJSON(rows *sql.Rows, first bool) ([]byte, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	if len(columns) == 0 {
		return nil, errors.New("JSON projection returned no columns")
	}
	keys := make([][]byte, len(columns))
	seen := make(map[string]bool, len(columns))
	for i, column := range columns {
		if seen[column] {
			return nil, fmt.Errorf("duplicate JSON column %q", column)
		}
		seen[column] = true
		keys[i] = AppendProjectionString(nil, column)
	}
	values := make([]any, len(keys))
	dest := make([]any, len(keys))
	for i := range dest {
		dest[i] = &values[i]
	}
	var body []byte
	if !first {
		body = append(body, '[')
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		if !first && len(body) > 1 {
			body = append(body, ',')
		}
		body = append(body, '{')
		for i, value := range values {
			if i != 0 {
				body = append(body, ',')
			}
			body = append(body, keys[i]...)
			body = append(body, ':')
			switch value := value.(type) {
			case []byte:
				return nil, fmt.Errorf("JSON column %q is binary", columns[i])
			case nil:
				body = append(body, "null"...)
			case int64:
				body = strconv.AppendInt(body, value, 10)
			case string:
				body = AppendProjectionString(body, value)
			case bool:
				if value {
					body = append(body, '1')
				} else {
					body = append(body, '0')
				}
			default:
				encoded, err := json.Marshal(value)
				if err != nil {
					return nil, err
				}
				body = append(body, encoded...)
			}
		}
		body = append(body, '}')
		if first {
			return body, rows.Err()
		}
	}
	if !first {
		body = append(body, ']')
	}
	return body, rows.Err()
}

// AppendProjectionString appends a string using the generic projection's
// JSON escaping rules.
func AppendProjectionString(dst []byte, s string) []byte {
	// The common unescaped ASCII case can go straight into the response
	// buffer. Marshal preserves the projection's existing escaping rules.
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c < ' ', c >= 0x7f, c == '"', c == '\\', c == '<', c == '>', c == '&':
			encoded, _ := json.Marshal(s)
			return append(dst, encoded...)
		}
	}
	dst = append(dst, '"')
	dst = append(dst, s...)
	return append(dst, '"')
}
