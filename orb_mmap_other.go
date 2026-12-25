//go:build !unix && !windows && !oruby_pure

package oruby

import "os"

func mapOrbFile(_ *os.File, _ int) ([]byte, func(), error) { return nil, nil, nil }
