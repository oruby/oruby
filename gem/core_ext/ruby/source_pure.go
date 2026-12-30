//go:build oruby_pure

// Package ruby has the core_ext sources pure uses too; the rest of gem/core_ext
// is for the cgo runtime.
package ruby

import _ "embed"

//go:embed 12_argf.rb
var ARGF []byte

//go:embed 32_io_buffer.rb
var IOBuffer []byte

//go:embed 50_ruby41.rb
var Ruby41 []byte
