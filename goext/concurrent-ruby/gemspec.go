//go:build !oruby_pure

package concurrentruby

import "github.com/oruby/oruby"

func init() {
	oruby.RegisterGemSpec(oruby.GemSpec{
		Name:    "concurrent-ruby",
		Version: "1.3.5",
		Feature: "concurrent-ruby",
		Summary: "ORuby Go-backed concurrent-ruby primitives",
		Files:   []string{"lib/concurrent-ruby.rb", "lib/concurrent.rb"},
	})
}
