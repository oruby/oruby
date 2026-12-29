//go:build oruby_pure

package file

import (
	"context"
	_ "embed"
	"time"

	rt "github.com/oruby/oruby/rt"
)

//go:embed dir_glob.mrb
var dirGlobMrb []byte

//go:embed file_open.mrb
var fileOpenMrb []byte

//go:embed io_rw.mrb
var ioRwMrb []byte

func evalFileHelper(mrb *rt.MrbState, name string, _ string) error {
	switch name {
	case "dir_glob":
		_, err := mrb.LoadIrepBytes(dirGlobMrb)
		return err
	case "file_open":
		_, err := mrb.LoadIrepBytes(fileOpenMrb)
		return err
	case "io_rw":
		_, err := mrb.LoadIrepBytes(ioRwMrb)
		return err
	}
	return nil
}

// waitFlock waits d, while other threads run (Windows' flock)
func waitFlock(mrb *rt.MrbState, d time.Duration) error {
	rt.BlockingCtx(mrb, func(ctx context.Context) {
		select {
		case <-time.After(d):
		case <-ctx.Done():
		}
	})
	return rt.Interrupted(mrb)
}

func atExit(mrb *rt.MrbState, handler rt.RProc) { mrb.AtExit(handler) }
