//go:build oruby_pure

package file

import (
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

func waitFlock(_ *rt.MrbState, d time.Duration) error {
	time.Sleep(d)
	return nil
}

func atExit(mrb *rt.MrbState, handler rt.RProc) { mrb.AtExit(handler) }
