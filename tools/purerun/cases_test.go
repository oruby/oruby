//go:build oruby_pure

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	rbio "github.com/oruby/oruby/gem/io"
)

// TestCases runs each testdata/NAME.rb (after _prelude.rb) and compares the
// lines it prints, "label => value", with Ruby 4.1's in NAME.txt. The labels
// in accepted.txt may differ: methods left out on purpose, mostly.
//
// Ruby's own output, for a new or changed file:
//
//	cat _prelude.rb NAME.rb > x.rb; ruby -W0 x.rb > NAME.txt
func TestCases(t *testing.T) {
	if f := os.Getenv("PURERUN_CASE"); f != "" {
		// a windows_ file: files are text there
		rbio.TextMode = rbio.TextMode || strings.HasPrefix(filepath.Base(f), "windows_")
		os.Exit(run(os.Getenv("PURERUN_ORUBYC"), f))
	}
	orubyc, err := filepath.Abs("../../bin/orubyc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	read := func(name string) []byte {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	accepted := map[string]bool{}
	for _, l := range strings.Split(string(read("accepted.txt")), "\n") {
		accepted[l] = true
	}
	prelude := read("_prelude.rb")
	files, _ := filepath.Glob("testdata/[a-z]*.rb")
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".rb")
		t.Run(name, func(t *testing.T) {
			// a macos_ file: its volumes ignore case
			if strings.HasPrefix(name, "macos_") && runtime.GOOS != "darwin" {
				t.Skip("macOS only")
			}
			t.Parallel()
			src := filepath.Join(t.TempDir(), name+".rb")
			if err := os.WriteFile(src, append(bytes.Clone(prelude), read(name+".rb")...), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run", "^TestCases$")
			cmd.Env = append(os.Environ(), "PURERUN_CASE="+src, "PURERUN_ORUBYC="+orubyc)
			cmd.WaitDelay = time.Second
			var out, errs bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errs
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			stop := time.AfterFunc(time.Minute, func() { _ = cmd.Process.Kill() })
			defer stop.Stop()
			if err := cmd.Wait(); err != nil {
				t.Errorf("%v\n%s", err, errs.Bytes())
			}
			got := map[string]string{}
			for _, l := range strings.Split(strings.ReplaceAll(out.String(), "\r\n", "\n"), "\n") {
				if k, v, ok := strings.Cut(l, " => \""); ok {
					got[k] = v
				}
			}
			for _, l := range strings.Split(string(read(name+".txt")), "\n") {
				k, want, ok := strings.Cut(l, " => \"")
				if !ok || accepted[name+" "+k] {
					continue
				}
				if v, ok := got[k]; !ok {
					t.Errorf("%s: no result", k)
				} else if v != want {
					t.Errorf("%s\n got %s\nwant %s", k, v, want)
				}
			}
		})
	}
}
