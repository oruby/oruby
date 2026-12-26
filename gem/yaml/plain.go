package yaml

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/oruby/oruby/rt"
)

// What a plain scalar is, as YAML 1.1 and Ruby have it: yes and off are
// booleans, 0o10 and 1.5e2 are Strings, 1:30 is a number in base 60.
// Port of: Psych's lib/psych/scalar_scanner.rb (psych 5.5).

type plainType uint8

const (
	plainString plainType = iota
	plainNil
	plainTrue
	plainFalse
	plainTime
	plainDate
	plainInf
	plainNegInf
	plainNaN
	plainSymbol
	plainInt60
	plainFloat60
	plainFloat
	plainInt
)

var (
	plainTimeRe    = regexp.MustCompile(`^-?\d{4}-\d{1,2}-\d{1,2}(?:[Tt]|\s+)\d{1,2}:\d\d:\d\d(?:\.\d*)?(?:\s*(?:Z|[-+]\d{1,2}:?(?:\d\d)?))?$`)
	plainDateRe    = regexp.MustCompile(`^\d{4}-(?:1[012]|0\d|\d)-(?:[12]\d|3[01]|0\d|\d)$`)
	plainInt60Re   = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(:[0-5]?[0-9]){1,2}$`)
	plainFloat60Re = regexp.MustCompile(`^[-+]?[0-9][0-9_]*(:[0-5]?[0-9]){1,2}\.[0-9_]*$`)
	plainFloatRe   = regexp.MustCompile(`^[-+]?([0-9][0-9_,]*)?\.[0-9]*([eE][-+][0-9]+)?$`)
	plainIntRe     = regexp.MustCompile(`^[-+]?(?:0b[_,]*[01][01_,]*|0[_,]*[0-7][0-7_,]*|0|[1-9](?:[0-9]|,[0-9]|_[0-9])*|0x[_,]*[0-9a-fA-F][0-9a-fA-F_,]*)$`)
	plainStrictRe  = regexp.MustCompile(`^[-+]?(?:0b_*[01][01_]*|0_*[0-7][0-7_]*|0|[1-9][0-9_]*|0x_*[0-9a-fA-F][0-9a-fA-F_]*)$`)
)

// plainWord: a character that words and other text start with
func plainWord(r rune) bool {
	return unicode.IsLetter(r) || strings.ContainsRune("_ \t\n\v\f\r!@#$%^&*(){}<>|/\\~;=", r)
}

// plainKind is what s is. strict: an Integer has no ",".
func plainKind(s string, strict bool) plainType {
	if s == "" {
		return plainNil
	}
	first, n := utf8.DecodeRuneInString(s)
	number := first >= '0' && first <= '9' || first == '.' || first == ':' || first == '-'
	second, _ := utf8.DecodeRuneInString(s[n:])
	if plainWord(first) || !number && len(s) > n && plainWord(second) || strings.IndexByte(s, '\n') >= 0 {
		if len(s) > 5 {
			return plainString
		}
		switch strings.ToLower(s) {
		case "~", "null":
			return plainNil
		case "yes", "true", "on":
			return plainTrue
		case "no", "false", "off":
			return plainFalse
		}
		return plainString
	}
	if !number && first != '+' {
		return plainString
	}
	if first == ':' {
		if len(s) > 1 {
			return plainSymbol
		}
		return plainString
	}
	switch strings.ToLower(s) {
	case ".inf", "+.inf":
		return plainInf
	case "-.inf":
		return plainNegInf
	case ".nan":
		return plainNaN
	case ".", "+.", "-.":
		return plainString
	}
	ints := plainIntRe
	if strict {
		ints = plainStrictRe
	}
	switch {
	case plainTimeRe.MatchString(s):
		return plainTime
	case plainDateRe.MatchString(s):
		return plainDate
	case plainInt60Re.MatchString(s):
		return plainInt60
	case plainFloat60Re.MatchString(s):
		return plainFloat60
	case plainFloatRe.MatchString(s):
		return plainFloat
	case ints.MatchString(s):
		return plainInt
	}
	return plainString
}

var plainSeparators = strings.NewReplacer(",", "", "_", "")

// plain is the value of the plain scalar s.
func (d *rdec) plain(s string) (rt.Value, error) {
	mrb := d.mrb
	kind := plainKind(s, d.o.strictInteger)
	switch kind {
	case plainNil:
		return rt.Nil, nil
	case plainTrue, plainFalse:
		return mrb.BoolValue(kind == plainTrue), nil
	case plainTime, plainDate:
		cls := "Time"
		if kind == plainDate {
			cls = "Date"
		}
		if err := d.allow(cls); err != nil {
			return rt.Nil, err
		}
		v, err := d.call(mrb.ModuleGet("Psych").Value(), "__oruby_timestamp", s)
		if err != nil { // no such day or hour
			rt.ClearExc(mrb)
			return d.str(s), nil
		}
		return v, nil
	case plainInf:
		return mrb.FloatValue(math.Inf(1)).Value(), nil
	case plainNegInf:
		return mrb.FloatValue(math.Inf(-1)).Value(), nil
	case plainNaN:
		return mrb.FloatValue(math.NaN()).Value(), nil
	case plainSymbol:
		if d.o.noSymbols {
			break
		}
		name := s[1:]
		if q := name[0]; q == '"' || q == '\'' {
			if i := strings.LastIndexByte(name, q); i > 0 {
				name = strings.TrimPrefix(name[1:i], ":")
			}
		}
		return d.symbol(name)
	case plainInt60:
		sum, weight := int64(0), int64(3600)
		for _, p := range strings.Split(plainSeparators.Replace(s), ":") {
			n, err := strconv.ParseInt(p, 10, 32)
			if err != nil {
				return d.str(s), nil
			}
			sum += n * weight
			weight /= 60
		}
		return mrb.Int64Value(sum).Value(), nil
	case plainFloat60:
		sum, weight := 0.0, 3600.0
		for _, p := range strings.Split(plainSeparators.Replace(s), ":") {
			f, _ := strconv.ParseFloat(p, 64)
			sum += f * weight
			weight /= 60
		}
		return mrb.FloatValue(sum).Value(), nil
	case plainFloat:
		f, _ := strconv.ParseFloat(plainSeparators.Replace(s), 64)
		return mrb.FloatValue(f).Value(), nil
	case plainInt:
		z, ok := new(big.Int).SetString(plainSeparators.Replace(s), 0)
		if !ok {
			break
		}
		if z.IsInt64() {
			return mrb.Int64Value(z.Int64()).Value(), nil
		}
		return mrb.BigIntValue(z).Value(), nil
	}
	return d.str(s), nil
}
