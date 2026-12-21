package db

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// OpenSQLiteReadOnly uses the SQLite driver selected by the application build.
// Accept a Rails SQLite URL with an absolute file path; unsupported connection
// configurations stay in the Rails runtime.
func OpenSQLiteReadOnly(databaseURL string) (*sql.DB, error) {
	path, ok := strings.CutPrefix(databaseURL, "sqlite3:")
	if !ok || !filepath.IsAbs(path) || strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("ibis/db: unsupported SQLite database URL")
	}
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(5000)"}).String()
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	connections := max(2, runtime.GOMAXPROCS(0))
	db.SetMaxOpenConns(connections)
	db.SetMaxIdleConns(connections)
	return db, nil
}

// OpenSQLiteReadWrite opens a Rails SQLite database for native happy-path
// mutations with a single writer connection and busy_timeout.
func OpenSQLiteReadWrite(databaseURL string) (*sql.DB, error) {
	path, ok := strings.CutPrefix(databaseURL, "sqlite3:")
	if !ok || !filepath.IsAbs(path) || strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("ibis/db: unsupported SQLite database URL")
	}
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=rwc&_pragma=busy_timeout(5000)"}).String()
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	return db, nil
}
