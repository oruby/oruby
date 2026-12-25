package gosql

import "github.com/oruby/oruby"

func init() {
	oruby.RegisterGemSpec(oruby.GemSpec{
		Name:    "gosql",
		Version: Version,
		Feature: "gosql",
		Summary: "ORuby database/sql bridge and ActiveRecord adapter",
		Files:   []string{"lib/gosql.rb"},
	})
}
