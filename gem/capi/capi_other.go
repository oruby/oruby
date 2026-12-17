//go:build !windows

package capi

// loadStub: a shared library takes the C API from the program itself
func loadStub() error { return nil }
