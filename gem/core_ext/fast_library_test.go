package core_ext_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// testdata/fast_library.rb prints what MRI 4.1 does (fast_library.txt).
// It runs in the oruby command, which has every gem the file uses.
func TestFastLibraryAsMRI(t *testing.T) {
	bin := t.TempDir() + "/oruby"
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/oruby").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	cmd := exec.Command(bin, "-W0", "testdata/fast_library.rb")
	cmd.Env = append(os.Environ(), "TZ=Europe/Belgrade")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want, err := os.ReadFile("testdata/fast_library.txt")
	if err != nil {
		t.Fatal(err)
	}
	got, exp := strings.Split(string(out), "\n"), strings.Split(string(want), "\n")
	bad := 0
	for i := 0; i < len(got) || i < len(exp); i++ {
		var g, e string
		if i < len(got) {
			g = got[i]
		}
		if i < len(exp) {
			e = exp[i]
		}
		if g != e {
			if bad++; bad <= 20 {
				t.Errorf("line %d\n got: %s\nwant: %s", i+1, g, e)
			}
		}
	}
	if bad > 0 {
		t.Errorf("%d lines differ", bad)
	}
}
