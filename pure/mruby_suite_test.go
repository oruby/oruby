package pure

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

func compileFile(t *testing.T, mrbc, srcPath, outPath string) error {
	t.Helper()
	cmd := exec.Command(mrbc, "-g", "-o", outPath, srcPath)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(b)))
	}
	return nil
}

func TestMrubySuite(t *testing.T) {
	if os.Getenv("PURE_MRUBY_TEST") == "" {
		t.Skip("set PURE_MRUBY_TEST=1 to run mruby/test/t/*.rb suite")
	}
	mrbc := mrbcPath(t)
	tmp := t.TempDir()

	assertSrc := filepath.Join(mrubyDir, "test/assert.rb")
	assertBinPath := filepath.Join(tmp, "assert.mrb")
	if err := compileFile(t, mrbc, assertSrc, assertBinPath); err != nil {
		t.Fatalf("compile assert.rb: %v", err)
	}
	assertBin, err := os.ReadFile(assertBinPath)
	if err != nil {
		t.Fatal(err)
	}

	files, err := filepath.Glob(filepath.Join(mrubyDir, "test/t/*.rb"))
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)

	type fileResult struct {
		name   string
		status string
		ok     int64
		ko     int64
		kill   int64
		skip   int64
		detail string
	}

	var results []fileResult
	var totalOK, totalKO, totalKill, totalSkip int64
	passFiles := 0
	missingMethods := map[string]int{}
	reMissing := regexp.MustCompile(`undefined method '([^']+)' for (?:an instance of )?([^\s(]+)`)

	only := os.Getenv("PURE_MRUBY_FILE")
	for _, f := range files {
		base := filepath.Base(f)
		if only != "" && base != only {
			continue
		}
		if os.Getenv("PURE_MRUBY_TRACE") != "" {
			fmt.Fprintf(os.Stderr, "running %s...\n", base)
		}
		binPath := filepath.Join(tmp, base+".mrb")
		if err := compileFile(t, mrbc, f, binPath); err != nil {
			results = append(results, fileResult{name: base, status: "COMPILE_ERR", detail: err.Error()})
			continue
		}
		bin, err := os.ReadFile(binPath)
		if err != nil {
			t.Fatal(err)
		}

		mrb := Open()
		var out bytes.Buffer
		mrb.Stdout = &out

		// Minimal test-harness shims for mruby/test/assert.rb
		mrb.ConstSet(mrb.objectClass, mrb.Intern("RUBY_ENGINE"), mrb.StrNew("mruby"))
		mrb.DefineModuleFunctionV(mrb.kernelModule, "t_print", func(mrb *MrbState, self Value) Value {
			for _, a := range mrb.GetArgs() {
				if s, err := mrb.objAsString(a); err == nil {
					mrb.writeOut(s)
				}
			}
			return nilValue
		}, ArgsAny())

		if _, err := mrb.LoadIrepBytes(assertBin); err != nil {
			mrb.Close()
			t.Fatalf("assert.rb failed on %s: %v", base, err)
		}

		_, runErr := mrb.LoadIrepBytes(bin)
		ok := mrb.GVGet(mrb.Intern("$ok_test")).Int()
		ko := mrb.GVGet(mrb.Intern("$ko_test")).Int()
		kill := mrb.GVGet(mrb.Intern("$kill_test")).Int()
		skip := mrb.GVGet(mrb.Intern("$skip_test")).Int()
		asserts := mrb.GVGet(mrb.Intern("$asserts")).Array()

		totalOK += ok
		totalKO += ko
		totalKill += kill
		totalSkip += skip

		var detail string
		status := "PASS"
		if runErr != nil {
			status = "ERR"
			detail = runErr.Error()
		} else if ko > 0 || kill > 0 {
			status = "FAIL"
			if len(asserts) > 0 {
				detail = strings.SplitN(asserts[0].String(), "\n", 2)[0]
			}
		} else {
			passFiles++
		}

		for _, a := range asserts {
			for _, m := range reMissing.FindAllStringSubmatch(a.String(), -1) {
				missingMethods[m[2]+"#"+m[1]]++
			}
		}
		if runErr != nil {
			for _, m := range reMissing.FindAllStringSubmatch(runErr.Error(), -1) {
				missingMethods[m[2]+"#"+m[1]]++
			}
		}

		results = append(results, fileResult{
			name: base, status: status, ok: ok, ko: ko, kill: kill, skip: skip, detail: detail,
		})
		mrb.Close()
	}

	t.Logf("=== mruby/test/t/*.rb summary: %d / %d files PASS ===", passFiles, len(files))
	t.Logf("Assertions: ok=%d ko=%d kill=%d skip=%d", totalOK, totalKO, totalKill, totalSkip)
	for _, r := range results {
		if r.detail != "" && len(r.detail) > 120 {
			r.detail = r.detail[:120] + "..."
		}
		t.Logf("%-24s %-11s ok=%-4d ko=%-3d kill=%-3d skip=%-3d %s",
			r.name, r.status, r.ok, r.ko, r.kill, r.skip, r.detail)
	}

	type kv struct {
		k string
		v int
	}
	var top []kv
	for k, v := range missingMethods {
		top = append(top, kv{k, v})
	}
	sort.Slice(top, func(i, j int) bool {
		if top[i].v != top[j].v {
			return top[i].v > top[j].v
		}
		return top[i].k < top[j].k
	})
	if len(top) > 0 {
		t.Log("=== Top missing methods (NoMethodError) ===")
		limit := len(top)
		if limit > 30 {
			limit = 30
		}
		for _, item := range top[:limit] {
			t.Logf("  %3d  %s", item.v, item.k)
		}
	}
}
