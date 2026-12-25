package gosqlsqlite

import "github.com/oruby/oruby"

func init() {
	oruby.RegisterGemSpec(oruby.GemSpec{
		Name:    "gosql-sqlite",
		Version: Version,
		Feature: "gosql/sqlite",
		Summary: "SQLite database/sql driver and dialect for gosql",
		Files:   []string{"lib/gosql/sqlite.rb"},
	})
}
