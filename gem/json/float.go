package json

import (
	"math"
	"strconv"
	"strings"
)

func splitSciFloat(f float64) (digits string, exp int) {
	raw := strconv.FormatFloat(f, 'e', -1, 64)
	eIdx := strings.IndexByte(raw, 'e')
	mant := raw[:eIdx]
	exp, _ = strconv.Atoi(raw[eIdx+1:])
	if dotIdx := strings.IndexByte(mant, '.'); dotIdx >= 0 {
		digits = mant[:dotIdx] + mant[dotIdx+1:]
	} else {
		digits = mant
	}
	return digits, exp
}

func appendRubyFloat(buf []byte, f float64) []byte {
	if f == 0 {
		if math.Signbit(f) {
			return append(buf, "-0.0"...)
		}
		return append(buf, "0.0"...)
	}
	if f < 0 {
		buf = append(buf, '-')
		f = -f
	}
	digits, exp := splitSciFloat(f)
	k := len(digits)
	n := exp + 1
	if n > 0 {
		if n < k && n <= 16 {
			buf = append(buf, digits[:n]...)
			buf = append(buf, '.')
			buf = append(buf, digits[n:]...)
			return buf
		}
		if n >= k && n <= 15 {
			buf = append(buf, digits...)
			for i := k; i < n; i++ {
				buf = append(buf, '0')
			}
			buf = append(buf, '.', '0')
			return buf
		}
	} else if n >= -8 {
		buf = append(buf, '0', '.')
		for i := 0; i < -n; i++ {
			buf = append(buf, '0')
		}
		buf = append(buf, digits...)
		return buf
	}
	buf = append(buf, digits[0])
	if k > 1 {
		buf = append(buf, '.')
		buf = append(buf, digits[1:]...)
	}
	buf = append(buf, 'e')
	if exp >= 0 {
		buf = append(buf, '+')
		if exp < 10 {
			buf = append(buf, '0')
		}
		buf = strconv.AppendInt(buf, int64(exp), 10)
	} else {
		buf = append(buf, '-')
		ae := -exp
		if ae < 10 {
			buf = append(buf, '0')
		}
		buf = strconv.AppendInt(buf, int64(ae), 10)
	}
	return buf
}
