//go:build !windows

package io

import (
	"os"

	rt "github.com/oruby/oruby/rt"
)

// pipeRead, pipeWrite: only Windows reads and writes a pipe its own way
// (pipe_windows.go); a pipe here takes deadlines
func pipeRead(*rt.MrbState, *os.File, []byte) (int, bool, error)  { return 0, false, nil }
func pipeWrite(*rt.MrbState, *os.File, []byte) (int, bool, error) { return 0, false, nil }

// windowsPipe: no pipe needs pipeWrite here
func windowsPipe(*os.File) bool { return false }
