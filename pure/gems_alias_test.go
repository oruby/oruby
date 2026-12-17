package pure

import "testing"

// TestGemTakesPrecedenceOverAlias: a gem registered under a name that is
// also a GemAlias is what require runs, in either registration order (a Go
// extension providing erb/escape over gem/erubi's alias to its whole erb).
func TestGemTakesPrecedenceOverAlias(t *testing.T) {
	ran := map[string]bool{}
	LazyGem("zz_alias_target", func(*MrbState) interface{} { ran["target"] = true; return nil })
	GemAlias("zz_feat_a", "zz_alias_target")
	LazyGem("zz_feat_a", func(*MrbState) interface{} { ran["a"] = true; return nil })
	LazyGem("zz_feat_b", func(*MrbState) interface{} { ran["b"] = true; return nil })
	GemAlias("zz_feat_b", "zz_alias_target")
	mrb := Open()
	defer mrb.Close()
	for _, name := range []string{"zz_feat_a", "zz_feat_b"} {
		if _, err := mrb.Require(name); err != nil {
			t.Fatalf("require %s: %v", name, err)
		}
	}
	if !ran["a"] || !ran["b"] || ran["target"] {
		t.Fatalf("ran %v, want the gems a and b, not the alias target", ran)
	}
	defer func() {
		if recover() == nil {
			t.Fatal("a second alias for the same name must panic")
		}
	}()
	GemAlias("zz_feat_c", "zz_alias_target")
	GemAlias("zz_feat_c", "zz_alias_target")
}
