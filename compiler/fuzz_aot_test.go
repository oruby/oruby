package compiler_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestFuzzAOT is a differential fuzzer: scripts/fuzz_aot_gen.rb makes a random
// program (loops, inlined blocks, local arrays/strings/hashes, overflow edges),
// which runs under the interpreter and as compiled Go; their output must be
// identical. ORUBY_FUZZ=N runs N seeds from ORUBY_FUZZ_START (default 1);
// ORUBY_FUZZ_METHODS sets the methods per program (default 40); ORUBY_MRI also
// compares the interpreter with CRuby (reported, not a failure); a failing
// program is saved to ORUBY_FUZZ_OUT (default the temp directory).
func TestFuzzAOT(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("ORUBY_FUZZ"))
	if n <= 0 {
		t.Skip("set ORUBY_FUZZ=<number of seeds> to run the AOT differential fuzzer")
	}
	start, _ := strconv.Atoi(os.Getenv("ORUBY_FUZZ_START"))
	if start == 0 {
		start = 1
	}
	methods := os.Getenv("ORUBY_FUZZ_METHODS")
	if methods == "" {
		methods = "40"
	}
	interp, _ := filepath.Abs("../bin/oruby")
	gen, _ := filepath.Abs("../scripts/fuzz_aot_gen.rb")
	outDir := os.Getenv("ORUBY_FUZZ_OUT")
	if outDir == "" {
		outDir = os.TempDir()
	}
	mri := os.Getenv("ORUBY_MRI")

	failures, interpDiffs := 0, 0
	for seed := start; seed < start+n; seed++ {
		src, err := exec.Command(interp, gen, strconv.Itoa(seed), methods).Output()
		if err != nil {
			t.Fatalf("seed %d: generator: %v", seed, err)
		}
		prog := filepath.Join(outDir, fmt.Sprintf("fuzz_%d.rb", seed))
		if err := os.WriteFile(prog, src, 0o644); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		iout, _ := exec.CommandContext(ctx, interp, prog).CombinedOutput()
		cancel()
		_, work := compileLocalArrays(t, string(src))
		aout := buildAndRun(t, work)

		if string(iout) != aout+"\n" && strings.TrimSpace(string(iout)) != strings.TrimSpace(aout) {
			failures++
			il, al := strings.Split(strings.TrimSpace(string(iout)), "\n"), strings.Split(strings.TrimSpace(aout), "\n")
			for i := 0; i < len(il) && i < len(al); i++ {
				if il[i] != al[i] {
					t.Errorf("seed %d (%s): interpreter and compiled differ at line %d:\n  interpreter: %s\n  compiled:    %s", seed, prog, i+1, il[i], al[i])
					break
				}
			}
		}
		if mri != "" {
			mctx, mcancel := context.WithTimeout(context.Background(), 40*time.Second)
			mout, _ := exec.CommandContext(mctx, mri, prog).CombinedOutput()
			mcancel()
			if strings.TrimSpace(string(mout)) != strings.TrimSpace(string(iout)) {
				interpDiffs++
				ml, il := strings.Split(strings.TrimSpace(string(mout)), "\n"), strings.Split(strings.TrimSpace(string(iout)), "\n")
				for i := 0; i < len(ml) && i < len(il); i++ {
					if ml[i] != il[i] {
						t.Logf("seed %d: interpreter differs from CRuby at line %d:\n  CRuby:       %s\n  interpreter: %s", seed, i+1, ml[i], il[i])
						break
					}
				}
			}
		}
		if string(iout) == aout+"\n" || strings.TrimSpace(string(iout)) == strings.TrimSpace(aout) {
			if interpDiffs == 0 || mri == "" {
				_ = os.Remove(prog)
			}
		}
	}
	t.Logf("%d seeds, %d compiled-vs-interpreter differences, %d interpreter-vs-CRuby differences", n, failures, interpDiffs)
}
