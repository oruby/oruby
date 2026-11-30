package compiler_test

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
	suite, err := filepath.Abs("../bench/aot/suite.rb")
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
	var table strings.Builder
	fmt.Fprintf(&table, "| Benchmark | Interpreter (ms) | Compiled (ms) | Speedup |\n|---|---:|---:|---:|\n")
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
		fmt.Fprintf(&table, "| %s | %d | %d | %s |\n", n, ims[n], ams[n], speed)
	}
	fmt.Println(table.String())
	if out := os.Getenv("ORUBY_BENCH_OUT"); out != "" {
		_ = os.WriteFile(out, []byte(table.String()), 0o644)
	}
}
