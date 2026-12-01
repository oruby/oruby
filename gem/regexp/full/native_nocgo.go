//go:build !cgo || oruby_pure

package full

import (
	"errors"

	rx "github.com/oruby/oruby/gem/regexp"
)

func compileNative(source string, options int) (rx.Engine, error) {
	return nil, errors.New("native regexp engine requires cgo")
}
