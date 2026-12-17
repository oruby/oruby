//go:build !windows

package io

import (
	"os"

	rt "github.com/oruby/oruby/rt"
)

// socketRead and socketWrite read and write a Windows socket; a POSIX
// socket is a descriptor like any other (ok is false: not handled)
func socketRead(*rt.MrbState, *os.File, []byte) (n int, ok bool, err error)  { return 0, false, nil }
func socketWrite(*rt.MrbState, *os.File, []byte) (n int, ok bool, err error) { return 0, false, nil }
