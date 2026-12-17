//go:build oruby_pure

package io

import (
	"io"
	"os"

	rt "github.com/oruby/oruby/rt"
)

// The pure runtime has no IO write buffer (wbuf.go): nothing would write it
// out at exit there. Every write goes straight to the descriptor.

func wbufBuffered(*rt.MrbState, rt.Value, io.Writer) bool { return false }

func wbufWrite(*rt.MrbState, rt.Value, io.Writer, [][]byte, int) (int, error) { return 0, nil }

func wbufHas(*rt.MrbState, rt.Value) bool { return false }

func wbufFlush(*rt.MrbState, rt.Value) error { return nil }

func wbufFlushAll(*rt.MrbState) error { return nil }

func wbufDiscard(*rt.MrbState, rt.Value) {}

// ioFrozen: CheckFrozen decides (true sends the write there)
func ioFrozen(rt.Value) bool { return true }

func wbufForget(*os.File) {}

// WbufFlush: nothing is buffered
func WbufFlush(*rt.MrbState, rt.Value) error { return nil }

// WbufForget: nothing is buffered
func WbufForget(*os.File) {}
