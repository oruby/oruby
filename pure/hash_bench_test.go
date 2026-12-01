// Hash operations by key kind (hash.go), in Go: go test -bench Hash ./pure/

package pure

import (
	"fmt"
	"testing"
)

func BenchmarkHash(b *testing.B) {
	mrb := Open()
	for _, n := range []int{2, 8, 100, 10000} {
		b.Run(fmt.Sprintf("insert-int-%d", n), func(b *testing.B) {
			for b.Loop() {
				h := newHash(mrb)
				for i := 0; i < n; i++ {
					h.set(mrb, IntValue(int64(i)), IntValue(1))
				}
			}
		})
	}
	for _, n := range []int{2, 8, 100} {
		syms := make([]Value, n)
		for i := range syms {
			syms[i] = SymbolValue(mrb.Intern(fmt.Sprintf("s%d", i)))
		}
		b.Run(fmt.Sprintf("sym-build-and-get-%d", n), func(b *testing.B) {
			for b.Loop() {
				h := newHash(mrb)
				for _, k := range syms {
					h.set(mrb, k, IntValue(1))
				}
				for _, k := range syms {
					h.get(mrb, k)
				}
			}
		})
	}
	b.Run("update-int-100-keys-x1000", func(b *testing.B) {
		h := newHash(mrb)
		for i := 0; i < 100; i++ {
			h.set(mrb, IntValue(int64(i)), IntValue(0))
		}
		for b.Loop() {
			for i := 0; i < 1000; i++ {
				k := IntValue(int64(i % 100))
				v, _ := h.get(mrb, k)
				h.set(mrb, k, IntValue(v.Int()+1))
			}
		}
	})
	for _, n := range []int{3, 50} {
		ks := make([]Value, n)
		for i := range ks {
			ks[i] = mrb.StrNew(fmt.Sprintf("content_type_%d", i))
		}
		b.Run(fmt.Sprintf("get-string-key-%d-keys-x1000", n), func(b *testing.B) {
			h := newHash(mrb)
			for _, k := range ks {
				h.set(mrb, k, IntValue(0))
			}
			for b.Loop() {
				for i := 0; i < 1000; i++ {
					h.get(mrb, ks[i%n])
				}
			}
		})
	}
}
