// Package gosql provides a database/sql bridge and ActiveRecord adapter for
// ORuby (both cgo and pure runtimes). Database drivers are plugged in via small
// sub-gems (gosql-mysql, gosql-postgres, gosql-sqlite, ...) that blank-import a
// Go database/sql driver and register a Dialect.
package gosql

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Dialect supplies driver-specific behavior that Go's database/sql does not
// provide: DSN construction from a Ruby config Hash, string escaping,
// identifier quoting, and vendor error code extraction.
type Dialect interface {
	Name() string
	SQLDriver() string
	BuildDSN(cfg map[string]any) (string, error)
	EscapeString(s string) string
	QuoteColumnName(name string) string
	ErrorCode(err error) (int, string, bool)
}

// ConnConfigurer is an optional interface implemented by Dialects that need to
// run session-level setup statements (e.g. SET / PRAGMA) on each new
// connection, before its first use.
type ConnConfigurer interface {
	ConfigureConn(ctx context.Context, conn Execer, cfg map[string]any) error
}

// Execer runs a statement without rows; ConfigureConn's takes no arguments.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// IsSafeIdent reports whether s is a valid SQL identifier (or dot-separated
// identifier such as "a.b") containing only ASCII letters, digits, and '_'.
func IsSafeIdent(s string) bool {
	if s == "" {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if part == "" {
			return false
		}
		for i := 0; i < len(part); i++ {
			c := part[i]
			isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
			isDigit := c >= '0' && c <= '9'
			if i == 0 && !isLetter {
				return false
			}
			if !isLetter && !isDigit {
				return false
			}
		}
	}
	return true
}

var (
	dialectMu        sync.RWMutex
	dialectsByName   = map[string]Dialect{}
	canonicalDialect []string
)

// RegisterDialect registers d under d.Name() and any optional aliases
// (case-insensitive).
func RegisterDialect(d Dialect, aliases ...string) {
	if d == nil {
		return
	}
	dialectMu.Lock()
	defer dialectMu.Unlock()

	name := strings.ToLower(strings.TrimSpace(d.Name()))
	if name == "" {
		return
	}
	if _, exists := dialectsByName[name]; !exists {
		canonicalDialect = append(canonicalDialect, name)
		sort.Strings(canonicalDialect)
	}
	dialectsByName[name] = d
	for _, a := range aliases {
		a = strings.ToLower(strings.TrimSpace(a))
		if a != "" {
			dialectsByName[a] = d
		}
	}
}

// LookupDialect finds a registered Dialect by name or alias (case-insensitive).
func LookupDialect(name string) (Dialect, bool) {
	dialectMu.RLock()
	defer dialectMu.RUnlock()
	d, ok := dialectsByName[strings.ToLower(strings.TrimSpace(name))]
	return d, ok
}

// DialectNames returns the sorted canonical names of registered dialects.
func DialectNames() []string {
	dialectMu.RLock()
	defer dialectMu.RUnlock()
	out := make([]string, len(canonicalDialect))
	copy(out, canonicalDialect)
	return out
}

// AllDrivers returns the sorted, deduplicated union of registered dialect
// names and Go's sql.Drivers().
func AllDrivers() []string {
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, d := range DialectNames() {
		add(d)
	}
	for _, d := range sql.Drivers() {
		add(d)
	}
	sort.Strings(out)
	return out
}

// defaultDialect wraps any raw database/sql driver name with ANSI SQL defaults.
type defaultDialect struct {
	name string
}

func (d defaultDialect) Name() string      { return d.name }
func (d defaultDialect) SQLDriver() string { return d.name }

func (d defaultDialect) BuildDSN(cfg map[string]any) (string, error) {
	for _, key := range []string{"dsn", "url", "database"} {
		if v, ok := cfg[key]; ok && v != nil {
			s := fmt.Sprint(v)
			if s != "" {
				return s, nil
			}
		}
	}
	return "", fmt.Errorf("gosql: driver %q requires a dsn, url, or database string", d.name)
}

func (d defaultDialect) EscapeString(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}

func (d defaultDialect) QuoteColumnName(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

func (d defaultDialect) ErrorCode(err error) (int, string, bool) {
	return 0, "", false
}

// resolveDialect returns the registered Dialect for name, or a defaultDialect
// wrapping name.
func resolveDialect(name string) Dialect {
	if d, ok := LookupDialect(name); ok {
		return d
	}
	return defaultDialect{name: name}
}
