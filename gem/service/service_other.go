//go:build !windows

package service

import (
	"fmt"
	"os"
)

// Command runs `oruby service ARGS...`: Windows only for now
func Command(args []string, needCommand bool) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		return usage()
	}
	fmt.Fprintln(os.Stderr, "oruby service: Windows services only, for now (on Linux, run oruby from a systemd unit)")
	return 1
}

// Child prepares the application process of a service: nothing off Windows
func Child() {}
