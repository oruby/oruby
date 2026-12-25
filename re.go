//go:build !oruby_pure

package oruby

import "C"

// RegexpClass class of regexp
const RegexpClass = "Regexp"

// Actual Regexp implementation is in regex gem
