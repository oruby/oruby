//go:build oruby_pure

package file_test

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/io/file"
	"github.com/oruby/oruby/pure"
)

// TestDirScanBlockControlPure: break, a non-local return and an exception in
// Dir.scan's block leave it as in MRI 4.1 (Zeitwerk's
// has_at_least_one_ruby_file? returns from inside Dir.scan).
func TestDirScanBlockControlPure(t *testing.T) {
	orubyc, _ := filepath.Abs(filepath.Join("..", "..", "..", "bin", "orubyc"))
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.rb"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	v, err := mrb.EvalString(`d = `+strconv.Quote(dir)+`
def f1(d) = (Dir.scan(d) { |b, t| return :found }; :none)
def f2(d) = Dir.scan(d) { |b, t| break :broke }
def f3(d) = (Dir.scan(d) { raise IOError, "in block" } rescue $!.class)
[f1(d), f2(d), f3(d), Dir.scan(d) { }].inspect`, "t.rb", 1, mrb.TopSelf(), nil)
	if err != nil || mrb.String(v) != "[:found, :broke, IOError, nil]" {
		t.Fatalf("got %v, %v", mrb.String(v), err)
	}
}

// TestFileUnixConstantsPure: Windows-only flags are 0 on Unix, as in MRI 4.1
// (the logger gem opens with File::BINARY).
func TestFileUnixConstantsPure(t *testing.T) {
	orubyc, _ := filepath.Abs(filepath.Join("..", "..", "..", "bin", "orubyc"))
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)
	v, err := mrb.EvalString(`[File::BINARY, File::SHARE_DELETE, File::FNM_SHORTNAME].inspect`, "t.rb", 1, mrb.TopSelf(), nil)
	if err != nil || mrb.String(v) != "[0, 0, 0]" {
		t.Fatalf("got %v, %v", mrb.String(v), err)
	}
}
