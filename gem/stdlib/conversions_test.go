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
	// mruby's wording of an error, and names and radixes that do not convert
	accepted := map[string]bool{
		"S [] conv": true, "S [] deleg": true, "S sym conv": true, "S sym deleg": true,
		"N to_s conv": true, "N to_s deleg": true,
		"sclass undef": true, "sclass vis": true, "extend": true,
		// a respond_to? that says no, yes or takes one argument, asked in Ruby code
		"no: to_s": true, "no: + str": true, "no: index": true,
		"yes: + str": true, "yes: flatten": true, "one arg": true,
	}
	for _, name := range []string{"equality", "conversions", "frozen", "delegate_hard", "delegateclass", "respondto"} {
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
