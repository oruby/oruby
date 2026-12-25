//go:build oruby_pure

// Package ruby has the core_ext sources pure uses too; the rest of gem/core_ext
// is for the cgo runtime.
package ruby

import _ "embed"

//go:embed 12_argf.rb
var ARGF []byte
