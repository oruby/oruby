//go:build !cgo || oruby_pure

package full

import rx "github.com/oruby/oruby/gem/regexp"

func init() {
	rx.RegisterPrimary(compileGo)
	rx.RegisterEncodedPrimary(compileGoEncoded)
}

// compileNative also serves the fallback translator for expressions that
// have historically been accepted by bounded call expansion on pure.
func compileNative(source string, options int) (rx.Engine, error) {
	e, err := compileGo(source, options)
	if err == nil {
		return e, nil
	}
	if p, nm, translateErr := rx.TranslateFullBounded(source, options, 4); translateErr == nil {
		return compilePattern(source, options, p, nm)
	}
	return nil, err
}
