//go:build !windows

// Package realpath resolves symbolic links as Ruby's File.realpath does.
package realpath

import "path/filepath"

// EvalSymlinks is filepath.EvalSymlinks (Windows: see realpath_windows.go)
func EvalSymlinks(path string) (string, error) { return filepath.EvalSymlinks(path) }
