package file

import (
	rt "github.com/oruby/oruby/rt"
	"os"
	"time"
)

func fileUmask(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	umask := mrb.GetArgs().ItemDefInt(0, 0)
	return rt.Integer(0)
}

func fileFlock(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.NotImplemented(mrb, self)
}

func fileMkfifio(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.NotImplemented()
}

func setTimes(name string, atime, mtime time.Time, _ bool) error {
	return os.Chtimes(name, atime, mtime)
}

func fileLutime(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return fileUtime(mrb, self)
}

func fileLchmod(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.NotImplemented()
}

func checkFdMode(fd int, flags int) error {
	return nil
}

func platformDup(f *os.File) (*os.File, error) {
	name := f.Name()
	stat, err := f.Stat()
	if err != nil {
		return nil, err
	}

	flags := os.O_RDONLY
	statT := stat.Sys().(*syscall.Win32FileAttributeData)
	if statT != nil {
		m := int(statT.FileAttributes)
		if m&syscall.FILE_ATTRIBUTE_READONLY != 0 {
			flags = os.O_RDONLY
		} else {
			flags = os.O_RDWR
		}
	}

	return os.OpenFile(name, flags, os.modePerm)
}
