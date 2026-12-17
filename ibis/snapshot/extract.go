package snapshot

import _ "embed"

// ExtractScript contains the Ruby script that extracts a Snapshot JSON IR
// from a booted Rails application (via `rails runner` or `oruby`).
//
//go:embed extract_rails.rb
var ExtractScript string
