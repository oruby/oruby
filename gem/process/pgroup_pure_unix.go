//go:build oruby_pure && unix

package process

import (
	"os/exec"
	"syscall"
)

// setPgroup is spawn's pgroup: option: true (pgid 0) puts the child in a
// new process group, an Integer in that group.
func setPgroup(cmd *exec.Cmd, pgid int) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
	cmd.SysProcAttr.Pgid = pgid
}
