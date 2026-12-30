//go:build !windows

package signal_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/oruby/oruby/gem/stdlib"
)

// TestMain is also the program the tests below run: with ORUBY_SIGNAL_TEST
// set, the test binary is `ruby`, with -W0 and a file or -e's code.
func TestMain(m *testing.M) {
	if os.Getenv("ORUBY_SIGNAL_TEST") == "" {
		os.Exit(m.Run())
	}
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "-W0" {
		args = args[1:]
	}
	if len(args) == 2 && args[0] == "-e" {
		runRuby("-e", args[1])
		return
	}
	src, err := os.ReadFile(args[0])
	if err != nil {
		panic(err)
	}
	runRuby(args[0], string(src))
}

// TestPrograms runs testdata/*.rb, each in a process of its own with the
// handlers a program starts with, and compares with what Ruby 4.1 prints.
// To make the .txt again: ruby -W0 edges.rb, and RB=ruby ruby -W0 exits.rb,
// from a terminal (a background job has SIGINT ignored).
func TestPrograms(t *testing.T) {
	self, err := filepath.Abs(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"edges", "exits"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			want, err := os.ReadFile(filepath.Join("testdata", name+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(self, "-W0", name+".rb")
			cmd.Dir = "testdata"
			cmd.Env = append(os.Environ(), "ORUBY_SIGNAL_TEST=1", "RB="+self)
			var out, errs bytes.Buffer
			cmd.Stdout, cmd.Stderr = &out, &errs
			if err := cmd.Run(); err != nil {
				t.Errorf("%v\n%s", err, errs.String())
			}
			g, w := strings.Split(out.String(), "\n"), strings.Split(string(want), "\n")
			if len(g) != len(w) {
				t.Errorf("%d lines, want %d", len(g), len(w))
			}
			for i := range min(len(g), len(w)) {
				if g[i] != w[i] {
					t.Errorf("got  %s\nwant %s", g[i], w[i])
				}
			}
		})
	}
}
