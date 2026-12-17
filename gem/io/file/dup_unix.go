//go:build unix

package file

import "golang.org/x/sys/unix"

// dupOnto is dup2(2): newfd refers to oldfd's file
func dupOnto(oldfd, newfd int) error { return unix.Dup2(oldfd, newfd) }
