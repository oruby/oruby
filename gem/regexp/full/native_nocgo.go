//go:build !cgo || oruby_pure

package full

import (
	"sync"
	"time"

	rx "github.com/oruby/oruby/gem/regexp"
	"github.com/oruby/oruby/gem/regexp/mrbre"
)

func init() {
	rx.RegisterPrimary(compileGo)
	rx.RegisterEncodedPrimary(compileGoEncoded)
}

type goEngine struct {
	*mrbre.Pattern
	origin   int
	variants *encodedPatterns
	fixed    string
}

type encodedPatterns struct {
	source                              string
	options                             int
	windows31J, shiftJIS, eucJP, binary encodedPattern
}

type encodedPattern struct {
	once sync.Once
	p    *mrbre.Pattern
	err  error
}

func (v *encodedPattern) compile(source string, options int, encoding mrbre.CharacterEncoding) (*mrbre.Pattern, error) {
	v.once.Do(func() {
		v.p, v.err = mrbre.CompileRuby(source, options, encoding)
	})
	return v.p, v.err
}

func (e *goEngine) encodedPattern(encoding string) (*mrbre.Pattern, error) {
	if e.fixed != "" {
		return e.Pattern, nil
	}
	v := e.variants
	switch encoding {
	case "Windows-31J":
		return v.windows31J.compile(v.source, v.options, mrbre.CharacterWindows31J)
	case "Shift_JIS":
		return v.shiftJIS.compile(v.source, v.options, mrbre.CharacterShiftJIS)
	case "EUC-JP":
		return v.eucJP.compile(v.source, v.options, mrbre.CharacterEUCJP)
	case "ASCII-8BIT":
		return v.binary.compile(v.source, v.options, mrbre.CharacterBinary)
	default:
		return e.Pattern, nil
	}
}

func compileGo(source string, options int) (rx.Engine, error) {
	return compileGoEncoded(source, options, "")
}

func (e *goEngine) SupportsRawEncoding(enc string) bool {
	switch enc {
	case "ASCII-8BIT", "EUC-JP", "Shift_JIS", "Windows-31J":
		return true
	}
	return false
}

func compileGoEncoded(source string, options int, enc string) (rx.Engine, error) {
	encoding := mrbre.CharacterUTF8
	switch enc {
	case "Windows-31J":
		encoding = mrbre.CharacterWindows31J
	case "Shift_JIS":
		encoding = mrbre.CharacterShiftJIS
	case "EUC-JP":
		encoding = mrbre.CharacterEUCJP
	case "ASCII-8BIT":
		encoding = mrbre.CharacterBinary
	}
	p, err := mrbre.CompileRuby(source, options, encoding)
	if err != nil {
		return nil, rx.NewRegexpError(err.Error())
	}
	variants := &encodedPatterns{source: source, options: options}
	return &goEngine{Pattern: p, variants: variants, origin: -1, fixed: enc}, nil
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

func (e *goEngine) WithSearchOrigin(_ string, pos int) (rx.Engine, error) {
	return &goEngine{Pattern: e.Pattern, variants: e.variants, origin: pos, fixed: e.fixed}, nil
}

func (e *goEngine) FindAt(s string, pos int) ([]int, error) {
	return e.FindAtDeadline(s, pos, time.Time{})
}

func (e *goEngine) FindAtDeadline(s string, pos int, deadline time.Time) ([]int, error) {
	origin := e.origin
	if origin < 0 {
		origin = pos
	}
	offsets, err := e.Pattern.FindAtOrigin(s, pos, origin, deadline)
	return offsets, regexpMatchError(err)
}

func (e *goEngine) MatchAtDeadline(s string, pos int, deadline time.Time) (bool, error) {
	if e.origin >= 0 {
		offsets, err := e.FindAtDeadline(s, pos, deadline)
		return offsets != nil, err
	}
	ok, err := e.Pattern.MatchAtDeadline(s, pos, deadline)
	return ok, regexpMatchError(err)
}

func (e *goEngine) FindAtEncodedDeadline(s, encoding string, pos int, deadline time.Time) ([]int, error) {
	p, err := e.encodedPattern(encoding)
	if err != nil {
		return nil, rx.NewRegexpError(err.Error())
	}
	origin := pos
	if e.origin >= 0 {
		origin = e.origin
	}
	match, err := p.FindAtOrigin(s, pos, origin, deadline)
	return match, regexpMatchError(err)
}

func (e *goEngine) MatchAtEncodedDeadline(s, encoding string, pos int, deadline time.Time) (bool, error) {
	if e.origin >= 0 {
		match, err := e.FindAtEncodedDeadline(s, encoding, pos, deadline)
		return match != nil, err
	}
	p, err := e.encodedPattern(encoding)
	if err != nil {
		return false, rx.NewRegexpError(err.Error())
	}
	ok, err := p.MatchAtDeadline(s, pos, deadline)
	return ok, regexpMatchError(err)
}

// FindAtTimeout and MatchAtTimeout are the searches above given Regexp.timeout
// as a budget, so no clock is read before a search (rx.TimeoutEngine).
func (e *goEngine) FindAtTimeout(s, encoding string, pos int, timeout time.Duration) ([]int, error) {
	p := e.Pattern
	if encoding != "" {
		var err error
		if p, err = e.encodedPattern(encoding); err != nil {
			return nil, rx.NewRegexpError(err.Error())
		}
	}
	origin := pos
	if e.origin >= 0 {
		origin = e.origin
	}
	match, err := p.FindAtOriginTimeout(s, pos, origin, timeout)
	return match, regexpMatchError(err)
}

// FindHere is rx.HereEngine.
func (e *goEngine) FindHere(s, encoding string, pos int, timeout time.Duration) ([]int, error) {
	p := e.Pattern
	if encoding != "" {
		var err error
		if p, err = e.encodedPattern(encoding); err != nil {
			return nil, rx.NewRegexpError(err.Error())
		}
	}
	match, err := p.FindHereTimeout(s, pos, timeout)
	return match, regexpMatchError(err)
}

func (e *goEngine) MatchAtTimeout(s, encoding string, pos int, timeout time.Duration) (bool, error) {
	if e.origin >= 0 {
		match, err := e.FindAtTimeout(s, encoding, pos, timeout)
		return match != nil, err
	}
	p := e.Pattern
	if encoding != "" {
		var err error
		if p, err = e.encodedPattern(encoding); err != nil {
			return false, rx.NewRegexpError(err.Error())
		}
	}
	ok, err := p.MatchAtTimeout(s, pos, timeout)
	return ok, regexpMatchError(err)
}

func regexpMatchError(err error) error {
	if err == mrbre.ErrMatchTimeout {
		return rx.ErrMatchTimeout
	}
	return err
}

var (
	_ rx.Engine        = (*goEngine)(nil)
	_ rx.TimedEngine   = (*goEngine)(nil)
	_ rx.TimeoutEngine = (*goEngine)(nil)
	_ rx.HereEngine    = (*goEngine)(nil)
)
