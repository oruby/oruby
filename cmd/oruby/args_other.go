//go:build !windows

package main

// platformArgs: the arguments as given (Windows splits its command line
// as MRI does)
func platformArgs(args []string) []string { return args }
