package compiler_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

var benchLine = regexp.MustCompile(`^(.+?)\s+(\d+) ms\s+(.*)$`)

func parseBench(out string) (names []string, ms map[string]int, res map[string]string) {
	ms, res = map[string]int{}, map[string]string{}
	for _, l := range strings.Split(out, "\n") {
		if m := benchLine.FindStringSubmatch(strings.TrimRight(l, " \r")); m != nil {
			n, _ := strconv.Atoi(m[2])
			names = append(names, m[1])
			ms[m[1]] = n
			res[m[1]] = m[3]
		}
	}
	return
}

// TestBenchAOT runs bench/aot/suite.rb under the interpreter (bin/oruby) and as
// compiled Go, and prints a comparison table (set ORUBY_BENCH=1; it is a
// measurement, not a check, except that both runs must give the same results).
func TestBenchAOT(t *testing.T) {
	if os.Getenv("ORUBY_BENCH") == "" {
		t.Skip("set ORUBY_BENCH=1 to run the AOT benchmark suite")
	}
	file := "../bench/aot/suite.rb"
	if f := os.Getenv("ORUBY_BENCH_SUITE"); f != "" {
		file = f
	}
	suite, err := filepath.Abs(file)
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(suite)
	if err != nil {
		t.Fatal(err)
	}
	interp, err := filepath.Abs("../bin/oruby")
	if err != nil {
		t.Fatal(err)
	}
	iout, err := exec.Command(interp, suite).CombinedOutput()
	if err != nil {
		t.Fatalf("interpreter run failed: %v\n%s", err, iout)
	}
	_, work := compileLocalArrays(t, string(src))
	aout := buildAndRun(t, work)

	names, ims, ires := parseBench(string(iout))
	_, ams, ares := parseBench(aout)

	// optional: CRuby (ORUBY_MRI=/path/to/ruby), the median of three runs
	var mms map[string]int
	if mri := os.Getenv("ORUBY_MRI"); mri != "" {
		var runs []map[string]int
		for i := 0; i < 3; i++ {
			out, err := exec.Command(mri, suite).CombinedOutput()
			if err != nil {
				t.Fatalf("%s failed: %v\n%s", mri, err, out)
			}
			_, m, mres := parseBench(string(out))
			for _, n := range names {
				if mres[n] != ires[n] {
					t.Errorf("%s: MRI answered %q, oruby %q", n, mres[n], ires[n])
				}
			}
			runs = append(runs, m)
		}
		mms = map[string]int{}
		for _, n := range names {
			v := []int{runs[0][n], runs[1][n], runs[2][n]}
			sort.Ints(v)
			mms[n] = v[1]
		}
	}
	var table strings.Builder
	if mms != nil {
		fmt.Fprintf(&table, "| Benchmark | CRuby (ms) | oruby interpreter (ms) | oruby compiled (ms) | vs interpreter | vs CRuby |\n|---|---:|---:|---:|---:|---:|\n")
	} else {
		fmt.Fprintf(&table, "| Benchmark | Interpreter (ms) | Compiled (ms) | Speedup |\n|---|---:|---:|---:|\n")
	}
	for _, n := range names {
		if ires[n] != ares[n] {
			t.Errorf("%s: interpreter answered %q, compiled %q", n, ires[n], ares[n])
		}
		speed := "n/a"
		if ams[n] > 0 {
			speed = fmt.Sprintf("%.0fx", float64(ims[n])/float64(ams[n]))
		} else if ims[n] > 0 {
			speed = ">" + strconv.Itoa(ims[n]) + "x"
		}
		if mms != nil {
			vsMRI := "n/a"
			if ams[n] > 0 {
				vsMRI = fmt.Sprintf("%.1fx", float64(mms[n])/float64(ams[n]))
			}
			fmt.Fprintf(&table, "| %s | %d | %d | %d | %s | %s |\n", n, mms[n], ims[n], ams[n], speed, vsMRI)
			continue
		}
		fmt.Fprintf(&table, "| %s | %d | %d | %s |\n", n, ims[n], ams[n], speed)
	}
	// ORUBY_BENCH_GUARD=1 turns the table into a loose regression check, with
	// slack for the 1 ms timer: on suite.rb (what the compiler keeps in Go) compiled
	// code must stay at least twice as fast as the interpreter; on suite_oo.rb
	// (everyday object-oriented code) it must not fall to more than 2.5x slower.
	if os.Getenv("ORUBY_BENCH_GUARD") != "" {
		oo := strings.HasSuffix(suite, "suite_oo.rb")
		for _, n := range names {
			if oo && ams[n] > ims[n]*5/2+3 {
				t.Errorf("guard: %s: compiled %d ms against %d ms interpreted (more than 2.5x slower)", n, ams[n], ims[n])
			}
			if !oo && ams[n]*2 > ims[n]+2 {
				t.Errorf("guard: %s: compiled %d ms against %d ms interpreted (less than 2x faster)", n, ams[n], ims[n])
			}
		}
	}
	fmt.Println(table.String())
	if out := os.Getenv("ORUBY_BENCH_OUT"); out != "" {
		_ = os.WriteFile(out, []byte(table.String()), 0o644)
	}
}
