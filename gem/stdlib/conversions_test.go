//go:build !oruby_pure

package stdlib_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestConversionCases runs the cases tools/purerun checks on pure (objects
// that convert, delegators, DelegateClass) on standalone oruby, against the
// output Ruby gave for them.
func TestConversionCases(t *testing.T) {
	bin, _ := filepath.Abs("../../bin/oruby")
	if _, err := os.Stat(bin); err != nil {
		t.Skip("bin/oruby is not built")
	}
	dir := filepath.Join("..", "..", "tools", "purerun", "testdata")
	prelude, err := os.ReadFile(filepath.Join(dir, "_prelude.rb"))
	if err != nil {
		t.Fatal(err)
	}
	accepted := map[string]bool{"sclass vis": true} // names the object, not its class
	for _, name := range []string{"equality", "conversions", "frozen", "delegate_hard", "delegateclass", "respondto", "implicit", "long_sequences", "sets_and_sorts", "stringio_random", "stringio_edges", "stringio_encodings", "ruby41", "ruby41_libs", "ensure_errinfo", "masgn_order", "def_visibility", "rescue_backtrace", "super_method", "masgn_to_ary", "cmp_sign", "hash_derived", "method_objects", "compare_failed", "body_visibility"} {
		t.Run(name, func(t *testing.T) {
			src, err := os.ReadFile(filepath.Join(dir, name+".rb"))
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(filepath.Join(dir, name+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), name+".rb")
			if err := os.WriteFile(file, append(prelude, src...), 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(bin, file).Output()
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			got := strings.Split(string(out), "\n")
			for i, line := range strings.Split(string(want), "\n") {
				label, _, _ := strings.Cut(line, " => ")
				if accepted[label] {
					continue
				}
				if i >= len(got) || got[i] != line {
					t.Fatalf("line %d\nwant %s\ngot  %s", i+1, line, strings.Join(got[min(i, len(got)):min(i+1, len(got))], ""))
				}
			}
		})
	}
}
