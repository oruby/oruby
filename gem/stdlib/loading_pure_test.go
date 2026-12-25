//go:build oruby_pure

package stdlib_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby/pure"
)

// require_relative of an absolute path (net-smtp loads its auth_*.rb so), and
// a file with global variable aliases (English.rb, which rubyzip requires).
func TestLoadingPure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	dir := t.TempDir()
	for name, src := range map[string]string{
		"main.rb":       "Dir.glob(\"#{__dir__}/sub/part_*.rb\") { |f| $loaded << require_relative(f) << require_relative(f) }\n",
		"sub/part_a.rb": "$loaded << :a\n",
		"aliases.rb":    "alias $ZZ_ERROR_INFO $!\nalias $ZZ_MINE $zz_yours\n$zz_yours = 1\n$ZZ_MINE += 1\n",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := pure.NewSubprocessEvalCompiler(compiler)
	defer c.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(c)
	mrb.GVSet(mrb.Intern("$dir"), mrb.StrNew(dir))
	v, err := mrb.EvalString(`
$loaded = []
require "#{$dir}/main"
require "#{$dir}/aliases"
begin; raise "x"; rescue; e = eval("$ZZ_ERROR_INFO"); end
[$loaded, e, $zz_yours].inspect
`, "loading.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), `[[:a, true, false], #<RuntimeError: x>, 2]`; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}
