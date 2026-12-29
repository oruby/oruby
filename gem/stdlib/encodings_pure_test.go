//go:build oruby_pure

package stdlib_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	_ "github.com/oruby/oruby/gem/signal"
	"github.com/oruby/oruby/pure"
)

func init() {
	// concurrent-ruby's file, whose class testdata/concurrent_map.rb defines
	pure.LazyGem("concurrent/collection/map/non_concurrent_map_backend", func(*pure.MrbState) any { return nil })
}

// TestEncodingsPure runs the testdata/*.rb below and compares what they print
// with Ruby 4.1.0's output, kept beside them.
func TestEncodingsPure(t *testing.T) {
	compiler := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(compiler); err != nil {
		t.Skipf("bin/orubyc unavailable: %v", err)
	}
	for _, name := range []string{"encodings", "encodings_io", "weakmaps", "popen", "trap", "undump", "unixpair", "converter", "argf", "enum_first", "core_more", "library_fast", "concurrent_map"} {
		t.Run(name, func(t *testing.T) {
			if out := os.Getenv("ENCODINGS_CHILD"); out != "" {
				c := pure.NewSubprocessEvalCompiler(compiler)
				defer c.Close()
				mrb := pure.Open()
				defer mrb.Close()
				mrb.SetEvalCompiler(c)
				mrb.SignalDefaults()
				src, err := os.ReadFile(filepath.Join("testdata", name+".rb"))
				if err != nil {
					t.Fatal(err)
				}
				code := "$stdout = File.open(" + strconv.Quote(out) + ", 'w')\n" + string(src) + "\n$stdout.close; $stdout = STDOUT"
				if _, err := mrb.EvalString(code, name+".rb", 0, mrb.TopSelf(), mrb.ObjectClass()); err != nil {
					t.Fatal(err)
				}
				return
			}
			// in a process of its own: it opens sockets and stops threads
			out := filepath.Join(t.TempDir(), "out")
			cmd := exec.Command(os.Args[0], "-test.run", "^TestEncodingsPure$/^"+name+"$")
			cmd.Env = append(os.Environ(), "ENCODINGS_CHILD="+out)
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, b)
			}
			got, _ := os.ReadFile(out)
			want, err := os.ReadFile(filepath.Join("testdata", name+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			g, w := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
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
