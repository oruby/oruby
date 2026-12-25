//go:build oruby_pure

// Package concurrentruby is empty on pure: its classes wait through the cgo
// runtime's thread scheduler. A pure program runs the gem's own Ruby code.
package concurrentruby
