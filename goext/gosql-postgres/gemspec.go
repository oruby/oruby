package gosqlpostgres

import "github.com/oruby/oruby"

func init() {
	oruby.RegisterGemSpec(oruby.GemSpec{
		Name:    "gosql-postgres",
		Version: Version,
		Feature: "gosql/postgres",
		Summary: "PostgreSQL database/sql driver and dialect for gosql",
		Files:   []string{"lib/gosql/postgres.rb"},
	})
}
