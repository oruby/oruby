// Ruby sprintf / format / printf / String#% formatter.
// Port of: sprintf.c of MRI 4.1 (no Go fmt.Sprintf delegation).

package pure

import (
	"bytes"
	"math"
	"math/big"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	fmtFlagSharp = 1 << iota
	fmtFlagSpace
	fmtFlagPlus
	fmtFlagMinus
	fmtFlagZero
	fmtFlagWidth
	fmtFlagPrec
)

// formatValues formats fmtStr with args and applies encoding propagation,
// returning a Ruby String Value. Used by Kernel#format, Kernel#sprintf,
// and String#%.
func (mrb *MrbState) formatValues(fmtStr Value, args []Value) (Value, error) {
	if err := mrb.asciiCompat(fmtStr); err != nil {
		return nilValue, err
	}
	text, err := formatString(mrb, fmtStr.String(), args)
	if err != nil {
		return nilValue, err
	}
	enc, err := mrb.formatEncVal(fmtStr, args)
	if err != nil {
		return nilValue, err
	}
	v := mrb.StrNew(text)
	v.str().flags |= enc
	return v, nil
}

// formatEncVal is the encoding of what format makes of fmtStr and args.
func (mrb *MrbState) formatEncVal(fmtStr Value, args []Value) (uint32, error) {
	fs := mrb.str(fmtStr)
	encFlags := fs.flags & strEncodingMask
	encSample := mrb.strBytes(fs)
	take := func(v Value) error {
		if v.Type() != MrbTTString {
			return nil
		}
		vs := mrb.str(v)
		vb := mrb.strBytes(vs)
		if encFlags == 0 && vs.flags&strEncodingMask == 0 && bytesASCII(encSample) {
			if !bytesASCII(vb) {
				encSample = vb
			}
			return nil
		}
		return mrb.strJoinTakeBytes(&encFlags, &encSample, vs.flags, vb)
	}
	inspects := bytes.Contains(encSample, []byte("p"))
	for _, a := range args {
		var err error
		if a.Type() == MrbTTHash {
			for _, e := range mrb.hashEntries(a.hash()) {
				if err = take(e.v); err != nil {
					break
				}
			}
		} else {
			err = take(a)
		}
		if err != nil && !inspects {
			return 0, err
		}
	}
	return encFlags, nil
}

func formatString(mrb *MrbState, format string, args []Value) (string, error) {
	var out []byte
	if n := len(format); n > 0 {
		out = make([]byte, 0, n+16)
	}

	nextArg := 0 // 0-based index for unnumbered args
	posArg := 0  // 0 = none, >0 = numbered used, <0 = unnumbered used
	usedNamed := false
	hashVal := undefValue // lazily resolved hash for named args

	getHash := func() (Value, error) {
		if !hashVal.IsUndef() {
			return hashVal, nil
		}
		if len(args) != 1 {
			return nilValue, mrb.errorf(mrb.argumentError, "one hash required")
		}
		h := args[0]
		if h.Type() != MrbTTHash {
			h = mrb.tryConvert(h, MrbTTHash, "Hash", "to_hash")
			if mrb.exc != nil {
				return nilValue, mrb.takeError()
			}
			if h.IsNil() {
				return nilValue, mrb.errorf(mrb.argumentError, "one hash required")
			}
		}
		hashVal = h
		return h, nil
	}

	lookupNamed := func(name string, brace bool) (Value, error) {
		h, err := getHash()
		if err != nil {
			return nilValue, err
		}
		key := SymbolValue(mrb.Intern(name))
		has, err := mrb.Funcall(h, "key?", key)
		if err != nil {
			return nilValue, err
		}
		if !has.Truthy() {
			def, err := mrb.Funcall(h, "default", key)
			if err != nil {
				return nilValue, err
			}
			if def.IsNil() {
				openCh, closeCh := "<", ">"
				if brace {
					openCh, closeCh = "{", "}"
				}
				exc := mrb.newExc(mrb.keyError, "key"+openCh+name+closeCh+" not found")
				_ = mrb.SetIV(exc, "@receiver", h)
				_ = mrb.SetIV(exc, "@key", key)
				return nilValue, mrb.rubyError(exc.basic())
			}
			return def, nil
		}
		return mrb.Funcall(h, "[]", key)
	}

	getArgAt := func(idx1 int) (Value, error) {
		if idx1 <= 0 {
			return nilValue, mrb.errorf(mrb.argumentError, "invalid positional reference %d", idx1)
		}
		if idx1 > len(args) {
			return nilValue, mrb.errorf(mrb.argumentError, "too few arguments")
		}
		return args[idx1-1], nil
	}

	getNextUnnumbered := func() (Value, error) {
		if posArg > 0 {
			return nilValue, mrb.errorf(mrb.argumentError, "unnumbered(%d) mixed with numbered", nextArg+1)
		}
		posArg = -1
		if nextArg >= len(args) {
			return nilValue, mrb.errorf(mrb.argumentError, "too few arguments")
		}
		v := args[nextArg]
		nextArg++
		return v, nil
	}

	getPosArg := func(pos int) (Value, error) {
		if pos > 0 {
			if posArg < 0 {
				return nilValue, mrb.errorf(mrb.argumentError, "numbered(%d) after unnumbered(%d)", pos, nextArg)
			}
			posArg = pos
			return getArgAt(pos)
		}
		return getNextUnnumbered()
	}

	var numScratch [64]byte

	n := len(format)
	i := 0
	for i < n {
		// Copy literal bytes up to the next '%'
		pct := strings.IndexByte(format[i:], '%')
		if pct < 0 {
			out = append(out, format[i:]...)
			break
		}
		out = append(out, format[i:i+pct]...)
		i += pct + 1
		if i >= n {
			return "", mrb.errorf(mrb.argumentError, "%s", "incomplete format specifier; use %% (double %) instead")
		}
		if format[i] == '%' {
			out = append(out, '%')
			i++
			continue
		}

		flags := 0
		width := 0
		prec := 0
		pos := 0
		hasNamedVal := false
		braceDone := false
		var namedVal, posVal Value
		prevName := ""

		// Parse flags, width, precision, positional ($), named ({...} / <...>)
	parseLoop:
		for i < n {
			c := format[i]
			switch c {
			case ' ', '#', '+', '-', '0':
				if flags&fmtFlagWidth != 0 {
					return "", mrb.errorf(mrb.argumentError, "flag after width")
				}
				if flags&fmtFlagPrec != 0 {
					return "", mrb.errorf(mrb.argumentError, "flag after precision")
				}
				switch c {
				case ' ':
					flags |= fmtFlagSpace
				case '#':
					flags |= fmtFlagSharp
				case '+':
					flags |= fmtFlagPlus
				case '-':
					flags |= fmtFlagMinus
				default:
					flags |= fmtFlagZero
				}
				i++
			case '1', '2', '3', '4', '5', '6', '7', '8', '9':
				num, end, overflow := parseFmtUint(format, i)
				if overflow {
					return "", mrb.errorf(mrb.argumentError, "width too big")
				}
				if end >= n {
					return "", mrb.errorf(mrb.argumentError, "%s", "malformed format string - %*[0-9]")
				}
				if end < n && format[end] == '$' {
					if pos != 0 || hasNamedVal {
						return "", mrb.errorf(mrb.argumentError, "value given twice - %d$", num)
					}
					if usedNamed {
						return "", mrb.errorf(mrb.argumentError, "numbered(%d) after named", num)
					}
					pos = num
					var err error
					if posVal, err = getPosArg(num); err != nil {
						return "", err
					}
					i = end + 1
				} else {
					if flags&fmtFlagWidth != 0 {
						return "", mrb.errorf(mrb.argumentError, "width given twice")
					}
					if flags&fmtFlagPrec != 0 {
						return "", mrb.errorf(mrb.argumentError, "width after precision")
					}
					flags |= fmtFlagWidth
					width = num
					i = end
				}
			case '<', '{':
				closing := byte('>')
				isBrace := c == '{'
				if isBrace {
					closing = '}'
				}
				rel := strings.IndexByte(format[i+1:], closing)
				if rel < 0 {
					return "", mrb.errorf(mrb.argumentError, "malformed name - unmatched parenthesis")
				}
				name := format[i+1 : i+1+rel]
				whole := format[i : i+2+rel]
				i += rel + 2
				switch {
				case hasNamedVal:
					return "", mrb.errorf(mrb.argumentError, "named%s after <%s>", whole, prevName)
				case posArg > 0:
					return "", mrb.errorf(mrb.argumentError, "named%s after numbered", whole)
				case posArg < 0:
					return "", mrb.errorf(mrb.argumentError, "named%s after unnumbered(%d)", whole, nextArg)
				}
				usedNamed = true
				prevName = name
				v, err := lookupNamed(name, isBrace)
				if err != nil {
					return "", err
				}
				if isBrace {
					// %{name} formats directly as %s with accumulated flags/width/prec
					s, err := mrb.ToS(v)
					if err != nil {
						return "", err
					}
					out = appendFmtString(out, s, flags, width, prec)
					braceDone = true
					break parseLoop
				}
				hasNamedVal = true
				namedVal = v
			case '*':
				if flags&fmtFlagWidth != 0 {
					return "", mrb.errorf(mrb.argumentError, "width given twice")
				}
				flags |= fmtFlagWidth
				i++
				var wv Value
				var err error
				if i < n && format[i] >= '1' && format[i] <= '9' {
					num, end, overflow := parseFmtUint(format, i)
					if end < n && format[end] == '$' {
						if overflow {
							return "", mrb.errorf(mrb.argumentError, "invalid positional reference")
						}
						wv, err = getPosArg(num)
						i = end + 1
					} else {
						wv, err = getNextUnnumbered()
					}
				} else {
					wv, err = getNextUnnumbered()
				}
				if err != nil {
					return "", err
				}
				wi, err := fmtToIntArg(mrb, wv)
				if err != nil {
					return "", err
				}
				if wi < 0 {
					flags |= fmtFlagMinus
					wi = -wi
				}
				width = wi
			case '.':
				if flags&fmtFlagPrec != 0 {
					return "", mrb.errorf(mrb.argumentError, "precision given twice")
				}
				flags |= fmtFlagPrec
				i++
				if i < n && format[i] == '*' {
					i++
					var pv Value
					var err error
					if i < n && format[i] >= '1' && format[i] <= '9' {
						num, end, overflow := parseFmtUint(format, i)
						if end < n && format[end] == '$' {
							if overflow {
								return "", mrb.errorf(mrb.argumentError, "invalid positional reference")
							}
							pv, err = getPosArg(num)
							i = end + 1
						} else {
							pv, err = getNextUnnumbered()
						}
					} else {
						pv, err = getNextUnnumbered()
					}
					if err != nil {
						return "", err
					}
					pi, err := fmtToIntArg(mrb, pv)
					if err != nil {
						return "", err
					}
					if pi < 0 {
						flags &^= fmtFlagPrec
						prec = 0
					} else {
						prec = pi
					}
				} else if i < n && format[i] >= '0' && format[i] <= '9' {
					num, end, overflow := parseFmtUint(format, i)
					if overflow {
						return "", mrb.errorf(mrb.argumentError, "precision too big")
					}
					prec = num
					i = end
				} else {
					prec = 0
				}
				if i >= n && format[n-1] != '*' && format[n-1] != '$' {
					return "", mrb.errorf(mrb.argumentError, "%s", "malformed format string - %*[0-9]")
				}
			default:
				break parseLoop
			}
		}

		if braceDone {
			continue
		}

		if i >= n {
			return "", mrb.errorf(mrb.argumentError, "malformed format string")
		}

		verb := format[i]
		i++

		if verb == '%' {
			if flags != 0 {
				return "", mrb.errorf(mrb.argumentError, "%s", "invalid format character - %")
			}
			out = append(out, '%')
			continue
		}

		// Validate verb before consuming argument
		switch verb {
		case 's', 'p', 'c', 'd', 'i', 'u', 'b', 'B', 'o', 'x', 'X', 'f', 'e', 'E', 'g', 'G', 'a', 'A':
		default:
			if verb < ' ' || verb > '~' {
				return "", mrb.errorf(mrb.argumentError, "malformed format string")
			}
			return "", mrb.errorf(mrb.argumentError, "malformed format string - %%%c", verb)
		}

		var val Value
		var err error
		if hasNamedVal {
			val = namedVal
		} else if pos != 0 {
			val = posVal
		} else {
			if usedNamed {
				return "", mrb.errorf(mrb.argumentError, "unnumbered(%d) mixed with named", nextArg+1)
			}
			val, err = getNextUnnumbered()
			if err != nil {
				return "", err
			}
		}

		switch verb {
		case 's':
			var s string
			if val.Type() == MrbTTString {
				s = val.String()
			} else {
				s, err = mrb.ToS(val)
				if err != nil {
					return "", err
				}
			}
			out = appendFmtString(out, s, flags, width, prec)

		case 'p':
			s, err := mrb.Inspect(val)
			if err != nil {
				return "", err
			}
			out = appendFmtString(out, s, flags, width, prec)

		case 'c':
			var chStr string
			firstChar := func(s string) string {
				if len(s) == 0 {
					return ""
				}
				_, sz := utf8.DecodeRuneInString(s)
				return s[:sz]
			}
			if val.Type() == MrbTTString {
				chStr = firstChar(val.String())
			} else {
				sv := mrb.tryConvert(val, MrbTTString, "String", "to_str")
				if mrb.exc != nil {
					return "", mrb.takeError()
				}
				if !sv.IsNil() {
					chStr = firstChar(sv.String())
				} else {
					iv, err := mrb.convertType(val, MrbTTInteger, "Integer", "to_int")
					if err != nil {
						return "", err
					}
					cp, err := fmtToIntArg(mrb, iv)
					if err != nil {
						return "", err
					}
					if cp < 0 || cp > 0x10ffff || (cp >= 0xd800 && cp <= 0xdfff) {
						return "", mrb.errorf(mrb.argumentError, "invalid character")
					}
					var rbuf [4]byte
					rn := utf8.EncodeRune(rbuf[:], rune(cp))
					chStr = string(rbuf[:rn])
				}
			}
			// %c ignores precision
			out = appendFmtString(out, chStr, flags&^fmtFlagPrec, width, 0)

		case 'd', 'i', 'u':
			// Fast path for plain int64
			if val.IsInt() {
				out = appendFmtDecInt64(out, val.Int(), flags, width, prec, numScratch[:0])
			} else {
				iv, err := fmtToInteger(mrb, val)
				if err != nil {
					return "", err
				}
				if iv.IsInt() {
					out = appendFmtDecInt64(out, iv.Int(), flags, width, prec, numScratch[:0])
				} else {
					out = appendFmtDecBig(out, toBig(iv), flags, width, prec)
				}
			}

		case 'b', 'B', 'o', 'x', 'X':
			iv, err := fmtToInteger(mrb, val)
			if err != nil {
				return "", err
			}
			out = appendFmtBase(out, iv, verb, flags, width, prec)

		case 'f', 'e', 'E', 'g', 'G', 'a', 'A':
			if verb == 'f' {
				if t := val.Type(); t == MrbTTInteger || t == MrbTTBigInt || t == MrbTTRational {
					out = appendFmtExact(out, val, flags, width, prec)
					break
				}
			}
			fv, err := fmtToFloat(mrb, val)
			if err != nil {
				return "", err
			}
			out = appendFmtFloat(out, fv, verb, flags, width, prec)
		}
	}

	// Extra argument check when using sequential unnumbered arguments (or no directives).
	if !usedNamed && posArg <= 0 && nextArg < len(args) {
		if !(posArg == 0 && len(args) == 1 && args[0].Type() == MrbTTHash) {
			if mrb.GVGet(mrb.Intern("$VERBOSE")).Truthy() {
				msg := "warning: too many arguments for format string"
				if f := collectCallerFrames(mrb, 0, 1, true); len(f) > 0 {
					msg = f[0].file + ":" + strconv.Itoa(f[0].line) + ": " + msg
				}
				if _, err := mrb.Funcall(mrb.topSelf, "warn", mrb.StrNew(msg)); err != nil {
					return "", err
				}
			}
		}
	}

	return string(out), nil
}

func parseFmtUint(s string, i int) (val, end int, overflow bool) {
	const maxInt = 1<<30 - 1
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		d := int(s[i] - '0')
		if val > (maxInt-d)/10 {
			overflow = true
		} else {
			val = val*10 + d
		}
		i++
	}
	return val, i, overflow
}

// fmtToIntArg is NUM2INT: a width, a precision or a character, a C int.
func fmtToIntArg(mrb *MrbState, v Value) (int, error) {
	iv, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
	if err != nil {
		return 0, err
	}
	b := toBig(iv)
	if !b.IsInt64() {
		return 0, mrb.errorf(mrb.rangeError, "bignum too big to convert into 'long'")
	}
	switch n := b.Int64(); {
	case n > math.MaxInt32:
		return 0, mrb.errorf(mrb.rangeError, "integer %d too big to convert to 'int'", n)
	case n < math.MinInt32:
		return 0, mrb.errorf(mrb.rangeError, "integer %d too small to convert to 'int'", n)
	default:
		return int(n), nil
	}
}

func fmtToInteger(mrb *MrbState, v Value) (Value, error) {
	switch {
	case v.IsInt(), v.Type() == MrbTTBigInt:
		return v, nil
	case v.Type() == MrbTTFloat:
		f := v.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nilValue, mrb.errorf(mrb.floatDomainError, "%s", FloatToS(f))
		}
		if f >= -4.6e18 && f <= 4.6e18 {
			return mrb.IntValue(int64(f)), nil
		}
		b, _ := big.NewFloat(f).Int(nil)
		return mrb.bigValue(b), nil
	case v.IsNil(), v.Type() == MrbTTHash: // a Hash: not Kernel#Integer's keywords
		return nilValue, mrb.errorf(mrb.typeError, "can't convert %s into Integer", mrb.typeNameForError(v))
	}
	return mrb.Funcall(mrb.topSelf, "Integer", v)
}

func fmtToFloat(mrb *MrbState, v Value) (float64, error) {
	switch {
	case v.Type() == MrbTTFloat:
		return v.Float(), nil
	case v.IsInt():
		return float64(v.Int()), nil
	case v.Type() == MrbTTBigInt:
		f, _ := new(big.Float).SetInt(toBig(v)).Float64()
		return f, nil
	}
	if v.Type() == MrbTTHash { // not Kernel#Float's keywords
		return 0, mrb.errorf(mrb.typeError, "can't convert %s into Float", mrb.typeNameForError(v))
	}
	fv, err := mrb.Funcall(mrb.topSelf, "Float", v)
	if err != nil {
		return 0, err
	}
	return fv.Float(), nil
}

func appendPad(out []byte, ch byte, n int) []byte {
	for i := 0; i < n; i++ {
		out = append(out, ch)
	}
	return out
}

func appendFmtString(out []byte, s string, flags, width, prec int) []byte {
	if flags&fmtFlagPrec != 0 {
		// Truncate to prec characters (runes for valid UTF-8, else bytes)
		if prec == 0 {
			s = ""
		} else if utf8.ValidString(s) {
			count := 0
			for idx := range s {
				if count == prec {
					s = s[:idx]
					break
				}
				count++
			}
		} else if len(s) > prec {
			s = s[:prec]
		}
	}
	strLen := utf8.RuneCountInString(s)
	if !utf8.ValidString(s) {
		strLen = len(s)
	}
	pad := 0
	if flags&fmtFlagWidth != 0 && width > strLen {
		pad = width - strLen
	}
	if flags&fmtFlagMinus != 0 {
		out = append(out, s...)
		out = appendPad(out, ' ', pad)
	} else {
		out = appendPad(out, ' ', pad)
		out = append(out, s...)
	}
	return out
}

func appendFmtDecInt64(out []byte, n int64, flags, width, prec int, scratch []byte) []byte {
	neg := n < 0
	var mag uint64
	if neg {
		mag = uint64(-n)
	} else {
		mag = uint64(n)
	}
	var digits []byte
	if mag == 0 && flags&fmtFlagPrec != 0 && prec == 0 {
		digits = nil
	} else {
		digits = strconv.AppendUint(scratch[:0], mag, 10)
	}
	return appendFmtSignedDigits(out, neg, digits, flags, width, prec)
}

func appendFmtDecBig(out []byte, bi *big.Int, flags, width, prec int) []byte {
	neg := bi.Sign() < 0
	var digits []byte
	if bi.Sign() == 0 && flags&fmtFlagPrec != 0 && prec == 0 {
		digits = nil
	} else {
		abs := new(big.Int).Abs(bi)
		digits = []byte(abs.Text(10))
	}
	return appendFmtSignedDigits(out, neg, digits, flags, width, prec)
}

func appendFmtSignedDigits(out []byte, neg bool, digits []byte, flags, width, prec int) []byte {
	var sign byte
	if neg {
		sign = '-'
	} else if flags&fmtFlagPlus != 0 {
		sign = '+'
	} else if flags&fmtFlagSpace != 0 {
		sign = ' '
	}
	signLen := 0
	if sign != 0 {
		signLen = 1
	}

	zeros := 0
	if flags&fmtFlagPrec != 0 {
		if prec > len(digits) {
			zeros = prec - len(digits)
		}
	} else if flags&fmtFlagZero != 0 && flags&fmtFlagMinus == 0 && flags&fmtFlagWidth != 0 {
		if want := width - signLen - len(digits); want > 0 {
			zeros = want
		}
	}

	totalLen := signLen + zeros + len(digits)
	pad := 0
	if flags&fmtFlagWidth != 0 && width > totalLen {
		pad = width - totalLen
	}

	if flags&fmtFlagMinus == 0 {
		out = appendPad(out, ' ', pad)
	}
	if sign != 0 {
		out = append(out, sign)
	}
	out = appendPad(out, '0', zeros)
	out = append(out, digits...)
	if flags&fmtFlagMinus != 0 {
		out = appendPad(out, ' ', pad)
	}
	return out
}

func appendFmtBase(out []byte, iv Value, verb byte, flags, width, prec int) []byte {
	base := 16
	upper := false
	signDigit := byte('f')
	prefix := ""
	switch verb {
	case 'b':
		base, signDigit = 2, '1'
		if flags&fmtFlagSharp != 0 {
			prefix = "0b"
		}
	case 'B':
		base, signDigit = 2, '1'
		if flags&fmtFlagSharp != 0 {
			prefix = "0B"
		}
	case 'o':
		base, signDigit = 8, '7'
		if flags&fmtFlagSharp != 0 {
			prefix = "0"
		}
	case 'x':
		base, signDigit = 16, 'f'
		if flags&fmtFlagSharp != 0 {
			prefix = "0x"
		}
	case 'X':
		base, upper, signDigit = 16, true, 'F'
		if flags&fmtFlagSharp != 0 {
			prefix = "0X"
		}
	}

	bi := toBig(iv)
	isZero := bi.Sign() == 0
	neg := bi.Sign() < 0
	signedMode := flags&(fmtFlagPlus|fmtFlagSpace) != 0

	// Negative in two's-complement `..` mode (no + or space flag)
	if neg && !signedMode {
		// In MRI, %#o on negative numbers has NO leading "0" prefix ("..7", "..70").
		if verb == 'o' {
			prefix = ""
		}
		twos := twosComplementDigits(bi, base, upper, signDigit)
		// Precision / zero-padding counts ".." (2 chars) + digits (extended with signDigit).
		fill := 0
		if flags&fmtFlagPrec != 0 {
			if want := prec - 2 - len(twos); want > 0 {
				fill = want
			}
		} else if flags&fmtFlagZero != 0 && flags&fmtFlagMinus == 0 && flags&fmtFlagWidth != 0 {
			if want := width - len(prefix) - 2 - len(twos); want > 0 {
				fill = want
			}
		}
		totalLen := len(prefix) + 2 + fill + len(twos)
		pad := 0
		if flags&fmtFlagWidth != 0 && width > totalLen {
			pad = width - totalLen
		}
		if flags&fmtFlagMinus == 0 {
			out = appendPad(out, ' ', pad)
		}
		out = append(out, prefix...)
		out = append(out, '.', '.')
		out = appendPad(out, signDigit, fill)
		out = append(out, twos...)
		if flags&fmtFlagMinus != 0 {
			out = appendPad(out, ' ', pad)
		}
		return out
	}

	// Non-negative, or negative with + / space flag
	var sign byte
	if neg {
		sign = '-'
	} else if flags&fmtFlagPlus != 0 {
		sign = '+'
	} else if flags&fmtFlagSpace != 0 {
		sign = ' '
	}
	signLen := 0
	if sign != 0 {
		signLen = 1
	}

	var digits []byte
	if isZero {
		if flags&fmtFlagPrec != 0 && prec == 0 {
			if verb == 'o' && flags&fmtFlagSharp != 0 {
				digits = []byte{'0'}
			}
			prefix = ""
		} else {
			digits = []byte{'0'}
			prefix = ""
		}
	} else {
		abs := new(big.Int).Abs(bi)
		s := abs.Text(base)
		if upper {
			s = strings.ToUpper(s)
		}
		digits = []byte(s)
	}

	zeros := 0
	if flags&fmtFlagPrec != 0 {
		want := prec - len(digits)
		if verb == 'o' && prefix != "" {
			want -= len(prefix)
		}
		if want > 0 {
			zeros = want
		}
	} else if flags&fmtFlagZero != 0 && flags&fmtFlagMinus == 0 && flags&fmtFlagWidth != 0 {
		if want := width - signLen - len(prefix) - len(digits); want > 0 {
			zeros = want
		}
	}

	totalLen := signLen + len(prefix) + zeros + len(digits)
	pad := 0
	if flags&fmtFlagWidth != 0 && width > totalLen {
		pad = width - totalLen
	}
	if flags&fmtFlagMinus == 0 {
		out = appendPad(out, ' ', pad)
	}
	if sign != 0 {
		out = append(out, sign)
	}
	out = append(out, prefix...)
	out = appendPad(out, '0', zeros)
	out = append(out, digits...)
	if flags&fmtFlagMinus != 0 {
		out = appendPad(out, ' ', pad)
	}
	return out
}

// twosComplementDigits returns the minimal two's-complement representation of
// negative integer bi in base (2, 8, or 16), starting with at least one
// leading signDigit ('1', '7', 'f', or 'F'), matching MRI's sprintf.c.
func twosComplementDigits(bi *big.Int, base int, upper bool, signDigit byte) []byte {
	// -1 => single signDigit ("1", "7", "f", "F")
	if bi.Cmp(big.NewInt(-1)) == 0 {
		return []byte{signDigit}
	}
	bitsPerDigit := uint(1)
	if base == 8 {
		bitsPerDigit = 3
	} else if base == 16 {
		bitsPerDigit = 4
	}
	// Number of digits needed to represent ~bi (= -bi - 1), plus one sign digit.
	inv := new(big.Int).Not(bi) // inv = -bi - 1 >= 1
	nDigits := (uint(inv.BitLen()) + bitsPerDigit - 1) / bitsPerDigit
	totalBits := (nDigits + 1) * bitsPerDigit
	mod := new(big.Int).Lsh(big.NewInt(1), totalBits)
	val := new(big.Int).Add(mod, bi)
	s := val.Text(base)
	if upper {
		s = strings.ToUpper(s)
	}
	// Trim redundant leading signDigits, keeping at least one leading signDigit.
	i := 0
	for i+1 < len(s) && s[i] == signDigit && s[i+1] == signDigit {
		i++
	}
	return []byte(s[i:])
}

func appendFmtFloat(out []byte, f float64, verb byte, flags, width, prec int) []byte {
	neg := math.Signbit(f)
	if math.IsNaN(f) {
		neg = false
	}
	var sign byte
	if neg {
		sign = '-'
	} else if flags&fmtFlagPlus != 0 {
		sign = '+'
	} else if flags&fmtFlagSpace != 0 {
		sign = ' '
	}

	if math.IsNaN(f) || math.IsInf(f, 0) {
		word := "Inf"
		if math.IsNaN(f) {
			word = "NaN"
		}
		totalLen := len(word)
		if sign != 0 {
			totalLen++
		}
		pad := 0
		if flags&fmtFlagWidth != 0 && width > totalLen {
			pad = width - totalLen
		}
		if flags&fmtFlagMinus == 0 {
			out = appendPad(out, ' ', pad)
		}
		if sign != 0 {
			out = append(out, sign)
		}
		out = append(out, word...)
		if flags&fmtFlagMinus != 0 {
			out = appendPad(out, ' ', pad)
		}
		return out
	}

	absF := math.Abs(f)
	if flags&fmtFlagPrec == 0 {
		if verb == 'a' || verb == 'A' {
			prec = -1
		} else {
			prec = 6
		}
	}

	var body string
	switch verb {
	case 'f':
		body = strconv.FormatFloat(absF, 'f', prec, 64)
		if flags&fmtFlagSharp != 0 && prec == 0 && !strings.ContainsRune(body, '.') {
			body += "."
		}
	case 'e', 'E':
		body = strconv.FormatFloat(absF, verb, prec, 64)
		if flags&fmtFlagSharp != 0 && prec == 0 {
			if idx := strings.IndexAny(body, "eE"); idx >= 0 && !strings.ContainsRune(body[:idx], '.') {
				body = body[:idx] + "." + body[idx:]
			}
		}
	case 'g', 'G':
		p := prec
		if p == 0 {
			p = 1
		}
		if flags&fmtFlagSharp != 0 {
			body = formatFloatGSharp(absF, p, verb == 'G')
		} else {
			body = strconv.FormatFloat(absF, verb, p, 64)
		}
	case 'a', 'A':
		body = formatHexFloat(absF, prec, verb == 'A', flags&fmtFlagSharp != 0)
	}

	// For hex float %a/%A with 0-padding, zeros go AFTER "0x"/"0X"
	hexPrefix := ""
	if (verb == 'a' || verb == 'A') && len(body) >= 2 && body[0] == '0' && (body[1] == 'x' || body[1] == 'X') {
		hexPrefix = body[:2]
		body = body[2:]
	}
	return appendFmtNumber(out, sign, hexPrefix, body, flags, width)
}

// appendFmtExact is %f of an Integer or a Rational: all its digits, without
// going through a Float, a half rounded away from zero. As in Ruby, # does
// not add a point here.
func appendFmtExact(out []byte, v Value, flags, width, prec int) []byte {
	if flags&fmtFlagPrec == 0 {
		prec = 6
	}
	var neg bool
	var body string
	if v.Type() == MrbTTRational {
		r := v.rat().r
		neg = r.Sign() < 0
		body = new(big.Rat).Abs(r).FloatString(prec)
	} else {
		b := toBig(v)
		neg = b.Sign() < 0
		body = new(big.Int).Abs(b).String()
		if prec > 0 {
			body += "." + strings.Repeat("0", prec)
		}
	}
	var sign byte
	switch {
	case neg:
		sign = '-'
	case flags&fmtFlagPlus != 0:
		sign = '+'
	case flags&fmtFlagSpace != 0:
		sign = ' '
	}
	return appendFmtNumber(out, sign, "", body, flags, width)
}

// appendFmtNumber writes sign, hexPrefix and body in width: padded with
// zeros after the prefix, or with spaces outside.
func appendFmtNumber(out []byte, sign byte, hexPrefix, body string, flags, width int) []byte {
	signLen := 0
	if sign != 0 {
		signLen = 1
	}
	totalLen := signLen + len(hexPrefix) + len(body)
	pad := 0
	if flags&fmtFlagWidth != 0 && width > totalLen {
		pad = width - totalLen
	}
	if flags&fmtFlagMinus != 0 {
		if sign != 0 {
			out = append(out, sign)
		}
		out = append(out, hexPrefix...)
		out = append(out, body...)
		out = appendPad(out, ' ', pad)
	} else if flags&fmtFlagZero != 0 {
		if sign != 0 {
			out = append(out, sign)
		}
		out = append(out, hexPrefix...)
		out = appendPad(out, '0', pad)
		out = append(out, body...)
	} else {
		out = appendPad(out, ' ', pad)
		if sign != 0 {
			out = append(out, sign)
		}
		out = append(out, hexPrefix...)
		out = append(out, body...)
	}
	return out
}

// formatFloatGSharp formats absF for %#g / %#G, keeping trailing zeros and decimal point.
func formatFloatGSharp(absF float64, p int, upper bool) string {
	eChar := byte('e')
	if upper {
		eChar = 'E'
	}
	expStr := strconv.FormatFloat(absF, eChar, p-1, 64)
	eIdx := strings.IndexByte(expStr, eChar)
	expVal := 0
	if eIdx >= 0 {
		expVal, _ = strconv.Atoi(expStr[eIdx+1:])
	}
	if expVal < -4 || expVal >= p {
		// Scientific notation: ensure '.' when p == 1
		if p == 1 && eIdx >= 0 && !strings.ContainsRune(expStr[:eIdx], '.') {
			return expStr[:eIdx] + "." + expStr[eIdx:]
		}
		return expStr
	}
	// Fixed notation with p - 1 - expVal fractional digits
	frac := p - 1 - expVal
	if frac < 0 {
		frac = 0
	}
	s := strconv.FormatFloat(absF, 'f', frac, 64)
	if !strings.ContainsRune(s, '.') {
		s += "."
	}
	return s
}

// formatHexFloat formats absF for %a / %A matching MRI's output (e.g. "0x1.8p+0", "0x0p+0").
func formatHexFloat(absF float64, prec int, upper, sharp bool) string {
	s := strconv.FormatFloat(absF, 'x', prec, 64)
	// Go's strconv emits "0x0p+00" / "0x1.8p+00"; MRI omits the leading zero on single-digit exponents.
	if pIdx := strings.IndexByte(s, 'p'); pIdx >= 0 && pIdx+2 < len(s) {
		expSign := s[pIdx+1]
		expDigits := s[pIdx+2:]
		for len(expDigits) > 1 && expDigits[0] == '0' {
			expDigits = expDigits[1:]
		}
		mant := s[:pIdx]
		if sharp && !strings.ContainsRune(mant, '.') {
			mant += "."
		}
		s = mant + "p" + string(expSign) + expDigits
	}
	if upper {
		s = strings.ToUpper(s)
	}
	return s
}
