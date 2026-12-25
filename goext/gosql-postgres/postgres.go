// Package gosqlpostgres registers the PostgreSQL database/sql driver and
// Dialect for package gosql using github.com/jackc/pgx/v5/stdlib.
package gosqlpostgres

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/goext/gosql"
	_ "github.com/oruby/oruby/goext/pg" // Rails' PostgreSQL adapter requires it
)

const Version = "0.1.0"

type postgresDialect struct{}

func (postgresDialect) Name() string      { return "postgres" }
func (postgresDialect) SQLDriver() string { return "pgx" }

func (postgresDialect) BuildDSN(cfg map[string]any) (string, error) {
	if s := strOpt(cfg, "dsn", "url"); s != "" {
		return s, nil
	}
	host := strOpt(cfg, "host")
	if host == "" {
		host = "127.0.0.1"
	}
	port := strOpt(cfg, "port")
	if port == "" {
		port = "5432"
	}
	u := &url.URL{
		Scheme: "postgres",
	}
	q := url.Values{}

	// Unix socket directories start with '/' in libpq / Rails database.yml.
	if strings.HasPrefix(host, "/") {
		q.Set("host", host)
		if p := strOpt(cfg, "port"); p != "" {
			q.Set("port", p)
		}
	} else {
		u.Host = net.JoinHostPort(strings.Trim(host, "[]"), port)
	}

	user := strOpt(cfg, "username", "user")
	pass := strOpt(cfg, "password", "pass")
	if user != "" {
		if pass != "" {
			u.User = url.UserPassword(user, pass)
		} else {
			u.User = url.User(user)
		}
	}
	if db := strOpt(cfg, "database", "dbname", "db"); db != "" {
		u.Path = "/" + db
	}

	// Standard libpq / pg / Rails database.yml query parameters.
	for _, key := range []string{
		"sslmode", "sslcert", "sslkey", "sslrootcert", "sslpassword",
		"sslnegotiation", "target_session_attrs", "options", "application_name",
	} {
		if v := strOpt(cfg, key); v != "" {
			q.Set(key, v)
		}
	}
	if err := libpqOnlyOptions(cfg, q); err != nil {
		return "", err
	}
	if ct := strOpt(cfg, "connect_timeout", "timeout"); ct != "" {
		q.Set("connect_timeout", ct)
	}
	if enc := strOpt(cfg, "encoding", "client_encoding"); enc != "" {
		q.Set("client_encoding", enc)
	}
	// Match Rails PostgreSQLAdapter: default client_min_messages to "warning".
	if mm := strOpt(cfg, "min_messages", "client_min_messages"); mm != "" {
		q.Set("client_min_messages", mm)
	} else {
		q.Set("client_min_messages", "warning")
	}
	if sp := strOpt(cfg, "schema_search_path", "schema_order"); sp != "" {
		q.Set("search_path", sp)
	}
	if ps, ok := cfg["prepared_statements"].(bool); ok && !ps {
		q.Set("default_query_exec_mode", "simple_protocol")
	}

	if len(q) > 0 {
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

// libpqOnlyOptions handles the libpq options pgx does not know, which it
// would send to the server as settings: what asks for security it cannot give
// is an error, the rest (keepalives, which Go turns on itself) is left out.
func libpqOnlyOptions(cfg map[string]any, q url.Values) error {
	unsupported := func(key, v string) error {
		return fmt.Errorf("gosql-postgres: %s=%s is not supported", key, v)
	}
	if v := strOpt(cfg, "sslcrl"); v != "" {
		return unsupported("sslcrl", v)
	}
	if v := strOpt(cfg, "gssencmode"); v == "require" {
		return unsupported("gssencmode", v)
	}
	// Go's TLS client offers TLS 1.2 and 1.3
	switch v := strOpt(cfg, "ssl_min_protocol_version"); v {
	case "", "TLSv1", "TLSv1.1", "TLSv1.2":
	default:
		return unsupported("ssl_min_protocol_version", v)
	}
	if v := strOpt(cfg, "ssl_max_protocol_version"); v != "" && v != "TLSv1.3" {
		return unsupported("ssl_max_protocol_version", v)
	}
	if v := strOpt(cfg, "requiressl"); (v == "1" || v == "true") && !q.Has("sslmode") {
		q.Set("sslmode", "require")
	}
	if v := strOpt(cfg, "fallback_application_name"); v != "" && !q.Has("application_name") {
		q.Set("application_name", v)
	}
	return nil
}

func (d postgresDialect) ConfigureConn(ctx context.Context, conn *sql.Conn, cfg map[string]any) error {
	// Match Rails PostgreSQLAdapter#configure_connection defaults.
	for _, stmt := range []string{
		"SET standard_conforming_strings = on",
		"SET intervalstyle = iso_8601",
	} {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}

	vars, ok := cfg["variables"].(map[string]any)
	if !ok || len(vars) == 0 {
		return nil
	}
	keys := make([]string, 0, len(vars))
	for k := range vars {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := vars[k]
		if v == nil || !gosql.IsSafeIdent(k) {
			continue
		}
		var stmt string
		if s, isStr := v.(string); isStr && (strings.EqualFold(s, "default") || strings.EqualFold(s, ":default")) {
			stmt = fmt.Sprintf("SET SESSION %s TO DEFAULT", k)
		} else {
			stmt = fmt.Sprintf("SET SESSION %s TO %s", k, d.formatVarValue(v))
		}
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func (d postgresDialect) formatVarValue(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "TRUE"
		}
		return "FALSE"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	default:
		return "'" + d.EscapeString(fmt.Sprint(x)) + "'"
	}
}

func (postgresDialect) EscapeString(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func (postgresDialect) QuoteColumnName(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (postgresDialect) ErrorCode(err error) (int, string, bool) {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return 0, pe.Code, true
	}
	return 0, "", false
}

// DescribeError gives the message as libpq writes it, with the server's DETAIL
// and HINT, and the error's fields.
func (postgresDialect) DescribeError(err error) (string, map[string]string, bool) {
	var pe *pgconn.PgError
	if !errors.As(err, &pe) {
		return "", nil, false
	}
	msg := pe.Severity + ":  " + pe.Message + "\n"
	if pe.Detail != "" {
		msg += "DETAIL:  " + pe.Detail + "\n"
	}
	if pe.Hint != "" {
		msg += "HINT:  " + pe.Hint + "\n"
	}
	fields := map[string]string{}
	for k, v := range map[string]string{
		"severity": pe.Severity, "message": pe.Message, "detail": pe.Detail, "hint": pe.Hint,
		"schema": pe.SchemaName, "table": pe.TableName, "column": pe.ColumnName,
		"constraint": pe.ConstraintName, "routine": pe.Routine,
	} {
		if v != "" {
			fields[k] = v
		}
	}
	return msg, fields, true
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

//go:embed adapter.rb
var adapterRb []byte

//go:generate ../../mruby/build/host/bin/mrbc -o adapter.mrb adapter.rb

//go:embed adapter.mrb
var adapterMrb []byte

func init() {
	gosql.RegisterDialect(postgresDialect{}, "postgresql", "pg")
	gosql.RegisterAdapter(adapterRb, adapterMrb, "gosql_postgres", "gosql_postgresql")
	oruby.LazyGem("gosql/postgres", initGoSQLPostgres)
	for _, alias := range []string{"gosql-postgres", "gosql/postgresql", "gosql/pg"} {
		oruby.GemAlias(alias, "gosql/postgres")
	}
}

func initGoSQLPostgres(mrb *oruby.MrbState) any {
	mod := gosql.Ensure(mrb)
	sub := mrb.DefineModuleUnder(mod, "Postgres")
	mrb.ConstSet(sub, mrb.Intern("VERSION"), mrb.StrNew(Version))
	return nil
}
