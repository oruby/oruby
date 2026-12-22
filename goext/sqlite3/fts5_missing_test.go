//go:build oruby_pure && cgo && !sqlite_fts5

package sqlite3_test

// fts5Missing says why FTS5 is absent: the cgo driver (mattn) builds it only
// with -tags sqlite_fts5, which orubyc's pure builds pass.
const fts5Missing = "the cgo SQLite driver has FTS5 only with -tags sqlite_fts5"
