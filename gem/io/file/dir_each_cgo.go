//go:build !oruby_pure

package file

import (
	_ "embed"

	"github.com/oruby/oruby"
)

// Dir's iterators in Ruby: an Enumerator's next cannot switch fibers inside a
// Go function that yields. Pure's can.
//
//go:embed dir_each.rb
var dirEachRb string

func initDirEach(mrb *oruby.MrbState) error { return evalFileHelper(mrb, "dir_each", dirEachRb) }
