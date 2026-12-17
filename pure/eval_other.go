//go:build !unix

package pure

import "syscall"

func evalServerAttr() *syscall.SysProcAttr { return nil }
