// Package db provides a typed pgxpool Postgres data layer for compiled Ibis
// routes, bypassing ActiveRecord::Relation, Arel, and ActiveRecord::Result.
package db

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Pool wraps a pgxpool.Pool shared across all goroutines in the process.
type Pool struct {
	pool *pgxpool.Pool
}

// Open creates a new Pool from a PostgreSQL DSN or URI.
func Open(ctx context.Context, connString string) (*Pool, error) {
	cfg, err := pgxpool.ParseConfig(connString)
	if err != nil {
		return nil, fmt.Errorf("ibis/db: parse config: %w", err)
	}
	p, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("ibis/db: connect: %w", err)
	}
	return &Pool{pool: p}, nil
}

// OpenFromEnv opens a Pool using DATABASE_URL or standard PG*/DB_HOST env vars
// (supporting both TCP hosts and Unix socket directories like /tmp/.../pgsock).
func OpenFromEnv(ctx context.Context, defaultDB string) (*Pool, error) {
	dsn := DSNFromEnv(defaultDB)
	return Open(ctx, dsn)
}

// DSNFromEnv builds a PostgreSQL connection string from environment variables.
func DSNFromEnv(defaultDB string) string {
	if u := strings.TrimSpace(os.Getenv("DATABASE_URL")); u != "" {
		return u
	}
	host := firstEnv("DB_HOST", "PGHOST", "localhost")
	port := firstEnv("PGPORT", "DB_PORT", "5432")
	user := firstEnv("PGUSER", "DB_USER", os.Getenv("USER"))
	pass := firstEnv("PGPASSWORD", "DB_PASSWORD", "")
	dbName := firstEnv("PGDATABASE", "DB_NAME", defaultDB)

	u := &url.URL{
		Scheme: "postgres",
		Path:   "/" + dbName,
	}
	if user != "" {
		if pass != "" {
			u.User = url.UserPassword(user, pass)
		} else {
			u.User = url.User(user)
		}
	}
	q := url.Values{}
	if strings.HasPrefix(host, "/") {
		q.Set("host", host)
	} else {
		u.Host = host + ":" + port
	}
	if port != "" && strings.HasPrefix(host, "/") {
		q.Set("port", port)
	}
	q.Set("sslmode", firstEnv("PGSSLMODE", "", "disable"))
	u.RawQuery = q.Encode()
	return u.String()
}

func firstEnv(k1, k2, def string) string {
	if k1 != "" {
		if v := os.Getenv(k1); v != "" {
			return v
		}
	}
	if k2 != "" {
		if v := os.Getenv(k2); v != "" {
			return v
		}
	}
	return def
}

// Ping verifies database connectivity.
func (p *Pool) Ping(ctx context.Context) error {
	if p == nil || p.pool == nil {
		return fmt.Errorf("ibis/db: pool is nil")
	}
	return p.pool.Ping(ctx)
}

// Close closes the underlying connection pool.
func (p *Pool) Close() {
	if p != nil && p.pool != nil {
		p.pool.Close()
	}
}

// QueryRow executes a query expected to return at most one row.
func (p *Pool) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return p.pool.QueryRow(ctx, sql, args...)
}

// Query executes a query that returns rows.
func (p *Pool) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return p.pool.Query(ctx, sql, args...)
}

// Exec executes an INSERT/UPDATE/DELETE statement and returns rows affected.
func (p *Pool) Exec(ctx context.Context, sql string, args ...any) (int64, error) {
	tag, err := p.pool.Exec(ctx, sql, args...)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Batch holds independent PostgreSQL statements in their result order.
type Batch = pgx.Batch

// SendBatch sends the queued statements on a single pooled connection. The
// caller consumes or closes every result and checks the final Close error.
func (p *Pool) SendBatch(ctx context.Context, batch *Batch) pgx.BatchResults {
	return p.pool.SendBatch(ctx, batch)
}

// Raw returns the underlying *pgxpool.Pool.
func (p *Pool) Raw() *pgxpool.Pool {
	if p == nil {
		return nil
	}
	return p.pool
}

// OpenPostgresReadOnly opens the live Rails primary database for compiled
// read queries. pgx automatically caches prepared statements per connection.
func OpenPostgresReadOnly(ctx context.Context, databaseURL string) (*Pool, error) {
	u, err := url.Parse(databaseURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return nil, fmt.Errorf("ibis/db: unsupported PostgreSQL database URL")
	}
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, err
	}
	result := &Pool{pool: pool}
	if err := result.Ping(ctx); err != nil {
		result.Close()
		return nil, err
	}
	return result, nil
}
