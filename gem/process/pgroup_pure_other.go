//go:build oruby_pure && !unix

package process

import "os/exec"

func setPgroup(cmd *exec.Cmd, pgid int) {}
