//go:build !cgo || oruby_pure

package full

import (
	"errors"

	rx "github.com/oruby/oruby/gem/regexp"
)

func compileNative(source string, options int) (rx.Engine, error) {
	if p, nm, err := rx.TranslateFullBounded(source, options, 4); err == nil {
		return compilePattern(source, options, p, nm)
	}
	return nil, errors.New("native regexp engine requires cgo")
}
