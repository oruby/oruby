package capi_test

import (
	"os/exec"
	"testing"
)

// capi_exports_windows.c names what capi.c defines (scripts/gen_capi_exports.rb)
func TestExportsCurrent(t *testing.T) {
	ruby, err := exec.LookPath("ruby")
	if err != nil {
		t.Skip("no ruby")
	}
	if _, err := exec.LookPath("gcc"); err != nil {
		t.Skip("no gcc")
	}
	if out, err := exec.Command(ruby, "../../scripts/gen_capi_exports.rb", "--check").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
