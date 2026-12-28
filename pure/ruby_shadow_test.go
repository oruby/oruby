package pure

import (
	"sort"
	"strings"
	"testing"
)

// A Ruby method from mruby's mrblib (mrblib.mrb, mrbgems.mrb) that a class
// defines where its ancestor already has a Go one makes the class run the
// slow Ruby code: Array#sort_by did, hiding Enumerable#sort_by, until it got
// a Go Array#sort_by. loadMrbgems keeps Go methods only on the same class,
// so this catches the case it misses. The allowed ones differ from the
// inherited method on purpose.
func TestNoRubyMethodHidesGo(t *testing.T) {
	allowed := map[string]string{
		"Integer#integer?":       "answers true where Numeric#integer? answers false",
		"NameError#initialize":   "takes name: and receiver:",
		"Range#entries":          "raises for an endless Range before Enumerable#entries",
		"Range#to_a":             "raises for an endless Range before Enumerable#to_a",
		"Range#min":              "answers a numeric Range from its ends, raises for an endless one",
		"Range#max":              "answers a numeric Range from its ends, raises for an endless one",
		"Range#minmax":           "answers from the ends, as Range#min and #max",
		"FrozenError#initialize": "takes receiver:",
		"KeyError#initialize":    "takes receiver: and key:",
		"Mutex#sleep":            "unlocks the Mutex meanwhile",
	}
	mrb := Open()
	defer mrb.Close()
	mods, err := mrb.LoadIrepBytes(compile(t, `Object.constants.map { |c| Object.const_get(c) rescue nil }.select { |m| m.is_a?(Module) }.uniq`, false))
	if err != nil {
		t.Fatal(err)
	}
	isGo := func(m Method) bool { return m.Defined() && (m.Func != nil || (m.Proc != nil && m.Proc.irep == nil)) }
	isRuby := func(m Method) bool { return m.Defined() && m.Func == nil && m.Proc != nil && m.Proc.irep != nil }
	var bad []string
	check := func(c *RClass) {
		if c == nil || c.mt == nil {
			return
		}
		anc := mrb.Ancestors(c)
		c.mt.each(func(k MrbSym, m Method) {
			if !isRuby(m) {
				return
			}
			for _, a := range anc[1:] {
				if a.mt == nil {
					continue
				}
				am, ok := a.mt.get(k)
				if !ok || !am.Defined() {
					continue
				}
				name := mrb.ClassName(c) + "#" + mrb.Name(k)
				if isGo(am) {
					if _, ok := allowed[name]; !ok {
						bad = append(bad, name+" (Ruby) hides "+mrb.ClassName(a)+"#"+mrb.Name(k)+" (Go)")
					}
				}
				break
			}
		})
	}
	seen := map[*RClass]bool{}
	for _, v := range mods.ary().slice() {
		c := v.class()
		if seen[c] {
			continue
		}
		seen[c] = true
		check(c)
		if sc, err := mrb.SingletonClass(v); err == nil {
			check(sc)
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		t.Errorf("Ruby methods hiding Go ones (give the class a Go method, or allow it here with the reason):\n%s", strings.Join(bad, "\n"))
	}
}
