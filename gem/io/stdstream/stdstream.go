// Package stdstream keeps which files are the process's standard streams
// 0, 1 and 2 now. On Unix IO#reopen dup2s onto the descriptor and they stay
// os.Stdin, os.Stdout and os.Stderr; on Windows a reopen makes another
// handle the standard one (gem/io's SetStdFile), and what a child process
// inherits (gem/process) is read here. A leaf package, so both can.
package stdstream

import (
	"os"
	"sync"
)

var (
	mu    sync.Mutex
	files = [3]*os.File{os.Stdin, os.Stdout, os.Stderr}
)

// Get is standard stream i (0, 1, 2) as it is now
func Get(i int) *os.File {
	mu.Lock()
	defer mu.Unlock()
	return files[i]
}

// Index: which standard stream f is now (-1: none)
func Index(f *os.File) int {
	if f == nil {
		return -1
	}
	mu.Lock()
	defer mu.Unlock()
	for i, s := range files {
		if s == f {
			return i
		}
	}
	return -1
}

// Swap makes f standard stream i and returns the one it replaces
func Swap(i int, f *os.File) *os.File {
	mu.Lock()
	defer mu.Unlock()
	old := files[i]
	files[i] = f
	return old
}
