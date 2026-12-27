package pure

import (
	"math"
	"math/big"
	"strings"
)

func isPow2Base(base int) bool {
	return base == 2 || base == 4 || base == 8 || base == 16 || base == 32
}

// bigIntToString formats z in base (2..36), using divide-and-conquer for
// large non-power-of-two integers where math/big.Int.Text is O(n^2).
func bigIntToString(z *big.Int, base int) string {
	if isPow2Base(base) || z.BitLen() < 1024 {
		return z.Text(base)
	}
	neg := z.Sign() < 0
	abs := z
	if neg {
		abs = new(big.Int).Neg(z)
	}
	estDigits := int(float64(abs.BitLen())*math.Log(2)/math.Log(float64(base))) + 2
	var sb strings.Builder
	sb.Grow(estDigits + 1)
	if neg {
		sb.WriteByte('-')
	}
	powCache := make(map[int]*big.Int)
	bigIntAppendDC(&sb, abs, base, estDigits, true, powCache)
	return sb.String()
}

func bigIntPow(base, exp int, cache map[int]*big.Int) *big.Int {
	if p, ok := cache[exp]; ok {
		return p
	}
	var p *big.Int
	if exp <= 16 {
		p = new(big.Int).Exp(big.NewInt(int64(base)), big.NewInt(int64(exp)), nil)
	} else {
		half := exp / 2
		ph := bigIntPow(base, half, cache)
		p = new(big.Int).Mul(ph, ph)
		if exp&1 != 0 {
			p.Mul(p, big.NewInt(int64(base)))
		}
	}
	cache[exp] = p
	return p
}

func bigIntAppendDC(sb *strings.Builder, abs *big.Int, base, width int, top bool, cache map[int]*big.Int) {
	if abs.BitLen() < 1024 {
		s := abs.Text(base)
		if !top && len(s) < width {
			sb.WriteString(strings.Repeat("0", width-len(s)))
		}
		sb.WriteString(s)
		return
	}
	half := width / 2
	if half < 16 {
		half = 16
	}
	p := bigIntPow(base, half, cache)
	q, r := new(big.Int).QuoRem(abs, p, new(big.Int))
	if q.Sign() == 0 {
		bigIntAppendDC(sb, r, base, width, top, cache)
		return
	}
	bigIntAppendDC(sb, q, base, width-half, top, cache)
	bigIntAppendDC(sb, r, base, half, false, cache)
}

// parseBigIntString parses an unsigned or signed digit string in base (2..36),
// using divide-and-conquer for large non-power-of-two strings where
// math/big.Int.SetString is O(n^2).
func parseBigIntString(s string, base int) (*big.Int, bool) {
	if len(s) < 256 || isPow2Base(base) {
		return new(big.Int).SetString(s, base)
	}
	neg := false
	digits := s
	if len(digits) > 0 && (digits[0] == '-' || digits[0] == '+') {
		neg = digits[0] == '-'
		digits = digits[1:]
	}
	if len(digits) == 0 {
		return nil, false
	}
	powCache := make(map[int]*big.Int)
	z, ok := parseBigIntDC(digits, base, powCache)
	if !ok {
		return nil, false
	}
	if neg {
		z.Neg(z)
	}
	return z, true
}

func parseBigIntDC(digits string, base int, cache map[int]*big.Int) (*big.Int, bool) {
	if len(digits) < 256 {
		return new(big.Int).SetString(digits, base)
	}
	mid := len(digits) / 2
	hi, ok := parseBigIntDC(digits[:mid], base, cache)
	if !ok {
		return nil, false
	}
	lo, ok := parseBigIntDC(digits[mid:], base, cache)
	if !ok {
		return nil, false
	}
	p := bigIntPow(base, len(digits)-mid, cache)
	hi.Mul(hi, p)
	hi.Add(hi, lo)
	return hi, true
}
