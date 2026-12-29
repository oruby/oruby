//go:build !oruby_pure

package socket_test

import (
	"os"
	"path/filepath"
	"testing"
)

// socketsProgram is bin/oruby, as make built it
func socketsProgram(t *testing.T, bin string) string {
	prog := filepath.Join(bin, "oruby")
	if _, err := os.Stat(prog); err != nil {
		t.Skip(err)
	}
	return prog
}
