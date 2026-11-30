package compiler_test

import (
	"runtime"
	"testing"

	"github.com/oruby/oruby"
)

func BenchmarkAOTEvalOneGo(b *testing.B) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	_ = mrb.TopSelf()
	code := `1 + 2 * 3 - 4`

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, err := mrb.AotEvalOneGo(code, "(bench)", 1)
		if err != nil {
			b.Fatal(err)
		}
		if v.Int() != 3 {
			b.Fatalf("unexpected %d", v.Int())
		}
	}
}

func BenchmarkAOTFastPaths(b *testing.B) {
	mrb := oruby.MrbOpen()
	defer mrb.Close()

	obj, err := mrb.Eval(`
class BenchBox
  def initialize
    @a = 1; @b = 2; @c = 3; @d = 4; @e = 5
  end
end
BenchBox.new
`)
	if err != nil {
		b.Fatal(err)
	}
	symE := mrb.Intern("@e")
	s1 := mrb.StrNew("hello_oruby_aot_world")
	s2 := mrb.StrNew("hello_oruby_aot_world")
	suf := mrb.StrNew("_world")
	h := mrb.HashNew()
	k := mrb.Intern("key").Value()
	mrb.HashSet(h, k, oruby.AotFixnum(42))
	hv := h.Value()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		mrb.AotIVSetFast(obj.Value(), symE, oruby.AotFixnum(int64(i)))
		_, _ = mrb.AotStrEq(s1, s2)
		_, _ = mrb.AotStrEndWith(s1, suf)
		_, _ = mrb.AotHashKeyPFast(hv, k)
	}
}

func BenchmarkAOTParallelStates(b *testing.B) {
	workers := runtime.GOMAXPROCS(0)
	if workers < 1 {
		workers = 1
	}
	states := make([]*oruby.MrbState, workers)
	for i := 0; i < workers; i++ {
		m := oruby.MrbOpen()
		m.ObjectClass().DefineMethod("aot_work", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
			n := mrb.GetArgsFirst().Int64()
			var s int64
			for j := int64(0); j < n; j++ {
				s += j
			}
			return oruby.AotFixnum(s)
		}, m.ArgsReq(1))
		states[i] = m
	}
	defer func() {
		for _, m := range states {
			m.Close()
		}
	}()

	b.Run("SingleState", func(b *testing.B) {
		m := states[0]
		top := m.TopSelf()
		sym := m.Intern("aot_work")
		var ic oruby.AotIC
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if _, err := m.AotCall1IC(top, top, sym, oruby.AotFixnum(100), false, &ic); err != nil {
				b.Fatal(err)
			}
		}
	})

	b.Run("ParallelStates", func(b *testing.B) {
		pool := make(chan *oruby.MrbState, workers)
		for _, m := range states {
			pool <- m
		}
		b.ResetTimer()
		b.RunParallel(func(pb *testing.PB) {
			m := <-pool
			defer func() { pool <- m }()
			top := m.TopSelf()
			sym := m.Intern("aot_work")
			var ic oruby.AotIC
			for pb.Next() {
				if _, err := m.AotCall1IC(top, top, sym, oruby.AotFixnum(100), false, &ic); err != nil {
					b.Fatal(err)
				}
			}
		})
	})
}
