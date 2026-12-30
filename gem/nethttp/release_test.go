//go:build !oruby_pure

package nethttp_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/core_ext"
	_ "github.com/oruby/oruby/gem/stdlib"
)

// TestReleaseCases runs cases of tools/purerun (which runs them on pure) here
// too: MRI's own answers are in their .txt
func TestReleaseCases(t *testing.T) {
	for _, name := range []string{"openssl_ssl", "net_http", "string_append_enc", "fetch_block_default", "io_autoclose", "strip_broken", "block_exits",
		"openssl_settings", "ascii_text", "io_select_wait"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("..", "..", "tools", "purerun", "testdata")
			var src []byte
			for _, f := range []string{"_prelude.rb", name + ".rb"} {
				b, err := os.ReadFile(filepath.Join(dir, f))
				if err != nil {
					t.Fatal(err)
				}
				src = append(src, b...)
			}
			want, err := os.ReadFile(filepath.Join(dir, name+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			out := filepath.ToSlash(filepath.Join(t.TempDir(), "out"))
			mrb := oruby.MrbOpen()
			defer mrb.Close()
			if _, err := mrb.Eval("$VERBOSE = nil; $stdout = File.open('" + out + "', 'w')\n" + string(src) + "\n$stdout.close; $stdout = STDOUT\n"); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(out)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != string(want) {
				t.Errorf("got:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}
