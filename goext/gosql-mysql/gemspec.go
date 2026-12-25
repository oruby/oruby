package gosqlmysql

import "github.com/oruby/oruby"

func init() {
	oruby.RegisterGemSpec(oruby.GemSpec{
		Name:    "gosql-mysql",
		Version: Version,
		Feature: "gosql/mysql",
		Summary: "MySQL database/sql driver and dialect for gosql",
		Files:   []string{"lib/gosql/mysql.rb"},
	})
}
