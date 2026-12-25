// Package gosqlmysql registers the MySQL database/sql driver and Dialect for
// package gosql using github.com/go-sql-driver/mysql.
package gosqlmysql

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	gomysql "github.com/go-sql-driver/mysql"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/goext/gosql"
)

const Version = "0.1.0"

const (
	mysqlFlagFoundRows       = 2
	mysqlFlagMultiStatements = 65536
)

type mysqlDialect struct{}

func (mysqlDialect) Name() string      { return "mysql" }
func (mysqlDialect) SQLDriver() string { return "mysql" }

func (mysqlDialect) BuildDSN(cfg map[string]any) (string, error) {
	if s := strOpt(cfg, "dsn", "url"); s != "" {
		return s, nil
	}
	mc := gomysql.NewConfig()
	mc.Net = "tcp"
	mc.Addr = "127.0.0.1:3306"
	mc.AllowNativePasswords = true
	// a date or time stays the server's text ("0000-00-00" has no time.Time)
	mc.ParseTime = false

	host := strOpt(cfg, "host")
	if host == "" {
		host = "127.0.0.1"
	}
	port := 3306
	if v, ok := cfg["port"]; ok && v != nil {
		switch x := v.(type) {
		case int64:
			port = int(x)
		case int:
			port = x
		default:
			if n, err := strconv.Atoi(fmt.Sprint(x)); err == nil {
				port = n
			}
		}
	}
	// Match Rails TrilogyAdapter/Mysql2Adapter: socket overrides host/port.
	if sock := strOpt(cfg, "socket"); sock != "" {
		mc.Net = "unix"
		mc.Addr = sock
	} else {
		mc.Addr = net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(port))
	}
	if u := strOpt(cfg, "username", "user"); u != "" {
		mc.User = u
	}
	if p := strOpt(cfg, "password", "pass"); p != "" {
		mc.Passwd = p
	}
	if db := strOpt(cfg, "database", "db"); db != "" {
		mc.DBName = db
	}
	if enc := strOpt(cfg, "encoding", "charset"); enc != "" {
		mc.Params = map[string]string{"charset": enc}
	}
	if col := strOpt(cfg, "collation"); col != "" {
		mc.Collation = col
	}
	switch strings.ToLower(strOpt(cfg, "default_timezone", "timezone")) {
	case "utc":
		mc.Loc = time.UTC
	case "local":
		mc.Loc = time.Local
	}

	if d, ok := durOpt(cfg, "connect_timeout", "timeout"); ok {
		mc.Timeout = d
	}
	if d, ok := durOpt(cfg, "read_timeout"); ok {
		mc.ReadTimeout = d
	}
	if d, ok := durOpt(cfg, "write_timeout"); ok {
		mc.WriteTimeout = d
	}

	// Match Rails Mysql2Adapter (FOUND_ROWS) and TrilogyAdapter (found_rows: true).
	if raw, has := cfg["found_rows"]; has && raw != nil {
		mc.ClientFoundRows = boolOpt(cfg, "found_rows")
	} else {
		mc.ClientFoundRows = true
	}
	if hasFlag(cfg["flags"], mysqlFlagFoundRows, "FOUND_ROWS") {
		mc.ClientFoundRows = true
	}
	if boolOpt(cfg, "multi_statements", "multi_statement") || hasFlag(cfg["flags"], mysqlFlagMultiStatements, "MULTI_STATEMENTS") {
		mc.MultiStatements = true
	}
	if boolOpt(cfg, "local_infile") {
		mc.AllowAllFiles = true
	}

	if tlsName, err := configureTLS(cfg); err != nil {
		return "", err
	} else if tlsName != "" {
		mc.TLSConfig = tlsName
	}

	return mc.FormatDSN(), nil
}

// configureTLS gives go-sql-driver's name for the TLS settings of cfg, "" for
// none. ssl_mode has MySQL's meanings; one it does not know is an error, never
// a plain connection.
func configureTLS(cfg map[string]any) (string, error) {
	given := strOpt(cfg, "ssl_mode", "sslmode")
	mode := strings.NewReplacer("-", "_").Replace(strings.ToLower(given))
	mode = strings.TrimPrefix(mode, "ssl_mode_")
	caPath := strOpt(cfg, "sslca", "ssl_ca")
	certPath := strOpt(cfg, "sslcert", "ssl_cert")
	keyPath := strOpt(cfg, "sslkey", "ssl_key")
	files := caPath != "" || certPath != "" || keyPath != ""

	switch mode {
	case "":
		if !files {
			return "", nil
		}
		// as MySQL's client: a CA is given to be checked
		mode = "required"
		if caPath != "" {
			mode = "verify_ca"
		}
	case "disabled", "false":
		return "", nil
	case "preferred":
		if !files {
			return "preferred", nil // plain if the server has no TLS
		}
		mode = "required"
	case "required", "skip_verify", "verify_ca", "verify_identity":
	case "true":
		mode = "verify_identity"
	default:
		// numbers too: mysql2's and trilogy's differ
		return "", fmt.Errorf("gosql-mysql: unknown ssl_mode %q (disabled, preferred, required, verify_ca, verify_identity)", given)
	}
	switch {
	case files:
	case mode == "verify_identity":
		return "true", nil
	case mode != "verify_ca":
		return "skip-verify", nil
	}

	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12}
	id := sha256.New() // names the settings, so that connecting again registers nothing new
	fmt.Fprintf(id, "%s\n", mode)
	read := func(option, path string) ([]byte, error) {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("gosql-mysql: reading %s: %w", option, err)
		}
		fmt.Fprintf(id, "%s %d\n%s", option, len(b), b)
		return b, nil
	}
	if caPath != "" {
		pem, err := read("sslca", caPath)
		if err != nil {
			return "", err
		}
		tlsCfg.RootCAs = x509.NewCertPool()
		if !tlsCfg.RootCAs.AppendCertsFromPEM(pem) {
			return "", fmt.Errorf("gosql-mysql: invalid PEM in sslca %q", caPath)
		}
	}
	if certPath != "" || keyPath != "" {
		certPEM, err := read("sslcert", certPath)
		if err != nil {
			return "", err
		}
		keyPEM, err := read("sslkey", keyPath)
		if err != nil {
			return "", err
		}
		cert, err := tls.X509KeyPair(certPEM, keyPEM)
		if err != nil {
			return "", fmt.Errorf("gosql-mysql: loading sslcert/sslkey: %w", err)
		}
		tlsCfg.Certificates = []tls.Certificate{cert}
	}
	switch mode {
	case "required", "skip_verify":
		tlsCfg.InsecureSkipVerify = true
	case "verify_ca":
		// crypto/tls checks the chain and the host name or neither: the
		// chain alone is checked here
		tlsCfg.InsecureSkipVerify = true
		tlsCfg.VerifyConnection = verifyChain(tlsCfg.RootCAs)
	}
	name := fmt.Sprintf("gosql_mysql_%x", id.Sum(nil)[:12])
	return name, gomysql.RegisterTLSConfig(name, tlsCfg)
}

// verifyChain checks a server's certificate against roots (nil: the system's),
// not its host name.
func verifyChain(roots *x509.CertPool) func(tls.ConnectionState) error {
	return func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 {
			return errors.New("the server gave no certificate")
		}
		opts := x509.VerifyOptions{Roots: roots, Intermediates: x509.NewCertPool()}
		for _, cert := range cs.PeerCertificates[1:] {
			opts.Intermediates.AddCert(cert)
		}
		_, err := cs.PeerCertificates[0].Verify(opts)
		return err
	}
}

// ConnLost reports whether err is go-sql-driver's word for a dead connection.
func (mysqlDialect) ConnLost(err error) bool { return errors.Is(err, gomysql.ErrInvalidConn) }

// BackslashEscapes tells gosql how MySQL's string literals escape.
func (mysqlDialect) BackslashEscapes() bool { return true }

func (d mysqlDialect) ConfigureConn(ctx context.Context, conn *sql.Conn, cfg map[string]any) error {
	vars := map[string]any{}
	if userVars, ok := cfg["variables"].(map[string]any); ok {
		for k, v := range userVars {
			vars[k] = v
		}
	}
	// Match Rails AbstractMysqlAdapter: default wait_timeout to 2147483 unless overridden.
	if _, has := vars["wait_timeout"]; !has {
		wt := 2147483
		if raw, ok := cfg["wait_timeout"]; ok && raw != nil {
			if n, err := strconv.Atoi(fmt.Sprint(raw)); err == nil {
				wt = n
			}
		}
		vars["wait_timeout"] = wt
	}

	var assignments []string
	// Match Rails AbstractMysqlAdapter sql_mode handling (strict defaults to true).
	if rawMode, hasMode := vars["sql_mode"]; hasMode {
		delete(vars, "sql_mode")
		if rawMode != nil {
			assignments = append(assignments, fmt.Sprintf("@@SESSION.sql_mode = %s", d.formatVarValue(rawMode)))
		}
	} else {
		strictVal, hasStrict := cfg["strict"]
		isDefault := false
		if hasStrict {
			s := fmt.Sprint(strictVal)
			isDefault = strings.EqualFold(s, "default") || strings.EqualFold(s, ":default")
		}
		if !isDefault {
			strict := true
			if hasStrict && strictVal != nil {
				strict = boolOpt(cfg, "strict")
			}
			var modeExpr string
			if strict {
				modeExpr = "CONCAT(@@sql_mode, ',STRICT_ALL_TABLES,NO_AUTO_VALUE_ON_ZERO')"
			} else {
				modeExpr = "CONCAT(REPLACE(REPLACE(REPLACE(@@sql_mode, 'STRICT_TRANS_TABLES', ''), 'STRICT_ALL_TABLES', ''), 'TRADITIONAL', ''), ',NO_AUTO_VALUE_ON_ZERO')"
			}
			assignments = append(assignments, "@@SESSION.sql_mode = "+modeExpr)
		}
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
		assignments = append(assignments, fmt.Sprintf("@@SESSION.%s = %s", k, d.formatVarValue(v)))
	}
	if len(assignments) == 0 {
		return nil
	}
	_, err := conn.ExecContext(ctx, "SET "+strings.Join(assignments, ", "))
	return err
}

func (d mysqlDialect) formatVarValue(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "1"
		}
		return "0"
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	default:
		s := fmt.Sprint(x)
		if strings.EqualFold(s, "default") || strings.EqualFold(s, ":default") {
			return "DEFAULT"
		}
		return "'" + d.EscapeString(s) + "'"
	}
}

func (mysqlDialect) EscapeString(s string) string {
	var sb strings.Builder
	sb.Grow(len(s) + 8)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case 0:
			sb.WriteString(`\0`)
		case '\n':
			sb.WriteString(`\n`)
		case '\r':
			sb.WriteString(`\r`)
		case '\\':
			sb.WriteString(`\\`)
		case '\'':
			sb.WriteString(`\'`)
		case '"':
			sb.WriteString(`\"`)
		case '\x1a':
			sb.WriteString(`\Z`)
		default:
			sb.WriteByte(s[i])
		}
	}
	return sb.String()
}

func (mysqlDialect) QuoteColumnName(name string) string {
	return "`" + strings.ReplaceAll(name, "`", "``") + "`"
}

func (mysqlDialect) ErrorCode(err error) (int, string, bool) {
	var me *gomysql.MySQLError
	if errors.As(err, &me) {
		return int(me.Number), string(me.SQLState[:]), true
	}
	return 0, "", false
}

func hasFlag(v any, bit int64, name string) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case int:
		return int64(x)&bit != 0
	case int64:
		return x&bit != 0
	case string:
		return strings.EqualFold(x, name)
	case []any:
		for _, item := range x {
			if strings.EqualFold(fmt.Sprint(item), name) {
				return true
			}
		}
	}
	return false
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

func durOpt(cfg map[string]any, keys ...string) (time.Duration, bool) {
	for _, k := range keys {
		if v, ok := cfg[k]; ok && v != nil {
			if secs, err := strconv.ParseFloat(fmt.Sprint(v), 64); err == nil && secs > 0 {
				return time.Duration(secs * float64(time.Second)), true
			}
		}
	}
	return 0, false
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
	gosql.RegisterDialect(mysqlDialect{}, "mysql2", "trilogy")
	gosql.RegisterAdapter(adapterRb, adapterMrb, "gosql_mysql")
	oruby.LazyGem("gosql/mysql", initGoSQLMySQL)
	oruby.GemAlias("gosql-mysql", "gosql/mysql")
}

func initGoSQLMySQL(mrb *oruby.MrbState) any {
	mod := gosql.Ensure(mrb)
	sub := mrb.DefineModuleUnder(mod, "MySQL")
	mrb.ConstSet(sub, mrb.Intern("VERSION"), mrb.StrNew(Version))
	return nil
}
