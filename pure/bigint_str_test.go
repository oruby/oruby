package pure

import (
	"math/big"
	"strings"
	"testing"
)

func TestBigIntStringRoundTrip(t *testing.T) {
	cases := []*big.Int{
		big.NewInt(0),
		big.NewInt(123456789),
		new(big.Int).Neg(new(big.Int).Exp(big.NewInt(10), big.NewInt(500), nil)),
		new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 4096), big.NewInt(1)),
		new(big.Int).Mul(
			new(big.Int).Exp(big.NewInt(3), big.NewInt(1500), nil),
			new(big.Int).Exp(big.NewInt(7), big.NewInt(900), nil),
		),
	}
	for _, base := range []int{2, 3, 7, 8, 10, 12, 16, 36} {
		for _, z := range cases {
			want := z.Text(base)
			got := bigIntToString(z, base)
			if got != want {
				t.Fatalf("base %d: bigIntToString mismatch (len %d vs %d)", base, len(got), len(want))
			}
			parsed, ok := parseBigIntString(got, base)
			if !ok || parsed.Cmp(z) != 0 {
				t.Fatalf("base %d: parseBigIntString roundtrip failed (ok=%v)", base, ok)
			}
		}
	}

	// Leading zeros & 20,000-digit decimal string
	bigStr := strings.Repeat("1234567890", 2000)
	z, ok := parseBigIntString(bigStr, 10)
	if !ok {
		t.Fatal("parse 20000 digits failed")
	}
	if out := bigIntToString(z, 10); out != bigStr {
		t.Fatalf("20000-digit roundtrip mismatch (len %d vs %d)", len(out), len(bigStr))
	}
}
