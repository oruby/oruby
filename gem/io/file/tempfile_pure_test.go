//go:build oruby_pure

package file_test

import (
	"os"
	"testing"

	"github.com/oruby/oruby/pure"
)

// A Tempfile the program did not unlink is removed when it ends.
func TestTempfileRemovedAtExitPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()
	if _, err := mrb.Require("io/file"); err != nil {
		t.Fatal(err)
	}
	f, err := mrb.Funcall(mrb.ClassGet("Tempfile").Value(), "new", mrb.StrNew("oruby-exit"))
	if err != nil {
		t.Fatal(err)
	}
	path := mrb.Call(f, "path").String()
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if code := mrb.FinishProgram("test"); code != 0 {
		t.Fatalf("exit status %d", code)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("%s is still there: %v", path, err)
	}
}
