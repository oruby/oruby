//go:build oruby_pure && windows

package process

import (
	"errors"
	"os"
	"os/exec"

	"github.com/oruby/oruby/pure"
)

// replaceProcess: Windows has no exec; cmd runs and its status is this
// program's, as MRI does there.
func replaceProcess(cmd *exec.Cmd) error {
	err := cmd.Run()
	var ee *exec.ExitError
	if err != nil && !errors.As(err, &ee) {
		return err
	}
	os.Exit(cmd.ProcessState.ExitCode())
	return nil
}

func initSession(*pure.MrbState, *pure.RClass) {}
