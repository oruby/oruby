package pure

import (
	"strings"
	"testing"

	"github.com/oruby/oruby/ibis/railsparts"
)

func withRailsParts(t *testing.T, parts map[string]railsparts.Variant) {
	t.Helper()
	saved := railsParts
	SetRailsParts(parts)
	t.Cleanup(func() { railsParts = saved })
}

func replaceAll(t *testing.T, src string, pairs ...string) string {
	t.Helper()
	for i := 0; i < len(pairs); i += 2 {
		if !strings.Contains(src, pairs[i]) {
			t.Fatalf("no %q in the source", pairs[i])
		}
		src = strings.ReplaceAll(src, pairs[i], pairs[i+1])
	}
	return src
}

func sameLines(t *testing.T, ruby, fast string) {
	t.Helper()
	r, f := strings.Split(ruby, "\n"), strings.Split(fast, "\n")
	for i := range r {
		if i >= len(f) || r[i] != f[i] {
			t.Fatalf("catalog changes result %d:\nruby: %.300q\nfast: %.300q", i, r[i], f[min(i, len(f)-1)])
		}
	}
}

// TestI18nVariants: i18n 1.14 keeps its config and fallbacks elsewhere.
func TestI18nVariants(t *testing.T) {
	for name, c := range map[string]struct {
		v        railsparts.Variant
		get, set string
	}{
		"1.14.0": {railsparts.I18nThreadLocal, "Thread.current[:i18n_config]", "Thread.current[:i18n_config] = "},
		"1.14.8": {railsparts.I18nThreadVariable, "Thread.current.thread_variable_get(:i18n_config)", "Thread.current.thread_variable_set :i18n_config, "},
	} {
		t.Run(name, func(t *testing.T) {
			withRailsParts(t, map[string]railsparts.Variant{railsparts.I18n: c.v | railsparts.I18nFallbacksLocal, railsparts.ViewI18n: 0})
			src := replaceAll(t, miniI18n, "current = Fiber[:i18n_config] ||", "current = "+c.get+" ||", "Fiber[:i18n_config] = ", c.set, "Fiber[:i18n_fallbacks]", "Thread.current[:i18n_fallbacks]")
			n0, d0 := trCounts.fast.Load(), trCounts.differ.Load()
			ruby, fast := runIdiomParity(t, src+translateParityRun+"$out.join(\"\\n\")\n")
			sameLines(t, ruby, fast)
			if n := trCounts.fast.Load() - n0; n < 1000 {
				t.Errorf("only %d by Go", n)
			}
			if d := trCounts.differ.Load() - d0; d != 0 {
				t.Errorf("%d keys differed", d)
			}
		})
	}
}

// TestRailsPartsOff: a part the build did not name stays off.
func TestRailsPartsOff(t *testing.T) {
	withRailsParts(t, nil)
	m0, n0 := relCounts.merges.Load()+relCounts.wheres.Load()+relCounts.targets.Load(), trCounts.fast.Load()+trCounts.checked.Load()
	runIdiomParity(t, miniRelation+relationParityRun)
	runIdiomParity(t, miniI18n+translateParityRun)
	if relCounts.merges.Load()+relCounts.wheres.Load()+relCounts.targets.Load() != m0 || trCounts.fast.Load()+trCounts.checked.Load() != n0 {
		t.Error("a part ran in Go")
	}
}
