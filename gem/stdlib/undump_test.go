//go:build !oruby_pure

package stdlib_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby"
	_ "github.com/oruby/oruby/gem/stdlib"
)

// TestUndump runs testdata/undump.rb, as TestEncodingsPure does on the pure
// runtime, and compares with Ruby 4.1's output beside it.
func TestUndump(t *testing.T) {
	data := "testdata"
	src, err := os.ReadFile(filepath.Join(data, "undump.rb"))
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join(data, "undump.txt"))
	if err != nil {
		t.Fatal(err)
	}
	mrb := oruby.MrbOpen()
	defer mrb.Close()
	got, err := mrb.Eval(`
      $lines = []
      def puts(s) = $lines << s
      def p(*a) = a.each { |v| $lines << v.inspect }
    ` + string(src) + "\n$lines.join(\"\\n\") + \"\\n\"")
	if err != nil {
		t.Fatal(err)
	}
	if s := got.String(); s != string(want) {
		t.Errorf("got\n%s\nwant\n%s", s, want)
	}
}
